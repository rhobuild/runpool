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
		if want := map[string]string{org + "/missing": groupMissing, org + "/absent": groupMissing}; !maps.Equal(w.codes(), want) {
			t.Errorf("the state says %v; want %v", w.codes(), want)
		}
	})
}
