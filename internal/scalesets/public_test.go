// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// opens has a runner group let in public repositories, or no more.
func (w *world) opens(url string, group int, public bool) {
	groups := slices.Clone(w.targets[url].groups) // The keeper has the others.
	i := slices.IndexFunc(groups, func(g RunnerGroup) bool { return g.GitHubID == group })
	groups[i].Public = public
	w.targets[url].groups = groups
}

// takesJobs says whether a set of an address was told last that it is open.
func (w *world) takesJobs(url string) bool {
	return slices.ContainsFunc(w.book.rows, func(r Row) bool {
		_, open := w.pool.open[r.ID]
		return open && r.Target.URL == url
	})
}

// TestNoSetOpensBeforeGitHubWasAsked whether its repository is public, as it may be since the last controller,
// also when its server gives no answer about the address before it.
func TestNoSetOpensBeforeGitHubWasAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(other, "", small), entry(one, "", small))
		w.run(10 * time.Minute)
		w.opens(one, 1, true)
		asked := false
		w.fails = func(c call) error {
			if c.what != "target id" || asked {
				return nil
			}
			asked = true
			return silence()
		}
		w.after = func(c call) {
			if w.takesJobs(one) {
				t.Errorf("its set is open at %+v", c)
			}
		}
		if w.run(10 * time.Minute); !asked || !w.takesJobs(other) {
			t.Error("the other one is not open")
		}
	})
}

// TestASilentServerHoldsNoSetBack, however many addresses it has.
func TestASilentServerHoldsNoSetBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		for i := range 20 {
			e := entry(fmt.Sprintf("https://github.com/octo-org/many-%d", i), "", small)
			w.entries, w.targets[e.Address.URL] = append(w.entries, e), &target{githubID: int64(1000 + i), groups: w.targets[one].groups}
		}
		w.run(10 * time.Minute)
		w.fails = func(c call) error {
			if c.what != "target id" {
				return nil
			}
			<-time.After(30 * time.Second)
			return silence()
		}
		if w.run(2 * time.Minute); len(w.pool.open) != len(w.entries) {
			t.Errorf("%d sets of %d are open", len(w.pool.open), len(w.entries))
		}
	})
}

// TestWhatGitHubSaysHoldsAtOnce, and so does that it gives no answer: before the next pass there may be many
// other addresses to ask about, and each may take half a minute.
func TestWhatGitHubSaysHoldsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(other, "", small))
		w.run(10 * time.Minute)
		var open []bool // as GitHub is asked about the other address
		w.after = func(c call) {
			if c.what == "target id" && c.url == other {
				open = append(open, w.takesJobs(one))
			}
		}
		w.fails = func(c call) error {
			if c.url == one {
				return status(503)
			}
			return nil
		}
		w.run(time.Minute)
		began := time.Now()
		w.fails = func(call) error { w.opens(one, 1, time.Since(began) > 30*time.Minute); return nil }
		w.run(90 * time.Minute)
		if want := []bool{true, true, false}; !slices.Equal(open, want) {
			t.Errorf("its set is open after a failure, and private, and public: %v; want %v", open, want)
		}
	})
}

// TestASetOfAnotherGroupIsRefusedToo: it goes on while GitHub refuses the one that takes its place, and no
// entry has its own group any more, whatever the new one accepts. A group that no set is in closes nothing.
func TestASetOfAnotherGroupIsRefusedToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small))
		w.run(10 * time.Minute)
		w.entries = []Entry{entry(org, "release", small)}
		w.entries[0].AcceptsPublic = true
		w.fails = func(c call) error {
			if c.what == "make" {
				return status(422)
			}
			return nil
		}
		w.opens(org, 1, true)
		if w.run(2 * time.Hour); !w.serves("small") {
			t.Fatalf("nothing serves: %+v", w.book.rows)
		}
		w.opens(org, 2, true)
		if w.run(2 * time.Hour); w.serves("small") || len(w.sets) != 1 || w.codes()["201/CI/small"] != PublicRepository {
			t.Errorf("a set of a group that is open serves, and the state says %v", w.codes())
		}
		w.opens(org, 2, false)
		w.fails = func(call) error { return nil }
		w.run(2 * time.Hour)
		if w.is(org, "3: small"); !w.serves("small") || len(w.codes()) > 0 {
			t.Errorf("then the state says %v", w.codes())
		}
	})
}

// TestASetWhoseGroupIsGoneIsOfTheDefaultOne, which may let in who the former one did not.
func TestASetWhoseGroupIsGoneIsOfTheDefaultOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small))
		w.run(10 * time.Minute)
		w.targets[org].groups = slices.Delete(slices.Clone(w.targets[org].groups), 1, 2)
		for _, public := range []bool{false, true} {
			w.opens(org, 1, public)
			if w.run(20 * time.Minute); w.serves("small") == public {
				t.Errorf("with a default group that lets in public repositories: %t, it serves: %t", public, !public)
			}
		}
	})
}

