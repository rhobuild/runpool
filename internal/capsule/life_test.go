// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestAnEngineThatFailsEndsNoJob: whatever is asked of it while one runs.
func TestAnEngineThatFailsEndsNoJob(t *testing.T) {
	for name, c := range map[string]struct {
		trouble func(s *stage)
		told    string
	}{
		"it is killed and comes back": {func(s *stage) { away(s, time.Minute, 5*time.Minute) }, engine.ErrUnavailable.Error()},
		"it is away as the job ends": {func(s *stage) {
			away(s, 9*time.Minute, 5*time.Minute)
			s.Break(enginetest.Output, enginetest.Times(2, engine.ErrUnavailable))
		}, engine.ErrUnavailable.Error()},
		"it loses the answer about the credential": {func(s *stage) {
			s.Break(enginetest.Input, enginetest.Done(1, engine.ErrUnavailable).After(1))
		}, "the credential may not have reached the capsule: "},
		"it cannot say how it is": {func(s *stage) {
			time.Sleep(9 * time.Minute) //nolint:forbidigo // the clock of the bubble
			s.Break(enginetest.Wait, enginetest.Times(3, engine.ErrUnavailable))
		}, engine.ErrUnavailable.Error()},
		"what the job said has no end": {func(s *stage) {
			time.Sleep(time.Minute) //nolint:forbidigo // the clock of the bubble
			up := s.Down(true)
			s.Break(enginetest.Output, enginetest.Endless())
			s.Break(enginetest.Wait, enginetest.Times(2, engine.ErrUnavailable))
			up()
		}, "it ended, and what it said did not in 10s"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, nil, func(t *testing.T, s *stage) {
				go c.trouble(s)
				synctest.Wait()
				ctx, end := context.WithTimeout(t.Context(), time.Hour)
				defer end()
				state, err := s.maker.Run(ctx, s.job, s.ask("7 after 10m"), s.tell())
				if err != nil || state.Code != 7 {
					t.Errorf("it ended with %d, %v", state.Code, err)
				}
				synctest.Wait()
				if !strings.Contains(strings.Join(s.trouble, "\n"), c.told) {
					t.Errorf("this is told: %q, want %q", s.trouble, c.told)
				}
				if once := slices.Compact(slices.Sorted(slices.Values(s.trouble))); len(once) != len(s.trouble) {
					t.Errorf("of %d troubles %d are told again", len(s.trouble), len(s.trouble)-len(once))
				}
				s.clean(t)
			})
		})
	}
}

// away kills the engine after a time, and brings it back after another.
func away(s *stage, after, long time.Duration) {
	time.Sleep(after) //nolint:forbidigo // the clock of the bubble
	up := s.Down(true)
	time.Sleep(long) //nolint:forbidigo // the same
	up()
}

// TestTheLastWordsAreAskedForTwice: they say why, and the engine may lose them once.
func TestTheLastWordsAreAskedForTwice(t *testing.T) {
	play(t, nil, late(time.Minute, says(protocol.Word{Word: protocol.Failed, Why: "Docker fell"}, protocol.NoRunner)), func(t *testing.T, s *stage) {
		go func() {
			time.Sleep(30 * time.Second) //nolint:forbidigo // the clock of the bubble
			up := s.Down(true)
			time.Sleep(time.Minute + again/2) //nolint:forbidigo // the same, and between two questions
			s.Break(enginetest.Output, enginetest.Times(2, engine.ErrUnavailable))
			up()
		}()
		if _, err := s.run(t, "0 after 1s"); err == nil || !strings.Contains(err.Error(), "the capsule: Docker fell") {
			t.Errorf("it says %v", err)
		}
	})
}

// TestAJobWhoseContainerIsTakenAway ends, and nobody knows how.
func TestAJobWhoseContainerIsTakenAway(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		gone := make(chan struct{})
		time.AfterFunc(time.Minute, func() { defer close(gone); s.clean(t) })
		ctx, end := context.WithTimeout(t.Context(), time.Hour)
		defer end()
		defer func() { <-gone }()
		if _, err := s.maker.Run(ctx, s.job, s.ask("7 after 10m"), s.tell()); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("it says %v", err)
		}
	})
}

// TestWhatIsNotReadIsTold: a job may write without end.
func TestWhatIsNotReadIsTold(t *testing.T) {
	floods := func(ctx context.Context, p enginetest.Process) int {
		code := goodCapsule(ctx, p)
		fmt.Fprintln(p.Out, strings.Repeat("x", protocol.MaxLine))
		return code
	}
	play(t, nil, floods, func(t *testing.T, s *stage) {
		if state, err := s.run(t, "7 after 10m"); err != nil || state.Code != 7 {
			t.Errorf("it ended with %d, %v", state.Code, err)
		}
		if want := "the capsule: it said more than is read, and some of it nobody heard"; !slices.Contains(s.trouble, want) {
			t.Errorf("this is told: %q", s.trouble)
		}
	})
}

