// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

const day = 24 * time.Hour

// TestASetThatLeavesWaitsForItsRunners: it takes no more jobs, and is deleted once GitHub has
// none of its runners. The world refuses a deletion that comes before.
func TestASetThatLeavesWaitsForItsRunners(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(one, "", big))
		w.run(10 * time.Minute)
		gone := w.book.rows[0].ID
		w.entries = w.entries[1:]
		w.book.runners = []Runner{{ID: 1, Set: gone}, {ID: 2, Set: w.book.rows[1].ID}}
		w.run(16 * day)
		if len(w.sets) != 2 || !w.pool.zero[gone] || !w.serves("big") {
			t.Fatalf("while its runner works there are %d sets, and it announced zero: %t", len(w.sets), w.pool.zero[gone])
		}
		w.book.runners[0].Gone = time.Now()
		w.run(day)
		if len(w.sets) != 2 {
			t.Fatal("it is deleted while GitHub may still have its runner")
		}
		w.book.runners[0].Left = time.Now()
		w.run(5 * time.Minute)
		w.is(one, "1: big java linux")
		if wrong := w.troubles(); len(wrong) > 0 || w.log.Len() > 0 {
			t.Errorf("there is %v, and the log says %s", wrong, w.log.String())
		}
	})
}

// TestASetWhosePlaceIsGoneEndsByTime: nobody says that its runner left or that it is deleted, so
// 15 days say it, over two controllers. The log has what finds it at GitHub.
func TestASetWhosePlaceIsGoneEndsByTime(t *testing.T) {
	for name, lose := range map[string]func(w *world){
		"the address is deleted":    func(w *world) { delete(w.places, one) },
		"another place has its URL": func(w *world) { w.places[one] = &place{number: "R_9", groups: w.places[other].groups} },
		"the credential is refused": func(w *world) {
			w.fails = func(c call) error {
				if c.url == one {
					return status(401)
				}
				return nil
			}
		},
		"no credential of its server": func(w *world) {
			const mine = "https://ghes.example.com/octo-org"
			w.places[mine] = w.places[org]
			w.entries[0] = entry(mine, "ci", small)
			w.book.rows = w.book.rows[:1]
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small))
				w.run(10 * time.Minute)
				w.entries = w.entries[1:]
				r := w.book.rows[0]
				lose(w)
				w.book.runners = []Runner{{ID: 1, Set: r.ID, Gone: time.Now()}}
				w.run(7 * day)
				said := w.fails
				w.fails = func(c call) error { // An hour with no answer begins nothing again.
					if c.url != "" && c.what != "credential" {
						return silence()
					}
					return said(c)
				}
				w.run(time.Hour)
				w.fails = said
				w.run(8*day - 2*time.Hour)
				if w.book.rows[0].ID != r.ID || w.book.rows[0].Trouble.Code != setLeft || !w.book.runners[0].Left.IsZero() {
					t.Fatalf("before 15 days the rows are %+v", w.book.rows)
				}
				w.run(2 * time.Hour)
				if len(w.book.rows) != 1 || w.book.rows[0].ID == r.ID {
					t.Errorf("after 15 days the rows are %+v", w.book.rows)
				}
				if w.count("delete") > 0 {
					t.Error("a set is deleted at an address that is not known to be its own")
				}
				if said := w.log.String(); strings.Count(said, "is forgotten") != 1 || !strings.Contains(said, "address="+one+" name="+r.Name) {
					t.Errorf("the log says\n%s", said)
				}
			})
		})
	}
}

// TestASetThatStaysAtGitHubIsNotForgotten, however long GitHub refuses to delete it or says
// nothing, and then nobody reaches it for a day: only a place that nobody reached for as long is
// told that it is over.
func TestASetThatStaysAtGitHubIsNotForgotten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(other, "", small))
		w.run(10 * time.Minute)
		w.entries = w.entries[1:]
		w.fails = func(c call) error {
			if c.what == "delete" {
				return status(403)
			}
			return nil
		}
		refuses := w.fails
		for _, err := range []error{nil, status(500), silence()} {
			if err != nil {
				w.fails = func(c call) error {
					if c.url != "" && c.what != "credential" {
						return err
					}
					return nil
				}
			}
			w.run(16 * day)
			if got := w.troubles(); len(w.book.rows) != 2 || got["R_1/Default/small"] == "" || got["R_1/Default/small"] == setLeft {
				t.Fatalf("with %v the rows are %+v", err, w.book.rows)
			}
			before := w.fails
			w.fails = func(c call) error {
				if c.what == "number" && c.url == one {
					return status(401)
				}
				return before(c)
			}
			w.run(day)
			if got := w.troubles(); len(w.book.rows) != 2 || got["R_1/Default/small"] != setLeft {
				t.Fatalf("after %v and a day with no credential the rows are %+v", err, w.book.rows)
			}
			w.fails = refuses // GitHub has it.
			w.run(time.Hour)
		}
		w.fails = func(call) error { return nil }
		w.run(time.Hour)
		w.is(one)
	})
}

