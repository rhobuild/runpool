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

// TestARetiringSetWaitsForItsRunners: it takes no more jobs, and is deleted once GitHub has
// none of its runners. The world refuses a deletion that comes before.
func TestARetiringSetWaitsForItsRunners(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(one, "", big))
		w.run(10 * time.Minute)
		retiring := w.book.rows[0].ID
		w.entries = w.entries[1:]
		w.book.runners = []Runner{{ID: 1, ScaleSetID: retiring}, {ID: 2, ScaleSetID: w.book.rows[1].ID}}
		w.run(16 * day)
		if len(w.sets) != 2 || !w.pool.zero[retiring] || !w.serves("big") {
			t.Fatalf("while its runner works there are %d sets, and it announced zero: %t", len(w.sets), w.pool.zero[retiring])
		}
		w.book.runners[0].RemovedAt = time.Now()
		w.run(day)
		if len(w.sets) != 2 {
			t.Fatal("it is deleted while GitHub may still have its runner")
		}
		w.book.runners[0].AbsentAtGitHubSince = time.Now()
		w.run(5 * time.Minute)
		w.is(one, "1: big java linux")
		if wrong := w.codes(); len(wrong) > 0 || w.log.Len() > 0 {
			t.Errorf("there is %v, and the log says %s", wrong, w.log.String())
		}
	})
}

// TestASetWhoseTargetIsGoneEndsByTime: nobody says that GitHub has no runner of it or that it is
// deleted, so 15 days say it, over two controllers. The log has what finds it at GitHub.
func TestASetWhoseTargetIsGoneEndsByTime(t *testing.T) {
	for name, lose := range map[string]func(w *world){
		"the address is deleted":     func(w *world) { delete(w.targets, one) },
		"another target has its URL": func(w *world) { w.targets[one] = &target{githubID: 109, groups: w.targets[other].groups} },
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
			w.targets[mine] = w.targets[org]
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
				w.book.runners = []Runner{{ID: 1, ScaleSetID: r.ID, RemovedAt: time.Now()}}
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
				if w.book.rows[0].ID != r.ID || w.book.rows[0].ErrorInfo.Code != "scale_set_orphaned" || !w.book.runners[0].AbsentAtGitHubSince.IsZero() {
					t.Fatalf("before 15 days the rows are %+v", w.book.rows)
				}
				w.run(2 * time.Hour)
				if len(w.book.rows) != 1 || w.book.rows[0].ID == r.ID {
					t.Errorf("after 15 days the rows are %+v", w.book.rows)
				}
				if w.count("delete") > 0 {
					t.Error("a set is deleted at an address that is not known to be its own")
				}
				if said := w.log.String(); strings.Count(said, "is given up") != 1 || !strings.Contains(said, "address="+one+" name="+r.Name) {
					t.Errorf("the log says\n%s", said)
				}
			})
		})
	}
}

// TestASetThatStaysAtGitHubIsNotForgotten, however long GitHub refuses to delete it or says
// nothing, and then nobody reaches it for a day: only a target that nobody reached for as long
// is told that it is over.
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
			if got := w.codes(); len(w.book.rows) != 2 || got["101/Default/small"] == "" || got["101/Default/small"] == "scale_set_orphaned" {
				t.Fatalf("with %v the rows are %+v", err, w.book.rows)
			}
			before := w.fails
			w.fails = func(c call) error {
				if c.what == "target id" && c.url == one {
					return status(401)
				}
				return before(c)
			}
			w.run(day)
			if got := w.codes(); len(w.book.rows) != 2 || got["101/Default/small"] != "scale_set_orphaned" {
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

// TestATargetThatIsRefusedForLessTakesNoSet that has no runner, nor one whose runner works for as
// long as that.
func TestATargetThatIsRefusedForLessTakesNoSet(t *testing.T) {
	for name, tc := range map[string]struct {
		runners bool
		lasts   time.Duration
	}{"it has no runner": {false, 14 * day}, "its runner works": {true, 20 * day}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small))
				w.run(10 * time.Minute)
				w.entries = w.entries[1:]
				delete(w.targets, one)
				if tc.runners {
					w.book.runners = []Runner{{ID: 1, ScaleSetID: w.book.rows[0].ID}}
				}
				w.run(tc.lasts)
				if len(w.book.rows) != 2 || strings.Contains(w.log.String(), "is given up") {
					t.Errorf("the rows are %+v, and the log says\n%s", w.book.rows, w.log.String())
				}
			})
		})
	}
}

