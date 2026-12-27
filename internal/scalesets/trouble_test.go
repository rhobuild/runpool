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

// TestWhatAnotherPartSaidStays, whether GitHub answers for the set or not, and one that is refused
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
		w.book.rows[0].Trouble = Trouble{Code: "session_down", Text: "no session for ten minutes", Since: time.Now()}
		want := map[string]string{"R_1/Default/small": "session_down", "R_2/Default/small": credentialRefused}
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
			if w.run(time.Hour); !maps.Equal(w.troubles(), want) {
				t.Errorf("with %v the state says %v; want %v", err, w.troubles(), want)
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
			if c.what == "by number" {
				return &Failure{Status: 500, Err: errors.New(strings.Repeat("a long answer ", 200))}
			}
			return nil
		}
		if w.run(time.Hour); w.count("trouble") != 1 {
			t.Errorf("it is written %d times", w.count("trouble"))
		}
	})
}

// TestAReasonKeepsItsBeginning, though GitHub is asked each hour for the set that it makes otherwise.
func TestAReasonKeepsItsBeginning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", big))
		w.alters = func(s *Set) { s.Labels = []string{s.Name} }
		start := time.Now()
		w.run(10 * time.Hour)
		if since := w.book.rows[0].Trouble.Since; since.Sub(start) > time.Minute || w.count("make") < 9 {
			t.Errorf("after %d sets were made it is refused since %s; want %s", w.count("make"), since, start)
		}
	})
}
