// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// The seconds of a run, from the first step of its job on GitHub, which ends it at 600 and names nothing. That
// step says when `go tool check jobs` ends, and each limit is counted back from there: what was slow before the
// test takes its time from here, and moves none of them.
const (
	begun   = 240 // the test has begun, or it makes nothing
	served  = 400 // the controller has done all that is asked of it
	looked  = 435 // it was compared with GitHub for the last time
	stepped = 480 // no step goes on
	cleared = 570 // what the test made has left
	ended   = 585 // `go tool check jobs` has ended
)

// clock has the one end that every limit of a run hangs from.
type clock struct {
	ends   time.Time
	broken string // the step that ended the test in its middle
}

func newClock(t *testing.T) *clock {
	t.Helper()
	const name = "RUNPOOL_CONTRACT_ENDS"
	second, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil {
		t.Fatalf("%s has to be the second, since 1970, at which this run ends: %v", name, err)
	}
	k := &clock{ends: time.Unix(second, 0)}
	if late := time.Since(k.at(begun)); late > 0 {
		t.Fatalf("the test begins %s too late to end in its time, so it made nothing", late.Round(time.Second))
	}
	return k
}

func (k *clock) at(second int) time.Time {
	return k.ends.Add(time.Duration(second-ended) * time.Second)
}

// leftOut is why a step was left out: the run is not green then, and its log names the step.
type leftOut struct{ why string }

func (l leftOut) Error() string { return "left out: " + l.why }

// step runs a part of the test, as a test of its own, until a second of the run. One that names what it needs is
// left out when less is left, and also when its time ends in its middle; without it that is a failure. A step
// that ends the test in its middle leaves the ones after it, and each of them says so.
func (k *clock) step(t *testing.T, name string, until int, needs time.Duration, does func(ctx context.Context, t *testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		if k.broken != "" {
			t.Skipf("not reached: the test ended at %q", k.broken)
		}
		over := errors.New("the time that the run has for this ended")
		if needs > 0 {
			if left := time.Until(k.at(until)); left < needs {
				t.Skip(leftOut{fmt.Sprintf("it needs %s, and %s were left", needs, max(left, 0).Truncate(time.Second))})
			}
			over = leftOut{"the time of the run ended in its middle"}
		}
		ctx, done := context.WithDeadlineCause(t.Context(), k.at(until), over)
		defer done()
		k.broken = name
		defer func() {
			if t.Skipped() {
				k.broken = ""
			}
		}()
		does(ctx, t)
		k.broken = ""
	})
}

// again asks each two seconds until nothing is wrong. When its context ends it gives the last two errors, since
// that of the end says nothing of what was asked.
func again(ctx context.Context, ask func(context.Context) error) error {
	for last := error(nil); ; {
		err := ask(ctx)
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return errors.Join(err, last)
		}
		last = err
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}
