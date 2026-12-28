// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// TestALostAnswerMakesOneSet: GitHub makes the set and its answer is lost, in each way that says
// nothing of whether it was made. It is found by its name, at once or once GitHub is back.
func TestALostAnswerMakesOneSet(t *testing.T) {
	busy := &Failure{Status: 503, Err: &runners.Limited{For: 5 * time.Minute, Err: errors.New("back soon")}}
	for name, tc := range map[string]struct {
		err   error
		stays time.Duration // for how long GitHub answers nothing after it
	}{
		"nobody answers":         {silence(), 0},
		"an error of its own":    {status(500), 0},
		"a gateway":              {status(502), 0},
		"it asks to wait":        {busy, 0},
		"nobody answers for 5 m": {silence(), 5 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", big))
				var back time.Time
				w.loses = func(c call) error {
					if c.what != "make" {
						return nil
					}
					back = time.Now().Add(tc.stays)
					return tc.err
				}
				w.fails = func(c call) error {
					if c.url != "" && time.Now().Before(back) {
						return tc.err
					}
					return nil
				}
				w.run(time.Hour)
				w.is(one, "1: big java linux")
				if wrong := w.codes(); w.count("make") != 1 || !w.serves("big") || len(wrong) > 0 {
					t.Errorf("GitHub is asked %d times to make it, and there is %v", w.count("make"), wrong)
				}
			})
		})
	}
}

// TestARefusalIsNotLookedFor: after it GitHub has no set, and after any other failure it may.
func TestARefusalIsNotLookedFor(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		looks int // by the name, in the first pass
		state State
		code  string
	}{
		"400":            {status(400), 1, Failed, "scale_set_refused"},
		"403":            {status(403), 1, Failed, "credential_refused"},
		"422":            {status(422), 1, Failed, "scale_set_refused"},
		"404":            {status(404), 1, Creating, "runner_group_missing"},
		"200":            {status(200), 2, Creating, "github_failing"},
		"500":            {status(500), 2, Creating, "github_failing"},
		"nobody answers": {silence(), 2, Creating, "github_failing"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small))
				w.fails = func(c call) error {
					if c.what == "make" {
						return tc.err
					}
					return nil
				}
				w.run(20 * time.Second)
				if r := w.book.rows[0]; w.count("by name") != tc.looks || r.State != tc.state || r.ErrorInfo.Code != tc.code {
					t.Errorf("it is looked for %d times, and the row is %+v", w.count("by name"), r)
				}
			})
		})
	}
}

// TestAGroupThatGoesIsSaid, also of a set that GitHub refused before: its row keeps that reason, so
// the target says it. The set is made once the group is back.
func TestAGroupThatGoesIsSaid(t *testing.T) {
	for name, tc := range map[string]struct {
		refused error
		want    map[string]string
	}{
		"while its set is made": {nil, map[string]string{"201/CI/small": "runner_group_missing"}},
		"after its set was refused": {status(422), map[string]string{
			"201/CI/small": "scale_set_refused", org + "/ci": "runner_group_missing"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", small))
				groups := w.targets[org].groups
				w.fails = func(c call) error {
					if c.what != "make" {
						return nil
					}
					w.targets[org].groups = groups[:1]
					if err := tc.refused; err != nil {
						return err
					}
					return status(404)
				}
				if w.run(time.Hour); !maps.Equal(w.codes(), tc.want) || len(w.sets) != 0 {
					t.Errorf("the state says %v; want %v", w.codes(), tc.want)
				}
				w.targets[org].groups = groups
				w.fails = func(call) error { return nil }
				w.run(time.Hour)
				if w.is(org, "2: small"); len(w.codes()) > 0 {
					t.Errorf("once the group is back the state says %v", w.codes())
				}
			})
		})
	}
}

// TestASilenceAfterAFailedMakingIsHeard: the server is asked for no other set in that pass.
func TestASilenceAfterAFailedMakingIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small, big))
		made := false
		w.fails = func(c call) error {
			switch {
			case c.what == "make":
				made = true
				return status(501)
			case c.what == "by name" && made:
				return silence()
			}
			return nil
		}
		if w.run(20 * time.Second); w.count("make") != 1 || w.count("by name") != 2 {
			t.Errorf("it is asked %s", steps(w.calls))
		}
		if r := w.book.rows[0]; r.State != Creating || !strings.Contains(r.ErrorInfo.Message, "status 501") {
			t.Errorf("the row does not say how the making failed: %+v", r)
		}
	})
}