// TestARefusedSetIsReplacedOnceItMayServe: its labels change meanwhile. Until then GitHub is asked for no set,
// and no more often than about any other address, by the controller of before and by the one of the new labels.
func TestARefusedSetIsReplacedOnceItMayServe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", big))
		w.run(10 * time.Minute)
		w.opens(one, 1, true)
		for _, entries := range [][]Entry{w.entries, {entry(one, "", Profile{Name: "big", Labels: []string{"go"}}, small)}} {
			w.entries, w.calls = entries, nil
			w.log.Reset()
			if w.run(3*time.Hour - time.Minute); w.serves("big") || w.count("groups") != 3 || w.count("make")+w.count("by id")+w.count("by name")+w.count("retire") > 0 {
				t.Errorf("it serves: %t, after %+v", w.serves("big"), w.calls)
			}
			if said := w.log.String(); strings.Count(said, "\n") != 1 || !strings.Contains(said, "the repository is public") {
				t.Errorf("the log says\n%s", said)
			}
		}
		if got := w.codes(); !maps.Equal(got, map[string]string{"101/Default/big": PublicRepository}) {
			t.Errorf("the state says %v", got)
		}
		w.opens(one, 1, false)
		w.run(time.Hour)
		if w.is(one, "1: big go", "1: small"); !w.serves("go") || !w.serves("small") || len(w.codes()) > 0 {
			t.Errorf("then the state says %v", w.codes())
		}
	})
}

// TestARefusedSetIsToldByTheNameOfNow, though GitHub is asked nothing about it.
func TestARefusedSetIsToldByTheNameOfNow(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		w.opens(one, 1, true)
		w.targets[renamed], w.entries = w.targets[one], []Entry{entry(renamed, "", small)}
		w.run(10 * time.Minute)
		if len(w.book.rows) != 1 || w.book.rows[0].Target.URL != renamed || w.codes()["101/Default/small"] != PublicRepository {
			t.Errorf("the state has %+v", w.book.rows)
		}
	})
}

// TestARepositoryByTwoNamesIsRefusedAsTheFirstSays, or its jobs would come and go with the address by which
// GitHub was asked last.
func TestARepositoryByTwoNamesIsRefusedAsTheFirstSays(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	for name, accepts := range map[string]bool{"the first accepts": true, "the second accepts": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(renamed, "", small))
				w.entries[0].AcceptsPublic, w.entries[1].AcceptsPublic = accepts, !accepts
				w.opens(one, 1, true)
				w.targets[renamed] = w.targets[one]
				for range 2 {
					if w.run(3 * time.Hour); w.serves("small") != accepts || len(w.codes()) > 0 == accepts {
						t.Errorf("it serves: %t, and the state says %v", !accepts, w.codes())
					}
				}
			})
		})
	}
}

// TestAnEntrySpeaksForItsOwnProfiles, also for a set that goes, when another one is of the same repository.
func TestAnEntrySpeaksForItsOwnProfiles(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(renamed, "", big))
		w.targets[renamed], w.entries[0].AcceptsPublic = w.targets[one], true
		w.run(10 * time.Minute)
		w.opens(one, 1, true)
		for _, profile := range []Profile{{Name: "big"}, {Name: "large", Labels: big.Labels}} {
			w.entries[1].Profiles = []Profile{profile}
			if w.run(20 * time.Minute); !w.serves("small") || w.serves("java") {
				t.Errorf("with the profile %+v the one that is accepted serves: %t, and the other one: %t", profile, w.serves("small"), w.serves("java"))
			}
		}
	})
}

// TestARefusalIsToldWhileGitHubGivesNoAnswer, also of an address with no set: nobody has mended it.
func TestARefusalIsToldWhileGitHubGivesNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.opens(one, 1, true)
		began := time.Now()
		w.fails = func(c call) error {
			if c.what == "target id" && time.Since(began) > 30*time.Minute {
				return status(503)
			}
			return nil
		}
		w.run(90 * time.Minute)
		if got := w.codes(); !maps.Equal(got, map[string]string{one + "/": PublicRepository}) {
			t.Errorf("the state says %v", got)
		}
	})
}

// TestWhatElseIsWrongWithARefusedSetIsToldToo: a credential that GitHub refuses comes first, since nobody hears
// of the repository before it is mended. What another part of the program said of the set stays in its row,
// and its address says the rest.
func TestWhatElseIsWrongWithARefusedSetIsToldToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		w.opens(one, 1, true)
		w.run(10 * time.Minute)
		says := func(when string, want map[string]string) {
			t.Helper()
			w.run(20 * time.Minute)
			if got := w.codes(); !maps.Equal(got, want) || w.serves("small") {
				t.Errorf("%s the state says %v, and it serves: %t", when, got, w.serves("small"))
			}
		}
		w.fails = func(c call) error {
			if c.what == "target id" {
				return status(401)
			}
			return nil
		}
		says("with a credential that is refused", map[string]string{"101/Default/small": CredentialRefused})
		w.fails = func(call) error { return nil }
		says("once it is taken", map[string]string{"101/Default/small": PublicRepository})
		w.book.rows[0].ErrorInfo = ErrorInfo{Code: "config_invalid", Message: "it needs more than the machine has"}
		says("with a profile that fits nowhere", map[string]string{"101/Default/small": "config_invalid", one + "/": PublicRepository})
	})
}
