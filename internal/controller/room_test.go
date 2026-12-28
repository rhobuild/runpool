// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

func TestAControllerStartsOnTheDiskThatItsJobsFilled(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "ended", "/ends")
		s.runner(instance, "never-started", "")
		s.runner(instance, "at-work", "/runs")
		s.runner("another", "of-another", "/ends")
		s.fills = "ended"
		ended := s.capsule("ended")
		if !ended.Ended.Equal(ended.Started.Add(works)) {
			t.Fatalf("the runner that ended is %+v", ended)
		}
		if store := s.opens(dir); store.Instance() != instance {
			t.Errorf("the store is of %s; want %s", store.Instance(), instance)
		}
		s.hasStill("at-work", "of-another")
		for runner, want := range map[string][]string{
			"ended":         {"removed what", "exitCode=7", "endedAt=" + ended.Ended.Format("2006-01-02T15:04:05.000Z07:00")},
			"never-started": {"removed what"},
			"at-work":       {"stays"},
		} {
			line := s.line(runner)
			if strings.Count(line, "\n") != 1 || slices.ContainsFunc(want, func(part string) bool { return !strings.Contains(line, part) }) {
				t.Errorf("the log says of the runner %s: %q; want one line with %q", runner, line, want)
			}
			if runner != "ended" && (strings.Contains(line, "exitCode") || strings.Contains(line, "endedAt")) {
				t.Errorf("the log says how the runner %s ended, which did not: %q", runner, line)
			}
		}
	})
}

// TestWorkThatLostItsContainerIsRemoved: a removal that was cut leaves the volume, and that
// is what fills a disk.
func TestWorkThatLostItsContainerIsRemoved(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.must(s.MakeVolume(s.Context(), "work", engine.Owner{Instance: instance, Part: engine.PartWork, Runner: "gone"}))
		s.fills = "gone"
		s.opens(dir)
	})
}

// TestWhatIsOfNoRunnerStays also when no runner keeps it in use.
func TestWhatIsOfNoRunnerStays(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		_, err := s.Uplink(s.Context(), instance)
		s.must(err)
		s.uplinks[instance] = true
		s.runner("another", "of-another", "/ends")
		s.fills = "of-another"
		s.refuses(dir, s, state.ErrDiskFull)
		s.hasStill("of-another")
	})
}

// TestARunnerStaysForAnyContainerOfItThatRuns, and not for its capsule alone. The engine names
// one that does not run before it, and one after.
func TestARunnerStaysForAnyContainerOfItThatRuns(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "tried", "/ends")
		proof := func(name string) (id string) {
			id, err := s.Create(s.Context(), engine.Container{Name: name, Owner: engine.Owner{Instance: instance, Part: engine.PartProof, Runner: "tried"},
				Image: s.image, Program: []string{"/runs"}, Rights: engine.RightsNone, Limits: limits})
			s.must(err)
			return id
		}
		s.must(s.Start(s.Context(), proof("tries")))
		proof("never-started")
		s.fills = "tried"
		s.refuses(dir, s, state.ErrDiskFull)
		s.hasStill("tried")
	})
}

// TestADiskWithRoomLosesNothing: how a runner ended is read from what it left.
func TestADiskWithRoomLosesNothing(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "ended", "/ends")
		s.opens(dir)
		s.hasStill("ended")
	})
}

func TestARunningJobIsNotRemovedForRoom(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "at-work", "/runs")
		s.fills = "at-work"
		s.refuses(dir, s, state.ErrDiskFull)
		s.hasStill("at-work")
		s.fills = "" // The start that failed has neither the folder nor the name any more.
		s.opens(dir)
	})
}

// halfBlind is an engine that cannot read a capsule, and says so beside all the others.
type halfBlind struct {
	Engine
	runner string
}

func (h halfBlind) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	all, err := h.Engine.Owned(ctx, of)
	return slices.DeleteFunc(all, func(o engine.Object) bool {
		return o.Owner.Runner == h.runner && o.Owner.Part == engine.PartCapsule
	}), errors.Join(err, errors.New("one container cannot be read"))
}

