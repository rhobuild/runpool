// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

var small, big = Profile{Name: "small"}, Profile{Name: "big", Labels: []string{"linux", "java"}}

// TestARenameLosesNoSet: after each change that leaves the same targets, groups and labels,
// the same sets of GitHub serve.
func TestARenameLosesNoSet(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	for name, tc := range map[string]struct {
		change       func(w *world)
		made, serves int
	}{
		"nothing": {func(*world) {}, 0, 5},
		"the repository, at GitHub": {func(w *world) {
			w.targets[renamed] = w.targets[one]
		}, 0, 5},
		"the repository, also in the file": {func(w *world) {
			w.targets[renamed] = w.targets[one]
			w.entries[0] = entry(renamed, "", small)
		}, 0, 5},
		"the group, at GitHub and in the file": {func(w *world) {
			w.targets[org].groups[1].Name = "builds"
			w.entries[1] = entry(org, "builds", small, big)
		}, 0, 5},
		"the credential": {func(w *world) {
			for i := range w.entries {
				w.entries[i].Credential = "token"
			}
		}, 0, 5},
		"the capitals of everything": {func(w *world) {
			w.entries[1] = entry(org, "CI", Profile{Name: "Small"}, Profile{Name: "BIG", Labels: []string{"Java", "LINUX"}})
		}, 0, 5},
		"one entry more":    {func(w *world) { w.entries = append(w.entries, entry(other, "", small)) }, 1, 6},
		"one entry less":    {func(w *world) { w.entries = w.entries[:2] }, 0, 3},
		"one profile less":  {func(w *world) { w.entries[1] = entry(org, "ci", big) }, 0, 4},
		"one profile anew":  {func(w *world) { w.entries[1] = entry(org, "ci", big, Profile{Name: "tiny"}) }, 1, 5},
		"the group, in use": {func(w *world) { w.entries[2] = entry(org, "Default", small, big) }, 2, 5},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(org, "ci", small, big), entry(org, "release", small, big))
				w.run(10 * time.Minute)
				before := maps.Clone(w.sets)
				w.calls = nil
				tc.change(w)
				w.run(time.Hour)
				if w.count("make") != tc.made || len(w.sets) != tc.serves {
					t.Errorf("%d sets are made and there are %d; want %d and %d", w.count("make"), len(w.sets), tc.made, tc.serves)
				}
				same := 0
				for id := range w.sets {
					if before[id] != nil {
						same++
					}
				}
				if same != tc.serves-tc.made {
					t.Errorf("%d sets are those of before; want %d", same, tc.serves-tc.made)
				}
				for _, r := range w.book.rows {
					if r.State != Serving || !w.pool.isOpen(r) {
						t.Errorf("%s is %s, with a session: %t", r.Name, r.State, w.pool.isOpen(r))
					}
				}
			})
		})
	}
}

// TestNoLabelIsEverWithoutASet, while the labels of a profile change: what jobs ask by the old
// ones is served until the new set is, and the pool refuses another order.
func TestNoLabelIsEverWithoutASet(t *testing.T) {
	for name, change := range map[string]func(w *world){
		"a label more":  func(w *world) { w.entries[0].Profiles = []Profile{{"big", []string{"linux", "java", "go"}}, small} },
		"a label less":  func(w *world) { w.entries[0].Profiles = []Profile{{Name: "big"}, small} },
		"another group": func(w *world) { w.entries[0].RunnerGroup = "release" },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", big, small))
				w.run(10 * time.Minute)
				change(w)
				served, orders := false, 0
				w.after = func(c call) {
					if serves := w.serves("big") && w.serves("small"); serves {
						served = true
					} else if served {
						t.Errorf("after %+v a label has no set", c)
					}
					if c.what == "retire" {
						orders++
					}
				}
				w.run(time.Hour)
				if !served || orders == 0 || len(w.sets) != 2 {
					t.Errorf("the labels were served: %t, %d sets were retired and there are %d", served, orders, len(w.sets))
				}
			})
		})
	}
}

// TestTheFormerSetServesUntilAnotherDoes, also while GitHub refuses the new one and over a
// restart.
func TestTheFormerSetServesUntilAnotherDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", big))
		w.run(10 * time.Minute)
		w.entries = []Entry{entry(org, "ci", Profile{Name: "big", Labels: []string{"go"}})}
		w.fails = func(c call) error {
			if c.what == "make" {
				return status(422)
			}
			return nil
		}
		for range 2 {
			w.run(time.Hour)
			if w.is(org, "2: big java linux"); !w.serves("java") {
				t.Fatalf("nothing serves: %+v", w.book.rows)
			}
		}
		w.fails = func(call) error { return nil }
		w.run(time.Hour)
		if w.is(org, "2: big go"); !w.serves("go") {
			t.Errorf("the new one does not serve: %+v", w.book.rows)
		}
	})
}

