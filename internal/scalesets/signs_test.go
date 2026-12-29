// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestASignSaysWhatIsWrong and no row says, for as long as it is so: the book refuses a set of one
// address, and does not say which runners there are. What GitHub refuses of the other one is in a row alone.
func TestASignSaysWhatIsWrong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(org, "ci", small))
		began := time.Now()
		mended := began.Add(100 * time.Minute)
		w.fails = func(c call) error {
			switch {
			case !time.Now().Before(mended):
			case c.what == "ensure" || c.what == "runners":
				return errors.New("the book refuses")
			case c.url == org:
				return status(403)
			}
			return nil
		}
		w.run(5 * time.Hour)
		wrong := 0
		for _, sign := range w.signed {
			text := fmt.Sprint(sign.failed)
			switch after := sign.at.Sub(mended); {
			case sign.at.After(began) && after < 0:
				if wrong++; !strings.Contains(text, one) || !strings.Contains(text, "read the runners: the book refuses") || strings.Contains(text, "403") {
					t.Errorf("%s before it is mended it says %q", -after, text)
				}
			case after > holds+each && sign.failed != nil: // It was asked again by then.
				t.Errorf("%s after it is mended it says %q", after, text)
			}
		}
		if wrong < 90 {
			t.Errorf("there are %d signs while it is wrong", wrong)
		}
	})
}

// TestASignForgetsWhatIsOver, though the set that it was of has a job to wait for: GitHub failed only as
// the controller began, and the book did not take that.
func TestASignForgetsWhatIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(one, "", big))
		w.run(10 * time.Minute)
		w.entries, w.signed = w.entries[1:], nil
		w.book.runners = []Runner{{ID: 1, ScaleSetID: w.book.rows[0].ID}}
		mended := time.Now().Add(3 * time.Minute)
		w.fails = func(c call) error {
			if time.Now().Before(mended) && (c.what == "target id" || c.what == "error") {
				return status(502)
			}
			return nil
		}
		w.run(time.Hour)
		told := slices.ContainsFunc(w.signed, func(s signed) bool { return s.failed != nil })
		if last := w.signed[len(w.signed)-1].failed; !told || last != nil {
			t.Errorf("a sign says that the book fails: %t, and long after that one says %v", told, last)
		}
	})
}

// TestALongPassIsNoSilence, or the controller would end in the middle of it: GitHub takes half a minute
// for each answer, first as it is asked about many addresses, and then as the sets of most of them end.
// Before that, while no entry is left, the book gives no answer to who writes that they are to end, and
// then to who writes that nobody reaches them.
func TestALongPassIsNoSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		var many []Entry
		for i := range 30 {
			e := entry(fmt.Sprintf("https://github.com/octo-org/many-%d", i), "", small, big)
			w.targets[e.Address.URL] = &target{githubID: int64(1000 + i), groups: w.targets[one].groups}
			many = append(many, e)
		}
		w.after = func(c call) {
			if c.credential != "" { // The others are of the store.
				<-time.After(29 * time.Second)
			}
		}
		silent := func(what string) func(c call) error {
			return func(c call) error {
				if c.what != what {
					return nil
				}
				<-time.After(5 * time.Second)
				return context.DeadlineExceeded
			}
		}
		for _, turn := range []struct {
			entries []Entry
			sets    int
			fails   func(c call) error
		}{
			{many, 60, w.fails},
			{nil, 60, silent("retire")},
			{nil, 60, silent("error")},
			{many[:1], 2, w.fails},
		} {
			w.entries, w.fails, w.signed = turn.entries, turn.fails, nil
			last, most := time.Now(), time.Duration(0)
			w.run(3 * time.Hour)
			for _, sign := range append(w.signed, signed{at: time.Now()}) {
				last, most = sign.at, max(most, sign.at.Sub(last))
			}
			if len(w.sets) != turn.sets || most >= state.Silence {
				t.Errorf("GitHub has %d sets of %d addresses, and two signs are %s apart", len(w.sets), len(turn.entries), most)
			}
		}
	})
}
