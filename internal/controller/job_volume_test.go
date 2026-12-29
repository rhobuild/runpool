// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// made are the cache volumes that the machine has for its instance and for no runner, by their names.
func (s *stand) made() (names []string) {
	for _, one := range s.engine.Left() {
		if one.Owner == (engine.Owner{Instance: "one", Part: engine.PartCache}) {
			names = append(names, one.Name)
		}
	}
	slices.Sort(names)
	return names
}

// written are the cache volumes that the store has, each with the row of the runner that has it, or 0.
func (s *stand) written() map[string]int64 {
	s.Helper()
	all := map[string]int64{}
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		volumes, err := v.Volumes()
		for _, one := range volumes {
			all[one.Name] = one.RunnerID
		}
		return err
	}))
	return all
}

// volumeOf is the cache volume that the runner of a job has or had, or empty.
func (s *stand) volumeOf(run simulator.Run) string {
	s.Helper()
	runner := s.github.Job(run).Runner
	for _, one := range s.engine.Made() {
		if one.Owner.Part == engine.PartCapsule && one.Owner.Runner == runner {
			return one.Volumes[capsule.CacheFolder]
		}
	}
	s.Errorf("no capsule was made for the job %+v", s.github.Job(run))
	return ""
}

// cached begins a controller whose repository asks for a cache volume, or not.
func (s *stand) cached(asks bool, profiles ...config.Profile) *begun {
	s.Helper()
	b := s.begin(profiles...)
	b.caches = asks
	return b.keep()
}

// TestAVolumeIsOfOneJobAtATime: two jobs of a repository have one each, though they are of two sets,
// and the next one has that of the job which ended. They stay for the jobs that come.
func TestAVolumeIsOfOneJobAtATime(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 16 << 30
		b := s.cached(true, whole("linux"), whole("java"))
		s.pass(5 * time.Minute)
		long, short := s.runs(2*time.Hour, "linux"), s.runs(20*time.Minute, "java")
		s.pass(10 * time.Minute)
		first, second, holders := s.volumeOf(long), s.volumeOf(short), s.written()
		if first == second || holders[first] == 0 || holders[second] == 0 || holders[first] == holders[second] {
			s.Fatalf("two jobs have the volumes %q and %q, and the store says %v", first, second, holders)
		}
		s.pass(20 * time.Minute)
		third := s.runs(time.Minute, "linux")
		s.pass(10 * time.Minute)
		if got := s.volumeOf(third); !s.succeeded(short) || !s.succeeded(third) || got != second {
			s.Errorf("beside a job that goes on the next one has the volume %q; want %q", got, second)
		}
		s.pass(2 * time.Hour)
		b.leave()
		if left := s.made(); !s.succeeded(long) || len(left) != 2 || !slices.Contains(left, first) || !slices.Contains(left, second) {
			s.Errorf("the machine has the volumes %q; want %q and %q", left, first, second)
		}
		for name, holder := range s.written() {
			if holder != 0 {
				s.Errorf("the volume %s is still of the runner %d", name, holder)
			}
		}
		s.quiet()
	})
}

// TestARepositoryThatAsksForNoVolumeGetsNone beside one that does: what a job leaves there is found by
// the next one, which may be of a stranger. GitHub counts the sets of each repository by itself, so by
// its number one could be taken for the other.
func TestARepositoryThatAsksForNoVolumeGetsNone(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 16 << 30
		b := s.begin(whole("linux"))
		b.caches, b.beside = true, "acme/open"
		b.keep()
		s.pass(5 * time.Minute)
		if rows := s.sets(); len(rows) != 2 || rows[0].GitHubID != rows[1].GitHubID {
			s.Fatalf("the sets are %+v; want two of one number", rows)
		}
		asks := s.runs(time.Minute, "linux")
		beside := s.github.Queue(simulator.Job{Repository: b.beside, Labels: []string{"linux"}, Lasts: time.Minute})
		s.pass(10 * time.Minute)
		if volume, none := s.volumeOf(asks), s.volumeOf(beside); volume == "" || none != "" {
			s.Errorf("the job of the one that asks has the volume %q, and that of the other %q", volume, none)
		}
		b.leave()
		s.quiet()
	})
}

// TestAJobGetsWhatItsTargetAsksForNow: whether there is a volume is of the configuration, and one that
// is asked for again is the one of before. While a controller goes on, a repository may be known by
// another of its addresses, which asks for none.
func TestAJobGetsWhatItsTargetAsksForNow(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 16 << 30
		var got []string
		for _, asks := range []bool{false, true, false, true} {
			b := s.cached(asks, whole("linux"))
			run := s.runs(time.Minute, "linux")
			s.pass(10 * time.Minute)
			got = append(got, s.volumeOf(run))
			b.leave()
		}
		b, r := s.begin(whole("linux")), s.sets()[0]
		for _, asks := range []bool{true, false} {
			r.Credential, r.CacheVolume = "token", asks
			b.Serve(r)
		}
		run := s.runs(time.Minute, "linux")
		s.pass(10 * time.Minute)
		got = append(got, s.volumeOf(run))
		b.leave()
		if got[0] != "" || got[1] == "" || got[2] != "" || got[3] != got[1] || got[4] != "" {
			s.Errorf("the volumes are %q", got)
		}
	})
}

// TestAVolumeIsWrittenBeforeItIsMade: a controller that is killed between the two leaves one that the
// store knows and nobody else. The next one makes no capsule for that runner, whose volume goes to the
// next job.
func TestAVolumeIsWrittenBeforeItIsMade(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 16 << 30
		mend := s.engine.Break(enginetest.MakeVolume, enginetest.Never())
		b := s.cached(true, whole("linux"))
		run := s.runs(time.Minute, "linux")
		s.until("the store has a volume", func() bool { return len(s.written()) == 1 })
		if made := s.made(); len(made) != 0 {
			s.Errorf("the machine has the volumes %q before the store has them", made)
		}
		b.kill()
		mend()
		b = s.cached(true, whole("linux"))
		s.until("the job is done", func() bool { return s.succeeded(run) })
		s.pass(time.Minute)
		written, got := s.written(), s.volumeOf(run)
		if holder, is := written[got]; len(written) != 1 || !is || holder != 0 || !slices.Equal(s.made(), []string{got}) {
			s.Errorf("the store has %v, the machine %q, and the job had %q", written, s.made(), got)
		}
		b.leave()
		s.quiet()
	})
}
