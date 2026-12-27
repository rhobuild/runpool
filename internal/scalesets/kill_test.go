// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestKilledAtEachStep ends a controller before and after each of its calls, and another one
// goes on. In the end GitHub has the sets that the configuration asks for and no other, and the
// store knows each of them. On the way the world refuses a deletion that comes too soon.
func TestKilledAtEachStep(t *testing.T) {
	type sets map[string][]string
	lose := func(c call) error {
		if c.what == "make" || c.what == "delete" {
			return silence()
		}
		return nil
	}
	fewer := func(s *Set) { s.Labels = s.Labels[:1] }
	named := func(s *Set) { s.Labels = []string{s.Name} }
	for name, tc := range map[string]struct {
		change func(w *world)
		want   sets
		failed int // the rows of sets that GitHub does not make as asked
	}{
		"the first start": {func(w *world) {
			w.sets, w.book.rows, w.last = map[int]*set{}, nil, 0
		}, sets{one: {"1: small"}, org: {"2: big java linux", "2: small"}}, 0},
		"other labels": {func(w *world) {
			w.entries[1] = entry(org, "ci", Profile{Name: "big", Labels: []string{"go"}}, small)
		}, sets{one: {"1: small"}, org: {"2: big go", "2: small"}}, 0},
		"another group": {func(w *world) {
			w.entries[1] = entry(org, "release", big, small)
		}, sets{one: {"1: small"}, org: {"3: big java linux", "3: small"}}, 0},
		"another address": {func(w *world) {
			w.entries[0] = entry(other, "", small)
		}, sets{one: nil, other: {"1: small"}, org: {"2: big java linux", "2: small"}}, 0},
		"a lost answer": {func(w *world) {
			w.entries = append(w.entries, entry(other, "", big))
			w.loses = lose
		}, sets{one: {"1: small"}, other: {"1: big java linux"}, org: {"2: big java linux", "2: small"}}, 0},
		"fewer labels than asked": {func(w *world) {
			w.entries, w.alters = append(w.entries, entry(other, "", big)), fewer
		}, sets{one: {"1: small"}, other: nil, org: {"2: big java linux", "2: small"}}, 1},
		"its name for its one label": {func(w *world) {
			w.entries, w.alters = append(w.entries, entry(other, "", big)), named
		}, sets{one: {"1: small"}, other: nil, org: {"2: big java linux", "2: small"}}, 1},
		"both": {func(w *world) {
			w.entries, w.alters, w.loses = append(w.entries, entry(other, "", big)), fewer, lose
		}, sets{one: {"1: small"}, other: nil, org: {"2: big java linux", "2: small"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			// told is a run in which the controller dies at a call, or never at zero.
			told := func(at int, done bool) (calls int) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t, entry(one, "", small), entry(org, "ci", big, small))
					w.run(10 * time.Minute)
					tc.change(w)
					w.calls = nil
					w.killed = func(n int) (bool, bool) { return n == at, done }
					died := w.run(50 * time.Minute)
					if died != (at > 0) {
						t.Fatalf("the controller died: %t", died)
					}
					if calls = len(w.calls); died {
						w.run(time.Hour)
					}
					for url, want := range tc.want {
						w.is(url, want...)
					}
					rows := tc.failed
					for _, want := range tc.want {
						rows += len(want)
					}
					if wrong := w.codes(); len(w.book.rows) != rows || len(wrong) != tc.failed {
						t.Errorf("the store has %d sets, with %v", len(w.book.rows), wrong)
					}
					if t.Failed() {
						t.Logf("killed at the call %d, done: %t, of %s", at, done, steps(w.calls))
					}
				})
				return calls
			}
			for at := range told(0, false) {
				told(at+1, false)
				told(at+1, true)
				if t.Failed() {
					return
				}
			}
		})
	}
}