// TestASetThatIsNotAsAskedIsDeleted: GitHub keeps one label of three, or lets the runners update
// themselves. Such a set never serves and does not stay, also when GitHub fails to delete it at
// first, and its row says why. Once GitHub makes it as asked it serves.
func TestASetThatIsNotAsAskedIsDeleted(t *testing.T) {
	for name, tc := range map[string]struct {
		alters func(s *Set)
		says   string
		stays  time.Duration // for how long GitHub deletes nothing
		lost   bool          // the answer, so that it is found by its name
	}{
		"fewer labels":                    {func(s *Set) { s.Labels = s.Labels[:1] }, `it has the labels ["big"]`, 0, false},
		"runners that update":             {func(s *Set) { s.Updates = true }, "update themselves", 0, false},
		"fewer labels, and it stays":      {func(s *Set) { s.Labels = s.Labels[:1] }, `it has the labels ["big"]`, 5 * time.Minute, false},
		"fewer labels, and a lost answer": {func(s *Set) { s.Labels = s.Labels[:1] }, `it has the labels ["big"]`, 0, true},
		"its name for its one label":      {func(s *Set) { s.Labels = []string{s.Name} }, `it has the labels ["big.x64.`, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", big), entry(other, "", small))
				w.alters = func(s *Set) {
					if strings.HasPrefix(s.Name, "big") {
						tc.alters(s)
					}
				}
				goes := time.Now().Add(tc.stays)
				w.fails = func(c call) error {
					if c.what == "delete" && time.Now().Before(goes) {
						return status(500)
					}
					return nil
				}
				w.loses = func(c call) error {
					if tc.lost && c.what == "make" && c.url == one {
						return silence()
					}
					return nil
				}
				w.run(50 * time.Minute)
				w.is(one)
				w.is(other, "1: small")
				r := w.book.rows[0]
				if r.State != Failed || r.ErrorInfo.Code != "scale_set_refused" || !strings.Contains(r.ErrorInfo.Message, tc.says) || w.count("make") != 2 {
					t.Errorf("after %d sets were made the row is %+v", w.count("make"), r)
				}
				if n := strings.Count(w.log.String(), "was made otherwise than asked"); n < 1 || n > 2 {
					t.Errorf("the log says it %d times:\n%s", n, w.log.String())
				}
				w.alters = func(*Set) {}
				w.run(time.Hour)
				w.is(one, "1: big java linux")
			})
		})
	}
}

// TestAnOldCopyOfTheStoreTakesNoOtherSet: somebody goes back to a copy, whose names begin again.
// The next one is that of a set with other labels, or in another group, which is not taken for
// the new one and is left as it is.
func TestAnOldCopyOfTheStoreTakesNoOtherSet(t *testing.T) {
	for name, tc := range map[string]struct {
		between Entry
		fails   string // the call that fails once
		told    int    // in the log, of a set that has the name
	}{
		"other labels":                    {entry(org, "ci", Profile{Name: "big", Labels: []string{"go"}}), "", 1},
		"other labels, after silence":     {entry(org, "ci", Profile{Name: "big", Labels: []string{"go"}}), "by name", 1},
		"other labels, and its row stays": {entry(org, "ci", Profile{Name: "big", Labels: []string{"go"}}), "retired", 2},
		"no labels":                       {entry(org, "ci", Profile{Name: "big"}), "", 1},
		"another group":                   {entry(org, "release", big), "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", small))
				w.run(time.Hour)
				copied := w.book.copied()
				w.entries = append(w.entries, tc.between)
				w.run(time.Hour)
				theirs := maps.Clone(w.sets)
				w.book = copied
				w.entries[1] = entry(org, "ci", big)
				w.calls = nil
				w.fails = func(c call) error {
					if c.what == tc.fails && w.count(tc.fails) == 1 {
						return silence()
					}
					return nil
				}
				w.run(time.Hour)
				for id := range theirs {
					if w.sets[id] == nil {
						t.Errorf("the set %+v is deleted, and nothing says whose it is", theirs[id])
					}
				}
				if len(w.sets) != 3 || w.count("make") != 1 || w.count("delete") != 0 || len(w.book.rows) != 2 || !w.serves("java") {
					t.Errorf("it is made %d times, and there are %d sets and %d rows", w.count("make"), len(w.sets), len(w.book.rows))
				}
				said := w.log.String()
				if n := strings.Count(said, "does not know"); n != tc.told || strings.Contains(said, "nobody answers") != (tc.fails != "") {
					t.Errorf("the log tells of it %d times:\n%s", n, said)
				}
			})
		})
	}
}