// TestALabelThatMovesKeepsASet: another profile gets it, or its own gets another name, and GitHub
// refuses the new set for an hour. A job that asks by that label alone is served all the same.
func TestALabelThatMovesKeepsASet(t *testing.T) {
	for name, to := range map[string][]Profile{
		"to another profile": {{"big", []string{"linux"}}, {"small", []string{"java"}}},
		"with its profile":   {{"large", []string{"linux", "java"}}, small},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", big, small))
				w.run(10 * time.Minute)
				w.entries[0].Profiles = to
				w.fails = func(c call) error {
					if c.what == "make" && !strings.HasPrefix(c.of, "big") {
						return status(422)
					}
					return nil
				}
				if w.run(time.Hour); !w.serves("java") {
					t.Errorf("nobody has the label: %+v", w.book.rows)
				}
				w.fails = func(call) error { return nil }
				if w.run(time.Hour); !w.serves("java") || len(w.sets) != 2 {
					t.Errorf("then GitHub has %q", w.atGitHub(org))
				}
			})
		})
	}
}

// TestWhatCannotBeReadChangesNothing: GitHub fails for an hour in each of its ways, from the
// start of a controller whose file has the same entries, and each set goes on.
func TestWhatCannotBeReadChangesNothing(t *testing.T) {
	limited := &Failure{Status: 429, Err: &runners.Limited{For: 5 * time.Minute, Err: errors.New("too many requests")}}
	for name, tc := range map[string]struct {
		what string
		err  error
		code string
	}{
		"nobody answers":         {"target id", silence(), "github_failing"},
		"an error of its own":    {"target id", status(500), "github_failing"},
		"it asks to wait":        {"target id", limited, "github_failing"},
		"no groups":              {"groups", status(502), "github_failing"},
		"a refused credential":   {"target id", status(401), "credential_refused"},
		"an address not found":   {"target id", status(404), "credential_refused"},
		"a set not told":         {"by id", status(503), "github_failing"},
		"a set refused":          {"by id", status(403), "credential_refused"},
		"an unusable credential": {"credential", errors.New("the key has no form"), "credential_refused"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small), entry(org, "ci", small))
				w.run(10 * time.Minute)
				before, end := maps.Clone(w.sets), time.Now().Add(time.Hour)
				w.fails = func(c call) error {
					if c.what == tc.what && time.Now().Before(end) {
						return tc.err
					}
					return nil
				}
				w.calls = nil
				w.run(time.Hour - time.Minute)
				if !maps.Equal(w.sets, before) || w.count("make")+w.count("retire") > 0 {
					t.Errorf("the sets were %v and are %v", before, w.sets)
				}
				for _, r := range w.book.rows {
					if r.State != Serving || !w.pool.isOpen(r) || r.ErrorInfo.Code != tc.code {
						t.Errorf("%s is %s with %+v, and open: %t", r.Name, r.State, r.ErrorInfo, w.pool.isOpen(r))
					}
				}
				if len(w.book.unserved) != 0 {
					t.Errorf("what their rows say is told again of the targets: %+v", w.book.unserved)
				}
				w.run(time.Hour)
				if wrong := w.codes(); !maps.Equal(w.sets, before) || len(wrong) > 0 {
					t.Errorf("after GitHub is back there are %v, with %v", w.sets, wrong)
				}
			})
		})
	}
}

// TestOneRefusedEntryStopsNoOther, whatever is refused of it, and the state says why. Its
// address comes first.
func TestOneRefusedEntryStopsNoOther(t *testing.T) {
	refuses := func(what string, err error) func(*world) {
		return func(w *world) {
			w.fails = func(c call) error {
				if c.what == what && c.url == one {
					return err
				}
				return nil
			}
		}
	}
	for name, tc := range map[string]struct {
		refuse   func(w *world)
		at, code string
	}{
		"the credential": {refuses("target id", status(401)), one + "/", "credential_refused"},
		"its form":       {refuses("credential", errors.New("no form")), one + "/", "credential_refused"},
		"no answer":      {refuses("target id", silence()), one + "/", "github_failing"},
		"no id":          {func(w *world) { w.targets[one].githubID = "" }, one + "/", "github_failing"},
		"the set":        {refuses("make", status(422)), "R_1/Default/small", "scale_set_refused"},
		"the group":      {func(w *world) { w.entries[0] = entry(org, "gone", small) }, org + "/gone", "runner_group_missing"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", small), entry(org, "ci", small, big))
				tc.refuse(w)
				w.run(time.Hour)
				w.is(other, "1: small")
				w.is(org, "2: big java linux", "2: small")
				w.is(one)
				if got, want := w.codes(), map[string]string{tc.at: tc.code}; !maps.Equal(got, want) {
					t.Errorf("the state says %v; want %v", got, want)
				}
				if n := strings.Count(w.log.String(), "\n"); n != 1 {
					t.Errorf("the log says it %d times:\n%s", n, w.log.String())
				}
				w.fails = func(call) error { return nil }
				w.targets[one].githubID = "R_1"
				w.targets[org].groups = append(w.targets[org].groups, RunnerGroup{GitHubID: 4, Name: "gone"})
				w.run(time.Hour)
				if wrong := w.codes(); len(wrong) > 0 || len(w.sets) != 4 {
					t.Errorf("once GitHub takes it there are %d sets, with %v", len(w.sets), wrong)
				}
			})
		})
	}
}