func TestARunnerThatCannotBeReadIsNotRemoved(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "ended", "/ends")
		s.runner(instance, "unread", "/runs")
		s.fills = "ended"
		store, err := s.starts(dir, halfBlind{s, "unread"})
		s.must(err)
		s.must(store.Close())
		s.hasStill("unread")
	})
}

func TestAnEngineThatFailsLeavesTheDiskFull(t *testing.T) {
	t.Parallel()
	broken := errors.New("the engine is broken")
	for name, fault := range map[string]struct {
		call  enginetest.Call
		fault enginetest.Fault
	}{
		"it lists nothing":       {enginetest.Owned, enginetest.Always(broken)},
		"it never answers":       {enginetest.Owned, enginetest.Never()},
		"it removes nothing":     {enginetest.Remove, enginetest.Always(broken)},
		"it never ends to do it": {enginetest.Remove, enginetest.Never()},
	} {
		t.Run(name, func(t *testing.T) {
			atSite(t, func(s *site) {
				dir, instance := s.served()
				s.runner(instance, "ended", "/ends")
				s.fills = "ended"
				defer s.Break(fault.call, fault.fault)()
				s.refuses(dir, s, state.ErrDiskFull)
				s.hasStill("ended")
				if said := s.said.String(); !strings.Contains(said, "error=") || strings.Contains(said, "removed what") {
					t.Errorf("the log does not say why nothing was removed: %s", said)
				}
			})
		})
	}
}

// clinging is an engine that does not end to remove what a runner has.
type clinging struct {
	Engine
	runner string
}

func (c clinging) Remove(ctx context.Context, o engine.Object) error {
	if o.Owner.Runner == c.runner {
		<-ctx.Done()
		return ctx.Err()
	}
	return c.Engine.Remove(ctx, o)
}

func TestARunnerThatDoesNotLeaveKeepsNoOther(t *testing.T) {
	t.Parallel()
	for _, stays := range []string{"a", "c"} {
		t.Run(stays, func(t *testing.T) {
			atSite(t, func(s *site) {
				dir, instance := s.served()
				for _, runner := range []string{"a", "b", "c"} {
					s.runner(instance, runner, "/ends")
				}
				s.fills = "b"
				store, err := s.starts(dir, clinging{s, stays})
				s.must(err)
				s.must(store.Close())
				s.hasStill(stays)
			})
		})
	}
}

// TestAStartWaitsForManyRunnersNoLongerThanForOne: it holds the folder and the instance
// meanwhile, and Docker takes it for a controller that works.
func TestAStartWaitsForManyRunnersNoLongerThanForOne(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		for _, runner := range []string{"a", "b", "c"} {
			s.runner(instance, runner, "/ends")
		}
		s.fills = "a"
		defer s.Break(enginetest.Remove, enginetest.Never())()
		began := time.Now()
		s.refuses(dir, s, state.ErrDiskFull)
		if took := time.Since(began); took > clears+2*answers {
			t.Errorf("the start was refused after %v", took)
		}
	})
}

func TestAnotherFailureRemovesNothing(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, instance := s.served()
		s.runner(instance, "ended", "/ends")
		s.fills = "ended"
		s.must(os.WriteFile(filepath.Join(dir, state.File), []byte(strings.Repeat("a text of somebody\n", 100)), 0o600))
		s.refuses(dir, s, state.ErrNotOurs)
		s.hasStill("ended")
	})
}

func TestTheFirstStartHasNoInstanceToFree(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir := s.TempDir()
		s.runner("another", "of-another", "/ends")
		s.fills = "of-another"
		s.refuses(dir, s, state.ErrDiskFull)
		s.hasStill("of-another")
		if asked := s.Calls(enginetest.Owned); asked > 0 {
			t.Errorf("the engine was asked %d times what an instance has, and there is none", asked)
		}
		s.fills = ""
		s.opens(dir)
	})
}
