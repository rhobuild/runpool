// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestWhatAnotherPartSaidStays, whether GitHub answers for the set or not, and one that failed
// keeps its own reason.
func TestWhatAnotherPartSaidStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(other, "", small))
		w.fails = func(c call) error {
			if c.what == "make" && c.url == other {
				return status(403)
			}
			return nil
		}
		w.run(10 * time.Minute)
		w.book.rows[0].ErrorInfo = ErrorInfo{Code: "session_down", Message: "no session for ten minutes", Since: time.Now()}
		want := map[string]string{"101/Default/small": "session_down", "102/Default/small": "credential_refused"}
		for _, err := range []error{nil, status(500)} {
			w.fails = func(c call) error {
				if strings.HasPrefix(c.what, "by ") {
					return err
				}
				if c.what == "make" {
					return status(403)
				}
				return nil
			}
			if w.run(time.Hour); !maps.Equal(w.codes(), want) {
				t.Errorf("with %v the state says %v; want %v", err, w.codes(), want)
			}
		}
	})
}

// TestEachMissingGroupIsSaid: a row says one reason alone, and the target says the others.
func TestEachMissingGroupIsSaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small))
		w.run(10 * time.Minute)
		w.entries = []Entry{entry(org, "one", small), entry(org, "two", small)}
		w.run(time.Hour)
		var said []string
		for _, r := range w.book.rows {
			said = append(said, r.ErrorInfo.Message)
		}
		for _, t := range w.book.unserved {
			said = append(said, t.Message)
		}
		slices.Sort(said)
		if want := []string{`there is no runner group "one"`, `there is no runner group "two"`}; !slices.Equal(said, want) {
			t.Errorf("the state says %q; want %q", said, want)
		}
	})
}

// TestARowSaysNothingOfAnotherTarget, though its set serves on while nobody knows whether that one
// is its own by another name.
func TestARowSaysNothingOfAnotherTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		w.entries = []Entry{entry(other, "", small)}
		delete(w.targets, other)
		w.run(time.Hour)
		if want := map[string]string{other + "/": "credential_refused"}; !maps.Equal(w.codes(), want) || !w.serves("small") {
			t.Errorf("the state says %v; want %v, with the set that there is", w.codes(), want)
		}
	})
}

// TestTheLogHasTheRequests that failed, for whoever asks GitHub about them, and says a failure once
// though each one has another id.
func TestTheLogHasTheRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small, big))
		asked := 0
		w.fails = func(c call) error {
			if c.what == "make" {
				asked++
				return &Failure{Status: 422, Request: fmt.Sprintf("ABCD:%d", asked), Err: errors.New("it is refused")}
			}
			return nil
		}
		w.run(time.Hour)
		if said := w.log.String(); strings.Count(said, "\n") != 1 || !strings.Contains(said, "[ABCD:1 ABCD:2]") {
			t.Errorf("after %d requests the log says %q", asked, said)
		}
	})
}

// TestALongReasonIsWrittenOnce, though the book keeps the beginning of it alone.
func TestALongReasonIsWrittenOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		w.fails = func(c call) error {
			if c.what == "by id" {
				return &Failure{Status: 500, Err: errors.New(strings.Repeat("a long answer ", 200))}
			}
			return nil
		}
		if w.run(time.Hour); w.count("error") != 1 {
			t.Errorf("it is written %d times", w.count("error"))
		}
	})
}

// TestAReasonThatGoesOnIsWritten: the next one begins as the one that the row has.
func TestAReasonThatGoesOnIsWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		says := "no answer"
		w.fails = func(c call) error {
			if c.what == "by id" {
				return &Failure{Status: 500, Err: errors.New(says)}
			}
			return nil
		}
		w.run(time.Hour)
		says += ", for the third time"
		if w.run(time.Hour); w.book.rows[0].ErrorInfo.Message != says {
			t.Errorf("the row says %+v; want %q", w.book.rows[0].ErrorInfo, says)
		}
	})
}