// TestAPlaceThatIsRefusedForLessTakesNoSet that has no runner, nor one whose runner works for as
// long as that.
func TestAPlaceThatIsRefusedForLessTakesNoSet(t *testing.T) {
	for name, tc := range map[string]struct {
		runners bool
		lasts   time.Duration
	}{"it has no runner": {false, 14 * day}, "its runner works": {true, 20 * day}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small))
				w.run(10 * time.Minute)
				w.entries = w.entries[1:]
				delete(w.places, one)
				if tc.runners {
					w.book.runners = []Runner{{ID: 1, Set: w.book.rows[0].ID}}
				}
				w.run(tc.lasts)
				if len(w.book.rows) != 2 || strings.Contains(w.log.String(), "is forgotten") {
					t.Errorf("the rows are %+v, and the log says\n%s", w.book.rows, w.log.String())
				}
			})
		})
	}
}

// TestWhatHoldsForAServerHoldsForItsSetsThatLeave: after one call with no answer, or one by which
// GitHub asks to wait, no other set that leaves is asked for in that pass.
func TestWhatHoldsForAServerHoldsForItsSetsThatLeave(t *testing.T) {
	limited := &Failure{Status: 429, Err: &runners.Limited{For: 20 * time.Minute, Err: errors.New("wait")}}
	for name, tc := range map[string]struct {
		what string
		err  error
		most int
	}{
		"nobody answers": {"number", silence(), 1}, "nobody answers to a deletion": {"delete", silence(), 1},
		"it asks to wait": {"number", limited, 2}, "it asks to wait at a deletion": {"delete", limited, 2}, // once by each credential
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small, big), entry(other, "", small), entry(other, "", big))
				w.entries[2].Credential = "token"
				w.run(10 * time.Minute)
				w.entries = w.entries[1:]
				w.calls = nil
				w.fails = func(c call) error {
					if c.what == tc.what && c.url == one {
						time.Sleep(10 * time.Second) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
						return tc.err
					}
					return nil
				}
				w.run(75 * time.Second)
				if n := w.count(tc.what) - w.otherAsked(tc.what); n != tc.most {
					t.Errorf("it is asked %d times: %s", n, steps(w.calls))
				}
				for _, r := range w.book.rows {
					if strings.Contains(r.Trouble.Text, errUnreached.Error()) {
						t.Errorf("of a set that was not asked for it says %q", r.Trouble.Text)
					}
				}
			})
		})
	}
}

func (w *world) otherAsked(what string) (n int) {
	for _, c := range w.calls {
		if c.what == what && c.url == other {
			n++
		}
	}
	return n
}

// TestAPlaceThatIsReachedAgainIsNoTrouble, while a runner of the set still works. Before that, what
// is said here takes the place of what another part said of it.
func TestAPlaceThatIsReachedAgainIsNoTrouble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(other, "", small))
		w.run(10 * time.Minute)
		w.entries = w.entries[1:]
		w.book.runners = []Runner{{ID: 1, Set: w.book.rows[0].ID}}
		place := w.places[one]
		delete(w.places, one)
		w.run(time.Minute)
		w.book.rows[0].Trouble = Trouble{Code: "session_down", Text: "no session for ten minutes", Since: time.Now()}
		if w.run(time.Hour); w.book.rows[0].Trouble.Code != setLeft {
			t.Errorf("while nobody reaches it the row is %+v", w.book.rows[0])
		}
		w.places[one] = place
		if w.run(time.Hour); len(w.troubles()) != 0 || len(w.book.rows) != 2 {
			t.Errorf("then there is %v", w.troubles())
		}
	})
}

// TestAnEnterpriseHasNoNumber, so its name says which it is, also for a set that leaves.
func TestAnEnterpriseHasNoNumber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const all = "https://github.com/enterprises/octo"
		w := newWorld(t, entry(all, "ci", small), entry(one, "", small))
		w.places[all] = &place{number: "none", groups: w.places[org].groups}
		w.run(10 * time.Minute)
		w.is(all, "2: small")
		w.entries = w.entries[1:]
		w.run(10 * time.Minute)
		w.is(all)
		for _, c := range w.calls {
			if c.what == "number" && c.url == all {
				t.Fatal("GitHub is asked for the number of an enterprise")
			}
		}
	})
}

// TestASetIsReachedByAnyCredentialOfItsServer once no entry has its address, and never by one of
// another server.
func TestASetIsReachedByAnyCredentialOfItsServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mine = "https://ghes.example.com/octo-org"
		w := newWorld(t, entry(one, "", small), entry(mine, "ci", small), entry(other, "", small), entry(org, "ci", small), entry(other, "", big))
		w.places[mine] = &place{number: "O_1", groups: w.places[org].groups}
		w.entries[1].Credential, w.entries[2].Credential, w.entries[3].Credential = "theirs", "narrow", "wide"
		w.entries[4].Credential = "narrow"
		w.run(10 * time.Minute)
		w.entries = w.entries[1:]
		w.calls = nil
		w.fails = func(c call) error {
			if c.what == "number" && c.url == one && c.credential != "wide" {
				return status(404)
			}
			return nil
		}
		w.run(10 * time.Minute)
		w.is(one)
		w.is(mine, "2: small")
		asked := 0
		for _, c := range w.calls {
			if c.url == one && c.credential == "narrow" {
				asked++
			}
			if c.url != "" && (c.credential == "theirs") != (c.url == mine) {
				t.Errorf("%+v goes to a server that is not that of its credential", c)
			}
		}
		if asked != 1 {
			t.Errorf("a credential that does not reach it is asked %d times", asked)
		}
	})
}