// TestWhatHoldsForAServerHoldsForItsRetiringSets: after one call with no answer, or one by which
// GitHub asks to wait, no other set that is retiring is asked for in that pass.
func TestWhatHoldsForAServerHoldsForItsRetiringSets(t *testing.T) {
	limited := &Failure{Status: 429, Err: &runners.Limited{For: 20 * time.Minute, Err: errors.New("wait")}}
	for name, tc := range map[string]struct {
		what string
		err  error
		most int
	}{
		"nobody answers": {"target id", silence(), 1}, "nobody answers to a deletion": {"delete", silence(), 1},
		"it asks to wait": {"target id", limited, 2}, "it asks to wait at a deletion": {"delete", limited, 2}, // once by each credential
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
					if strings.Contains(r.ErrorInfo.Message, errUnreached.Error()) {
						t.Errorf("of a set that was not asked for it says %q", r.ErrorInfo.Message)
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

// TestASetIsNoOrphanWhileACredentialMayReachIt: what GitHub refuses to another one says nothing of
// the one that only failed.
func TestASetIsNoOrphanWhileACredentialMayReachIt(t *testing.T) {
	limited := &Failure{Status: 429, Err: &runners.Limited{For: 5 * time.Minute, Err: errors.New("wait")}}
	refused := &Failure{Status: 404, Request: "ABCD:1", Err: errors.New("it is not there")}
	for name, tc := range map[string]struct {
		by   map[string]error // what each credential hears of the target
		code string
	}{
		"its own has to wait":   {map[string]error{"app": limited, "token": status(404)}, "github_failing"},
		"its own meets a fault": {map[string]error{"app": status(500), "token": status(404)}, "github_failing"},
		"another meets a fault": {map[string]error{"app": status(404), "token": status(500)}, "github_failing"},
		"each is refused":       {map[string]error{"app": status(401), "token": refused}, "scale_set_orphaned"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small), entry(other, "", big))
				w.entries[2].Credential = "token"
				w.run(10 * time.Minute)
				w.entries = w.entries[1:]
				w.fails = func(c call) error {
					if c.what == "target id" && c.url == one {
						return tc.by[c.credential]
					}
					return nil
				}
				if w.run(20 * time.Minute); w.codes()["101/Default/small"] != tc.code {
					t.Errorf("the state says %v; want %s", w.codes(), tc.code)
				}
				w.run(lapses + time.Hour)
				if forgotten := len(w.book.rows) == 2; forgotten != (tc.code == "scale_set_orphaned") {
					t.Errorf("after %s it is forgotten: %t", lapses, forgotten)
				}
				_, last, given := strings.Cut(w.log.String(), "is given up")
				if given != (tc.code == "scale_set_orphaned") || given && !strings.Contains(last, "requests=[ABCD:1]") {
					t.Errorf("the log says\n%s", w.log.String())
				}
			})
		})
	}
}

// TestATargetThatIsReachedAgainClearsTheError, while a runner of the set still works. Before that,
// what is said here takes the place of what another part said of it.
func TestATargetThatIsReachedAgainClearsTheError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(other, "", small))
		w.run(10 * time.Minute)
		w.entries = w.entries[1:]
		w.book.runners = []Runner{{ID: 1, ScaleSetID: w.book.rows[0].ID}}
		lost := w.targets[one]
		delete(w.targets, one)
		w.run(time.Minute)
		w.book.rows[0].ErrorInfo = ErrorInfo{Code: "session_down", Message: "no session for ten minutes", Since: time.Now()}
		if w.run(time.Hour); w.book.rows[0].ErrorInfo.Code != "scale_set_orphaned" {
			t.Errorf("while nobody reaches it the row is %+v", w.book.rows[0])
		}
		w.targets[one] = lost
		if w.run(time.Hour); len(w.codes()) != 0 || len(w.book.rows) != 2 {
			t.Errorf("then there is %v", w.codes())
		}
	})
}

// TestAnEnterpriseHasNoID, so its name says which it is, also for a set that is retiring.
func TestAnEnterpriseHasNoID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const all = "https://github.com/enterprises/octo"
		w := newWorld(t, entry(all, "ci", small), entry(one, "", small))
		w.targets[all] = &target{groups: w.targets[org].groups}
		w.run(10 * time.Minute)
		w.is(all, "2: small")
		w.entries = w.entries[1:]
		w.run(10 * time.Minute)
		w.is(all)
		for _, c := range w.calls {
			if c.what == "target id" && c.url == all {
				t.Fatal("GitHub is asked for the id of an enterprise")
			}
		}
	})
}

// TestASetIsReachedByAnyCredentialOfItsServer once no entry has its address, and never by one of
// another server. One that may only read the target, as any may read a public repository, does not end
// the search.
func TestASetIsReachedByAnyCredentialOfItsServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mine = "https://ghes.example.com/octo-org"
		w := newWorld(t, entry(one, "", small), entry(mine, "ci", small), entry(other, "", small), entry(org, "release", small), entry(org, "ci", small), entry(other, "", big))
		w.targets[mine] = &target{githubID: 201, groups: w.targets[org].groups}
		for i, credential := range []string{"theirs", "narrow", "reader", "wide", "narrow"} {
			w.entries[i+1].Credential = credential
		}
		w.run(10 * time.Minute)
		w.entries = w.entries[1:]
		w.calls = nil
		refused := map[string]string{"narrow": "target id", "reader": "by id"}
		w.fails = func(c call) error {
			if c.url == one && c.what == refused[c.credential] {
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
