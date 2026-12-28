// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// stopsAt is how old a sign is when a reader takes its loop for one that has stopped.
const stopsAt = 4 * time.Minute

// lives has the signs of life of a controller written, and gives what ends it, if anything does.
func (s *stand) lives() (b *beats, ends <-chan error) {
	b, said := newBeats(s.store.Store, s.log), make(chan error, 1)
	go b.Run(s.Context())
	go func() { said <- b.Watch(s.Context()) }()
	return b, said
}

// sign is what the state says of a loop.
func (s *stand) sign(of state.LoopName) (found state.Loop) {
	s.Helper()
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.Loops()
		for _, one := range all {
			if one.Name == of {
				found = one
			}
		}
		return err
	}))
	return found
}

// TestASignIsOfWhoIsFurthestBehind, so one who hangs is not hidden by the others of his loop, also when
// he has never ended a pass. One who works no more holds it back no longer. There is none before one of
// them has ended a pass, or a controller that has done nothing would look alive.
func TestASignIsOfWhoIsFurthestBehind(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, _ := s.lives()
		one, other := b.begins(state.LoopSessions, "one"), b.begins(state.LoopSessions, "other")
		b.begins("", "one who writes a sign of his own").passed(nil)
		s.pass(time.Minute)
		if at := s.sign(state.LoopSessions).LastHeartbeatAt; !at.IsZero() {
			s.Errorf("before the first pass there is a sign of %s", at)
		}
		// ages has some pass for five minutes, and looks how old the sign is then.
		ages := func(when string, want time.Duration, who ...*pulse) {
			s.Helper()
			for range 5 {
				for _, p := range who {
					p.passed(nil)
				}
				s.pass(time.Minute)
			}
			if age := time.Since(s.sign(state.LoopSessions).LastHeartbeatAt); (age - want).Abs() > time.Second {
				s.Errorf("%s the sign is %s old; want %s", when, age, want)
			}
		}
		ages("while both pass", time.Minute, one, other)
		ages("while one hangs", 6*time.Minute, one)
		other.ends()
		b.begins(state.LoopSessions, "a new one")
		ages("while a new one ends no pass", 5*time.Minute, one)
	})
}

// TestASignSaysWhoFails and since when, though the state keeps only the beginning of a long text, and
// the sign itself is of somebody who passed before.
func TestASignSaysWhoFails(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, _ := s.lives()
		behind, one, other := b.begins(state.LoopSessions, "the one behind"), b.begins(state.LoopSessions, "java"), b.begins(state.LoopSessions, "linux")
		behind.passed(nil)
		s.pass(3 * time.Minute)
		first := time.Now()
		for range 2 {
			one.passed(errors.New(strings.Repeat("no answer ", 200)))
			s.pass(time.Second)
		}
		other.passed(errors.New("refused"))
		s.pass(again)
		if now := s.sign(state.LoopSessions); !strings.Contains(now.Error, "java, linux") || now.ErrorSince.Sub(first).Abs() > time.Millisecond {
			s.Errorf("since %s ago it says %q; want %s", time.Since(now.ErrorSince), now.Error, time.Since(first))
		}
		one.passed(nil)
		other.passed(nil)
		s.pass(again)
		if why := s.sign(state.LoopSessions).Error; why != "" {
			s.Errorf("once all is well it says %q", why)
		}
	})
}

// TestASignGoesByTheClockOfItsReader: once somebody has set it, the sign that is there says another age
// than it did. After a clock that was set back it would look fresh for hours, whoever hangs.
func TestASignGoesByTheClockOfItsReader(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := newBeats(s.store.Store, s.log)
		b.begins(state.LoopCount, "the count").passed(nil)
		for _, set := range []time.Duration{8 * time.Hour, -8 * time.Hour} {
			there := b.due(nil)[0]
			there.LastHeartbeatAt = there.LastHeartbeatAt.Add(-set)
			if len(b.due(map[state.LoopName]state.Loop{there.Name: there})) == 0 {
				s.Errorf("the clock was set by %s, and the sign stays as it was", set)
			}
		}
	})
}

// TestASignIsNeverOldWhileItsLoopPasses, though its passes are as far apart as those of a listener may
// be. A pass each second is no write each second.
func TestASignIsNeverOldWhileItsLoopPasses(t *testing.T) {
	t.Parallel()
	const longest = 3*60 + 45 // seconds
	play(t, nil, func(s *stand) {
		b, _ := s.lives()
		often, seldom := b.begins(state.LoopCount, "the count"), b.begins(state.LoopSessions, "a listener")
		before := s.store.Calls(statetest.Commits)
		for second := range 3600 {
			often.passed(nil)
			if second%longest == 0 {
				seldom.passed(nil)
			}
			s.pass(time.Second)
			if age := time.Since(s.sign(state.LoopSessions).LastHeartbeatAt); second > 5 && age >= stopsAt {
				s.Fatalf("the sign of the listener is %s old", age)
			}
		}
		if n := s.store.Calls(statetest.Commits) - before; n > 100 {
			s.Errorf("in an hour the signs were written %d times", n)
		}
	})
}