// TestEachNameIsTried until one is of nobody, also when a pass is not enough.
func TestEachNameIsTried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		for n := range tries + 20 {
			name := labels.Name{Profile: "small", Architecture: labels.X64, Instance: "b7f3c1d2", Number: int64(n + 1)}.String()
			w.last++
			w.sets[w.last] = &set{Set{GitHubID: w.last, RunnerGroupGitHubID: 1, Name: name, Labels: []string{"small", "old"}}, w.targets[one], time.Now()}
		}
		w.run(time.Hour)
		if len(w.book.rows) != 1 || !w.serves("small") || w.count("make") != 1 || w.count("delete") != 0 {
			t.Errorf("after %d sets were made the rows are %+v", w.count("make"), w.book.rows)
		}
	})
}

// TestALabelThatAServerDoesNotTake: only a server of its own needs another version or a setting.
func TestALabelThatAServerDoesNotTake(t *testing.T) {
	for server, tells := range map[string]bool{"github.com": false, "octo.ghe.com": false, "ghes.example.com": true} {
		r := row(1, large(func(w *Wanted) { w.Target.Server = server }))
		err := differs(Set{GitHubID: 1, RunnerGroupGitHubID: 2, Name: r.Name, Labels: []string{"large"}}, r)
		if err == nil || !strings.Contains(err.Error(), `it has the labels ["large"] and not ["large" "linux"]`) ||
			strings.Contains(err.Error(), "AllowRunnerScaleSetCustomLabels") != tells {
			t.Errorf("of %s it says %v", server, err)
		}
	}
}

// TestASetThatSomebodyChangedIsMadeAgain: one that is not there any more, or that is another now,
// gives its place to a new one.
func TestASetThatSomebodyChangedIsMadeAgain(t *testing.T) {
	for name, change := range map[string]func(w *world){
		"deleted":       func(w *world) { delete(w.sets, 1) },
		"other labels":  func(w *world) { w.sets[1].Labels = []string{"big"} },
		"another group": func(w *world) { w.sets[1].RunnerGroupGitHubID = 3 },
		"another name":  func(w *world) { w.sets[1].Name = "mine" },
		"made again": func(w *world) { // with the name and the labels, and an id of its own
			again := *w.sets[1]
			again.GitHubID = 9
			w.sets[9] = &again
			delete(w.sets, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", big))
				w.run(10 * time.Minute)
				change(w)
				w.run(2 * time.Hour)
				w.is(org, "2: big java linux")
				if w.sets[1] != nil || !w.serves("java") {
					t.Errorf("GitHub has %v, and it is served: %t", w.sets, w.serves("java"))
				}
			})
		})
	}
}

// TestASetThatSomebodyChangedWaitsForItsRunners, which stay with its row and its id beside the new
// one. So does one with fewer labels now, as one that GitHub made otherwise than asked.
func TestASetThatSomebodyChangedWaitsForItsRunners(t *testing.T) {
	for name, change := range map[string]func(w *world){
		"fewer labels": func(w *world) { w.sets[1].Labels = []string{"big"} },
		"deleted":      func(w *world) { delete(w.sets, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(org, "ci", big))
				w.run(10 * time.Minute)
				change(w)
				left := len(w.sets)
				w.book.runners = []Runner{{ID: 1, ScaleSetID: w.book.rows[0].ID}}
				w.run(time.Hour)
				if first := w.book.rows[0]; len(w.sets) != left+1 || first.State != Retiring || first.GitHubID != 1 || !w.serves("java") {
					t.Errorf("while its runner works GitHub has %v, and the rows are %+v", w.sets, w.book.rows)
				}
				w.book.runners = nil
				w.run(time.Hour)
				w.is(org, "2: big java linux")
			})
		})
	}
}

// TestALostSetIsMissedSoon: GitHub loses a set while its controller runs, and the session that
// does not open any more has it asked for before the hour is over.
func TestALostSetIsMissedSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		start := time.Now()
		var again time.Duration
		w.after = func(c call) {
			if c.what == "make" && time.Since(start) > time.Minute {
				again = time.Since(start)
			}
		}
		w.fails = func(call) error {
			if since := time.Since(start); since >= 20*time.Minute && again == 0 {
				delete(w.sets, 1)
			}
			return nil
		}
		w.run(time.Hour)
		w.is(one, "1: small")
		if again < 20*time.Minute || again > 31*time.Minute {
			t.Errorf("it is made again after %s", again)
		}
	})
}

// TestALostSetTakesNoMoreJobs, also when GitHub refuses to make another one.
func TestALostSetTakesNoMoreJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		start := time.Now()
		w.fails = func(c call) error {
			if time.Since(start) > 20*time.Minute {
				delete(w.sets, 1)
				if c.what == "make" {
					return status(422)
				}
			}
			return nil
		}
		if w.run(time.Hour); w.book.rows[0].State != Failed || len(w.pool.open) != 0 {
			t.Errorf("the pool still serves %v, and the row is %+v", w.pool.open, w.book.rows[0])
		}
	})
}