// TestAFailedMakingIsSaidAfterASilence: the row has the silence of a pass before, and says how the
// making failed though the same silence comes after it.
func TestAFailedMakingIsSaidAfterASilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.fails = func(c call) error {
			switch {
			case c.what == "make":
				return status(501)
			case c.what == "by name" && w.count("by name") != 2:
				return silence()
			}
			return nil
		}
		if w.run(20 * time.Second); w.book.rows[0].ErrorInfo.Message != "nobody answers" {
			t.Fatalf("before the making the row says %+v", w.book.rows[0].ErrorInfo)
		}
		if w.run(20 * time.Second); !strings.Contains(w.book.rows[0].ErrorInfo.Message, "status 501") {
			t.Errorf("after %s the row does not say how the making failed: %+v", steps(w.calls), w.book.rows[0].ErrorInfo)
		}
	})
}

// TestARowSaysNothingOfAGroupThatIsThere, though the set in that group cannot be made yet and the
// former one serves on.
func TestARowSaysNothingOfAGroupThatIsThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "ci", small))
		w.run(10 * time.Minute)
		w.entries = []Entry{entry(org, "new", small)}
		w.run(time.Hour)
		if want := map[string]string{"201/CI/small": "runner_group_missing"}; !maps.Equal(w.codes(), want) {
			t.Fatalf("before the group is there the state says %v; want %v", w.codes(), want)
		}
		w.targets[org].groups = append(w.targets[org].groups, RunnerGroup{GitHubID: 9, Name: "new"})
		w.fails = func(c call) error {
			if c.what == "make" {
				return status(500)
			}
			return nil
		}
		w.run(time.Hour)
		if want := map[string]string{"201/new/small": "github_failing"}; !maps.Equal(w.codes(), want) || !w.serves("small") {
			t.Errorf("the state says %v; want %v, with the former set", w.codes(), want)
		}
	})
}

// TestAReasonOutlastsItsController: the next one says nothing else before it asked GitHub.
func TestAReasonOutlastsItsController(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small))
		w.run(10 * time.Minute)
		w.fails = func(c call) error {
			if c.what == "target id" {
				return status(500)
			}
			return nil
		}
		w.run(time.Hour)
		since := w.book.rows[0].ErrorInfo.Since
		w.run(time.Hour)
		if e := w.book.rows[0].ErrorInfo; e.Code != "github_failing" || !e.Since.Equal(since) {
			t.Errorf("the row says %+v; want what it says since %s", e, since)
		}
	})
}

// TestAReasonKeepsItsBeginning, though GitHub is asked each hour for the set that it makes
// otherwise.
func TestAReasonKeepsItsBeginning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", big))
		w.alters = func(s *Set) { s.Labels = []string{s.Name} }
		start := time.Now()
		w.run(10 * time.Hour)
		if since := w.book.rows[0].ErrorInfo.Since; since.Sub(start) > time.Minute || w.count("make") < 9 {
			t.Errorf("after %d sets were made it failed since %s; want %s", w.count("make"), since, start)
		}
	})
}

// TestAnAddressIsToldOnce, by the first of the entries that ask for it with the same group: a
// book keeps one reason for each, and would refuse them all. That the credential of the second
// one has an entry of another group before them changes nothing.
func TestAnAddressIsToldOnce(t *testing.T) {
	const capitals = "https://github.com/Octo-Org"
	refused := entry(org, "missing", small)
	refused.Credential = "token"
	for name, entries := range map[string][]Entry{
		"two entries":                     {refused, entry(capitals, "Missing", big)},
		"two, after one of another group": {entry(capitals, "ci", small), refused, entry(capitals, "Missing", big)},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t, entries...)
			w.targets[capitals] = w.targets[org]
			w.fails = func(c call) error {
				if c.credential == "token" {
					return status(403)
				}
				return nil
			}
			w.run(10 * time.Minute)
			if want := map[string]string{org + "/missing": "credential_refused"}; !maps.Equal(w.codes(), want) {
				t.Errorf("%s: the state says %v; want %v", name, w.codes(), want)
			}
		})
	}
}

// TestEachGroupOfAnAddressIsTold: two that GitHub does not have are two reasons, and one
// alone would leave the other entry with no set and no word of it.
func TestEachGroupOfAnAddressIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "missing", small), entry(org, "absent", big))
		w.run(10 * time.Minute)
		if want := map[string]string{org + "/missing": GroupMissing, org + "/absent": GroupMissing}; !maps.Equal(w.codes(), want) {
			t.Errorf("the state says %v; want %v", w.codes(), want)
		}
	})
}