// TestOneRefusedSetStopsNoOther of the same address, in the same pass.
func TestOneRefusedSetStopsNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small, big))
		w.fails = func(c call) error {
			if c.what == "make" && strings.HasPrefix(c.of, "small") {
				return status(422)
			}
			return nil
		}
		w.run(20 * time.Second)
		w.is(org, "2: big java linux")
	})
}

// TestAnUnservedTargetIsToldWhole also by the next controller, which says nothing of the targets
// before it asked about all of them: the book would begin their time again.
func TestAnUnservedTargetIsToldWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(other, "", small), entry(one, "", small))
		delete(w.targets, one)
		told := 0
		w.after = func(c call) {
			if c.what == "unserved" {
				told++
				if len(w.book.unserved) != 1 || w.book.unserved[0].Code != "credential_refused" {
					t.Errorf("the targets that no set serves are %+v", w.book.unserved)
				}
			}
		}
		w.run(time.Hour)
		w.run(time.Hour)
		if told != 2 {
			t.Errorf("two controllers tell it %d times", told)
		}
	})
}

// TestAGroupIsAskedOnce for all the entries and profiles of an address in one pass, and an hour
// in which all is well asks for little and logs nothing.
func TestAGroupIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small, big), entry(org, "release", small, big), entry(org, "", small))
		w.run(50 * time.Minute)
		if w.count("target id") != 1 || w.count("groups") != 1 || len(w.sets) != 5 {
			t.Errorf("the id of the target is asked %d times and the groups %d, for %d sets", w.count("target id"), w.count("groups"), len(w.sets))
		}
		w.calls = nil
		w.run(50 * time.Minute)
		var asked []string
		for _, c := range w.calls {
			asked = append(asked, c.what)
		}
		want := []string{"by id", "by id", "by id", "by id", "by id", "ensure", "ensure", "ensure", "ensure", "ensure", "groups", "target id", "unserved"}
		if slices.Sort(asked); !slices.Equal(asked, want) || w.log.String() != "" {
			t.Errorf("it asks for %q and logs %q", asked, w.log.String())
		}
	})
}

// TestASilentServerHoldsUpNoOther: each question there takes half a minute to fail, and the
// sets of another server are made after one of them.
func TestASilentServerHoldsUpNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mine = "https://ghes.example.com/octo-org"
		w := newWorld(t, entry(one, "", small), entry(other, "", small), entry(org, "ci", small), entry(mine, "ci", small))
		w.targets[mine] = &target{githubID: "O_1", groups: w.targets[org].groups}
		start := time.Now()
		w.fails = func(c call) error {
			if c.url == mine || c.url == "" {
				return nil
			}
			time.Sleep(30 * time.Second) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
			return silence()
		}
		var made time.Duration
		w.after = func(c call) {
			if c.what == "make" {
				made = time.Since(start)
			}
		}
		w.run(time.Hour)
		if w.is(mine, "2: small"); made > 30*time.Second {
			t.Errorf("the set of the other server is made after %s", made)
		}
	})
}

// TestACredentialRests when GitHub asks to wait: nothing more is asked by it, and what is asked
// by another one goes on.
func TestACredentialRests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small, big), entry(other, "", small), entry(org, "ci", small, big))
		w.entries[2].Credential = "token"
		until := time.Now().Add(20 * time.Minute)
		w.fails = func(c call) error {
			if c.credential == "app" && c.what == "make" && time.Now().Before(until) {
				return &Failure{Status: 403, Err: &runners.Limited{For: time.Until(until), Err: errors.New("wait")}}
			}
			return nil
		}
		w.run(15 * time.Minute)
		if w.is(org, "2: big java linux", "2: small"); w.count("make") != 3 || w.count("by name") != 3 {
			t.Errorf("after GitHub asked to wait it is asked %+v", w.calls)
		}
		if got := w.codes(); got["R_1/Default/small"] != "github_failing" {
			t.Errorf("the state says %v", got)
		}
		w.run(time.Hour)
		w.is(one, "1: big java linux", "1: small")
		w.is(other, "1: small")
	})
}
