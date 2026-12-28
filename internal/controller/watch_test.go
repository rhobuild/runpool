// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// endsBy fails the test unless the controller ends by who has stood still since a moment, after ten
// minutes and not before.
func (s *stand) endsBy(ends <-chan error, since time.Time, who string) {
	s.Helper()
	select {
	case err := <-ends:
		_, named, _ := strings.Cut(fmt.Sprint(err), " in ")
		if took := time.Since(since); named != who || took < still || took > still+2*tick {
			s.Errorf("after %s it ends with: %v", took, err)
		}
	case <-time.After(2 * still):
		s.Error("the controller goes on")
	}
}

// TestALoopThatStandsStillEndsTheController, though the others go on. The error says who it is, and
// what he last failed with.
func TestALoopThatStandsStillEndsTheController(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, ends := s.lives()
		other, hangs := b.begins(state.LoopSessions, "the other"), b.begins(state.LoopSessions, "the one that hangs")
		var last time.Time
		for range 3 {
			last = time.Now()
			hangs.passed(errors.New("no answer"))
			for range 9 {
				other.passed(nil)
				s.pass(time.Minute)
			}
		}
		s.endsBy(ends, last, "the one that hangs, whose last pass failed (no answer)")
	})
}

// TestADiskThatHangsEndsTheController, whoever made the call that waits for it: he may be one who has
// no passes. A read that hangs holds the only connection as a change does.
func TestADiskThatHangsEndsTheController(t *testing.T) {
	t.Parallel()
	for what, hangs := range map[string]func(s *stand, mended <-chan struct{}) error{
		"change": func(s *stand, _ <-chan struct{}) error {
			return s.store.Update(s.Context(), func(*state.Tx) error { return nil })
		},
		"read": func(s *stand, mended <-chan struct{}) error {
			return s.store.View(s.Context(), func(*state.View) error { <-mended; return nil })
		},
	} {
		t.Run(what, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				_, ends := s.lives()
				defer s.store.Break(statetest.Commits, statetest.Hangs())()
				mended := make(chan struct{})
				defer close(mended)
				began := time.Now()
				go hangs(s, mended) //nolint:errcheck // it only waits for the disk
				s.endsBy(ends, began, "a call to the state")
			})
		})
	}
}

// TestAStateThatGivesNoAnswerEndsNoController, since a new one would find the same disk: each loop goes
// on. Once the state takes the signs again, each has the moment of its pass, and who hangs since then
// does not look alive.
func TestAStateThatGivesNoAnswerEndsNoController(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("linux", 1)).keep()
		b.signs.Go(func() { b.Beats.Run(b.inside) })
		s.pass(time.Minute)
		disk := b.Beats.begins(state.LoopDisk, "the look at the disk")
		mend := s.store.Break(statetest.Everything, statetest.Never())
		var last time.Time
		for range 60 {
			last = time.Now()
			disk.passed(nil)
			s.pass(time.Minute)
		}
		mend()
		s.pass(time.Minute)
		if at := s.sign(state.LoopDisk).LastHeartbeatAt; at.Sub(last).Abs() > time.Millisecond {
			s.Errorf("the sign came %s after the pass", at.Sub(last))
		}
		if n := strings.Count(s.logged(), "the signs of life"); n != 1 {
			s.Errorf("the log says it %d times", n)
		}
		b.leave() // It fails the test when the controller was ended.
	})
}

// asleep is a context on a machine that goes to sleep when somebody first asks for its end.
type asleep struct {
	context.Context
	sleeps func()
}

func (a asleep) Done() <-chan struct{} {
	a.sleeps()
	return a.Context.Done()
}

// TestAMachineThatSleptEndsNoController: the clock went on for a night in which nobody could work.
func TestAMachineThatSleptEndsNoController(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := newBeats(s.store.Store, s.log)
		b.begins(state.LoopCount, "the count")
		const night = 8 * time.Hour
		ctx, end := context.WithTimeout(s.Context(), night+still/2)
		defer end()
		if err := b.Watch(asleep{ctx, sync.OnceFunc(func() { <-time.After(night) })}); err != nil {
			s.Error(err)
		}
	})
}