// TestALaterControllerStaysWithAJob that the one before it began, and with no other.
func TestALaterControllerStaysWithAJob(t *testing.T) {
	play(t, endsWith(4, 30*time.Minute, goodGateway), nil, func(t *testing.T, s *stage) {
		for runner, credential := range map[string]string{"r1": "9 after 1h", "r2": "8 after 1h"} {
			s.job.Runner = runner
			first, stop := context.WithCancel(t.Context())
			time.AfterFunc(time.Minute, stop)
			if _, err := s.maker.Run(first, s.job, s.ask(credential), s.tell()); !errors.Is(err, context.Canceled) {
				t.Fatalf("a controller that stops says %v", err)
			}
		}
		synctest.Wait()
		s.busy, s.trouble = 0, nil
		up := s.Down(true)
		if _, err := s.maker.Stay(t.Context(), "one", "r1", s.tell()); !errors.Is(err, engine.ErrUnavailable) || errors.Is(err, engine.ErrNotFound) {
			t.Errorf("with no engine it says %v", err)
		}
		up()
		s.maker.Engine = partly{s.Engine}
		state, err := s.maker.Stay(t.Context(), "one", "r1", s.tell())
		synctest.Wait()
		if err != nil || state.Code != 9 || s.busy != 1 {
			t.Errorf("it ended with %d, %v, and was busy %d times", state.Code, err, s.busy)
		}
		for _, want := range []string{"the job goes on and reaches nothing: the gateway ended with 4", "what there is of r1: " + errPart.Error()} {
			if count := len(slices.DeleteFunc(slices.Clone(s.trouble), func(said string) bool { return said != want })); count != 1 {
				t.Errorf("%q is told %d times in %q", want, count, s.trouble)
			}
		}
		s.maker.Engine = s.Engine
		s.clean(t, "r2")
		if _, err := s.maker.Stay(t.Context(), "one", "r1", s.tell()); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("of one that is not there it says %v", err)
		}
	})
}

// TestAJobOutlivesItsGateway: it goes on with no way out, and that is told with its reason.
func TestAJobOutlivesItsGateway(t *testing.T) {
	short := func(ctx context.Context, p enginetest.Process) int {
		endsWith(0, time.Minute, goodGateway)(ctx, p)
		return says(protocol.Word{Word: protocol.Failed, Why: "the names broke"}, 4)(ctx, p)
	}
	play(t, short, nil, func(t *testing.T, s *stage) {
		if state, err := s.run(t, "3 after 5m"); err != nil || state.Code != 3 {
			t.Errorf("it ended with %d, %v", state.Code, err)
		}
		if want := "the job goes on and reaches nothing: the gateway ended with 4: the names broke"; !slices.Contains(s.trouble, want) {
			t.Errorf("this is told: %q", s.trouble)
		}
	})
}

// TestOneRunnerIsStoppedAndNoOther: it has the time of its limits, and then the engine ends it.
func TestOneRunnerIsStoppedAndNoOther(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.maker.Engine = deaf{s.Engine, ofAll}
		time.AfterFunc(time.Minute, func() {
			if err := s.maker.Stop(t.Context(), "one", "r1"); err != nil {
				t.Error(err)
			}
		})
		ends := map[string]int{}
		for _, runner := range []string{"r1", "r2"} {
			s.job.Runner = runner
			begun := time.Now()
			state, err := s.run(t, "7 after 10m")
			if err != nil {
				t.Fatal(err)
			}
			if ends[runner] = state.Code; runner == "r1" && time.Since(begun).Round(time.Second) != time.Minute+s.job.Limits.Stop {
				t.Errorf("it ended after %s", time.Since(begun))
			}
		}
		if ends["r1"] == 7 || ends["r2"] != 7 {
			t.Errorf("they ended with %v; want 7 of the one that nobody stopped", ends)
		}
		if err := s.maker.Stop(t.Context(), "one", "r3"); err != nil {
			t.Errorf("one that is not there: %v", err)
		}
		s.Break(enginetest.Owned, enginetest.Times(1, engine.ErrUnavailable))
		if err := s.maker.Stop(t.Context(), "one", "r1"); !errors.Is(err, engine.ErrUnavailable) {
			t.Errorf("of an engine that does not answer it says %v", err)
		}
	})
}

func TestOneRunnerIsRemovedAndNoOther(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.maker.Engine = deaf{s.Engine, ofAll}
		left := func() map[string]int {
			by := map[string]int{}
			for _, one := range s.Left() {
				by[one.Owner.Runner]++
			}
			return by
		}
		for _, runner := range []string{"r1", "r2"} {
			s.job.Runner = runner
			if _, err := s.run(t, "0 after 1s"); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.maker.Remove(t.Context(), "one", "r1"); err != nil {
			t.Fatal(err)
		}
		if by := left(); by["r1"] != 0 || by["r2"] < 3 || by[""] != 2 {
			t.Errorf("left by runner: %v", by)
		}
		if err := s.maker.Remove(t.Context(), "one", "r2"); err != nil {
			t.Fatal(err)
		}
		// Nothing uses the uplink and the cache now, so the engine would let them go.
		if err := s.maker.Remove(t.Context(), "one", ""); err == nil || !maps.Equal(left(), map[string]int{"": 2}) {
			t.Errorf("with no name it says %v, and this is left by runner: %v", err, left())
		}
	})
}
