// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// left are the sets as the next controller finds them.
func (s *stand) left() []runners.Served {
	s.Helper()
	s.store = s.store.Restart()
	sets, err := s.book().Served(s.Context())
	s.must(err)
	return sets
}

// TestTheNextControllerGoesOnFromTheLast, with the jobs of each set and with the pause of one whose
// runners do not start. A set that is retired is of nobody, and one that retires may have runners.
func TestTheNextControllerGoesOnFromTheLast(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of, retires, retired := s.set("linux"), s.set("large"), s.set("small")
		s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
			return errors.Join(tx.RetireScaleSet(retires.id), tx.RetireScaleSet(retired.id), tx.MarkScaleSetRetired(retired.id))
		}))
		moment := func() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }
		said := runners.Number{AssignedJobs: 2, CountedAt: moment()}
		s.must(s.keeps(of, githubactions.Update{ID: 1, Assigned: 2, Counted: true}))
		s.pass(time.Minute)
		s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
			_, first := tx.RecordStartFailure(of.id, time.Minute)
			_, second := tx.RecordStartFailure(of.id, 2*time.Minute)
			return errors.Join(first, second)
		}))
		want := []runners.Served{
			{ScaleSetID: of.id, Profile: "linux", Said: said, Last: runners.Standing{Failures: 2, StartRetryAt: moment().Add(2 * time.Minute)}},
			{ScaleSetID: retires.id, Profile: "large"},
		}
		if got := s.left(); !slices.EqualFunc(got, want, func(a, b runners.Served) bool {
			return a.ScaleSetID == b.ScaleSetID && a.Profile == b.Profile && a.Said == b.Said && a.Last == b.Last
		}) {
			s.Errorf("the next controller finds %+v; want %+v", got, want)
		}
	})
}

// TestSetsThatCannotBeReadAreTold: with none in their place nobody would lead the runners that the
// last controller left.
func TestSetsThatCannotBeReadAreTold(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.set("linux")
		broken := errors.New("the disk fails")
		s.store.Break(statetest.Reads, statetest.Times(1, broken))
		if sets, err := s.book().Served(s.Context()); !errors.Is(err, broken) {
			s.Errorf("it gives %+v and %v; want %v", sets, err, broken)
		}
	})
}

// TestTheNumberOfAMessageIsOfWhenItCame, and not of when the store could take it: what a runner
// showed since then is newer.
func TestTheNumberOfAMessageIsOfWhenItCame(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of, over := s.set("linux"), make(chan error)
		go func() {
			over <- s.store.Update(s.Context(), func(*state.Tx) error { <-time.After(2 * time.Second); return nil })
		}()
		s.pass(time.Second)
		came := time.Now()
		s.must(s.keeps(of, githubactions.Update{ID: 1, Assigned: 1, Counted: true}))
		s.must(<-over)
		if at := s.left()[0].Said.CountedAt; time.Since(came) != time.Second || !at.Equal(came.Truncate(time.Millisecond)) {
			s.Errorf("the number that came at %s and was written at %s is of %s", came, time.Now(), at)
		}
	})
}

// TestTheNumberOfAnOpeningIsKept: no message has to come after it, and GitHub may say none as the
// next session opens. The job would wait for ever.
func TestTheNumberOfAnOpeningIsKept(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, time.Hour)
		s.pass(time.Minute)
		opened := time.Now()
		leave := s.listens(of)
		s.pass(time.Minute)
		leave()
		if left := s.left()[0].Said; left.AssignedJobs != 1 || left.CountedAt.Sub(opened) > time.Second {
			s.Errorf("the next controller finds %+v; want the job that the session said as it opened, at %s", left, opened)
		}
	})
}