// TestKilledBeforeTheFileIsAsItWas ends a controller before and after each of its calls, and the
// next one has the configuration of before. What GitHub made for a row goes with it, also when it
// is not as the row asked: nobody else would ever take it away.
func TestKilledBeforeTheFileIsAsItWas(t *testing.T) {
	as := func(*Set) {}
	for name, tc := range map[string]struct {
		entry  Entry // that the controller which is killed has
		alters func(s *Set)
	}{
		"one profile more":           {entry(org, "ci", small, big), as},
		"other labels":               {entry(org, "ci", Profile{Name: "small", Labels: []string{"go"}}), as},
		"another group":              {entry(org, "release", small), as},
		"fewer labels than asked":    {entry(org, "ci", small, big), func(s *Set) { s.Labels = s.Labels[:1] }},
		"its name for its one label": {entry(org, "ci", small, big), func(s *Set) { s.Labels = []string{s.Name} }},
		"runners that update":        {entry(org, "ci", small, big), func(s *Set) { s.Updates = true }},
	} {
		t.Run(name, func(t *testing.T) {
			told := func(at int, done bool) (calls int) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t, entry(org, "ci", small))
					w.run(10 * time.Minute)
					before := w.entries
					w.entries, w.alters, w.calls = []Entry{tc.entry}, tc.alters, nil
					w.killed = func(n int) (bool, bool) { return n == at, done }
					w.run(20 * time.Minute)
					calls = len(w.calls)
					w.entries, w.alters = before, as
					w.killed = func(int) (bool, bool) { return false, false }
					w.run(2 * time.Hour)
					w.is(org, "2: small")
					if len(w.book.rows) != 1 || strings.Contains(w.log.String(), "does not know") {
						t.Errorf("killed at the call %d, done: %t, the store has %+v, and the log says\n%s", at, done, w.book.rows, w.log.String())
					}
				})
				return calls
			}
			for at := range told(0, false) {
				told(at+1, false)
				told(at+1, true)
			}
		})
	}
}

// TestWhatFailsIsDoneLater has the first three calls of each kind fail, of the store and of
// GitHub, with what they do done or not.
func TestWhatFailsIsDoneLater(t *testing.T) {
	for _, made := range []bool{false, true} {
		t.Run(fmt.Sprintf("it is done: %t", made), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(org, "ci", big, small))
				failed := map[string]int{}
				fail := func(c call) error {
					failed[c.what]++
					switch {
					case failed[c.what] > 3:
						return nil
					case c.url == "":
						return errors.New("the disk is full")
					case c.what == "make" && !made:
						return status(422)
					}
					return status(500)
				}
				if made {
					w.loses = fail
				} else {
					w.fails = fail
				}
				w.alters = func(s *Set) { s.Labels = s.Labels[:1] }
				w.run(50 * time.Minute)
				w.alters = func(*Set) {}
				w.run(3 * time.Hour)
				w.is(one, "1: small")
				w.is(org, "2: big java linux", "2: small")
				clear(failed)
				w.sets[w.last].Labels = nil // Somebody changes one there.
				w.run(3 * time.Hour)
				w.is(org, "2: big java linux", "2: small")
				clear(failed)
				r := w.book.rows[0]
				w.book.runners = []Runner{{ID: 1, ScaleSetID: r.ID, RemovedAt: time.Now().Add(-lapses)}}
				w.entries = []Entry{entry(org, "ci", Profile{Name: "big"}, small)}
				w.run(3 * time.Hour)
				w.is(one)
				w.is(org, "2: big", "2: small")
				if wrong := w.codes(); len(wrong) > 0 || !strings.Contains(w.log.String(), "the disk is full") {
					t.Errorf("there is %v, and the log says\n%s", wrong, w.log.String())
				}
			})
		})
	}
}

func steps(calls []call) string {
	var all []string
	for _, c := range calls {
		all = append(all, fmt.Sprint(c.what, " ", c.of))
	}
	return fmt.Sprint(slices.Compact(all))
}
