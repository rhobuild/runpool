// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// errorOf is what the row of a set says that is wrong.
func (s *stand) errorOf(r scalesets.Row) scalesets.ErrorInfo {
	s.Helper()
	for _, now := range s.sets() {
		if now.ID == r.ID {
			return now.ErrorInfo
		}
	}
	return scalesets.ErrorInfo{}
}

// TestAProfileThatNeverFitsIsSaid in the row of its set and once in the log, while the others serve.
// The next controller has another size for it and takes that away.
func TestAProfileThatNeverFitsIsSaid(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("large", 2), sized("linux", 1)).keep()
		s.pass(5 * time.Minute)
		waits, beside := s.runs(time.Minute, "large"), s.runs(time.Minute, "linux")
		s.pass(5 * time.Minute)
		rows := s.sets()
		if len(rows) != 2 {
			s.Fatalf("the sets are %+v", rows)
		}
		large, linux := rows[0], rows[1]
		if e := large.ErrorInfo; e.Code != configInvalid || !strings.Contains(e.Message, "the profile large can never run on this machine") || time.Since(e.Since) < 9*time.Minute {
			s.Errorf("its row says %+v", e)
		}
		if linux.ErrorInfo.Code != "" || !s.succeeded(beside) || !s.github.Job(waits).Assigned.IsZero() {
			s.Errorf("the row of the other says %+v, and the jobs are %+v and %+v", linux.ErrorInfo, s.github.Job(waits), s.github.Job(beside))
		}
		if n := strings.Count(s.logged(), "can never run on this machine"); n != 1 {
			s.Errorf("the log says it %d times: %s", n, s.logged())
		}
		b.leave()
		if e := s.errorOf(large); e.Code != configInvalid {
			s.Errorf("after the stop its row says %+v", e)
		}
		next := s.begin(sized("large", 1), sized("linux", 1)).keep()
		s.pass(5 * time.Minute)
		if e := s.errorOf(large); e.Code != "" || !s.succeeded(waits) {
			s.Errorf("with a size that fits its row says %+v, and its job is %+v", e, s.github.Job(waits))
		}
		next.leave()
		s.quiet(simulator.JobWaits)
	})
}

// TestAWrongFileClosesItsProfileAlone: the row of its set and the log say which file it is, once, and
// no job of it is taken until a controller reads the file right. The machine serves the others, and
// what is wrong of the size of the same profile is told beside it. The row has the name of the profile
// in the capitals of before.
func TestAWrongFileClosesItsProfileAlone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		places int64 // of the profile
		says   []string
	}{
		"it fits":         {1, []string{"the files of the profile java: runpool.yaml:7:5: profiles[1].files: it is a folder"}},
		"it does not fit": {2, []string{"the files of the profile java: ", "the profile java can never run on this machine"}},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				b := s.begin(sized("Java", 1), sized("linux", 1)).keep()
				s.pass(5 * time.Minute)
				b.leave()
				s.files = map[string]config.Files{"java": wrong}
				b = s.begin(sized("java", tc.places), sized("linux", 1)).keep()
				s.pass(5 * time.Minute)
				waits, beside := s.runs(time.Minute, "java"), s.runs(time.Minute, "linux")
				s.pass(5 * time.Minute)
				java, linux := s.sets()[0], s.sets()[1]
				for _, says := range tc.says {
					if !strings.Contains(java.ErrorInfo.Message, says) || strings.Count(s.logged(), says) != 1 {
						s.Errorf("its row says %+v, and the log %s; want %q", java.ErrorInfo, s.logged(), says)
					}
				}
				if java.ErrorInfo.Code != configInvalid || linux.ErrorInfo.Code != "" || !s.succeeded(beside) || !s.github.Job(waits).Assigned.IsZero() {
					s.Errorf("the rows say %+v and %+v, and the jobs are %+v and %+v", java.ErrorInfo, linux.ErrorInfo, s.github.Job(waits), s.github.Job(beside))
				}
				b.leave()
				s.files = nil
				b = s.begin(sized("java", 1), sized("linux", 1)).keep()
				s.pass(5 * time.Minute)
				if e := s.errorOf(java); e.Code != "" || !s.succeeded(waits) {
					s.Errorf("with the file as it should be its row says %+v, and its job is %+v", e, s.github.Job(waits))
				}
				b.leave()
				s.quiet(simulator.JobWaits)
			})
		})
	}
}

// TestAReasonIsThatOfNow, also when it begins as the one of the last controller, and a set beside it
// serves. The reason has the name of the profile as the file has it now.
func TestAReasonIsThatOfNow(t *testing.T) {
	t.Parallel()
	wide := config.Profile{Name: "large", CPU: 32e9, Memory: 1}
	for name, tc := range map[string]struct {
		rooms         [2]int64
		first, second config.Profile
		says          string
	}{
		"another reason": {[2]int64{1, 1}, sized("large", 2), config.Profile{Name: "large", CPU: 2, Memory: 2, Swap: 1 << 30}, "of swap"},
		"another figure": {[2]int64{1e9, 16e9}, wide, wide, "may have 16"},
		"another name":   {[2]int64{1, 1}, sized("large", 2), sized("Large", 2), "the profile Large can"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room = tc.rooms[0]
				b := s.begin(tc.first, sized("linux", 1)).keep()
				s.pass(5 * time.Minute)
				large := s.sets()[0]
				if large.ErrorInfo.Code != configInvalid || strings.Contains(large.ErrorInfo.Message, tc.says) {
					s.Fatalf("its row says %+v", large.ErrorInfo)
				}
				b.leave()
				s.room = tc.rooms[1]
				b = s.begin(tc.second, sized("linux", 1)).keep()
				run := s.runs(time.Minute, "linux")
				s.pass(5 * time.Minute)
				if e := s.errorOf(large); !strings.Contains(e.Message, tc.says) || !s.succeeded(run) {
					s.Errorf("its row says %+v, want %q in it; the job of the other set is %+v", e, tc.says, s.github.Job(run))
				}
				b.leave()
			})
		})
	}
}

// TestALongReasonIsWrittenOnce, though the store keeps no more than its beginning.
func TestALongReasonIsWrittenOnce(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		long := strings.Repeat("large", 300)
		b, r := s.begin(sized(long, 2)), s.serving("linux")
		r.Profile = long
		b.Serve(r)
		s.pass(0)
		if r.ErrorInfo = s.errorOf(r); r.ErrorInfo.Code != configInvalid {
			s.Fatalf("its row says %+v", r.ErrorInfo)
		}
		mend := s.store.Break(statetest.Writes, statetest.Always(errors.New("it is written again")))
		b.Serve(r)
		s.pass(0)
		if strings.Contains(s.logged(), "it is written again") {
			s.Error("the same reason is written again")
		}
		mend()
		b.leave()
	})
}

// TestASetThatRetiresHasNoReason, though it was served as the row still said.
func TestASetThatRetiresHasNoReason(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 2)), s.serving("linux")
		s.must(SetBook{s.store.Store}.RetireScaleSet(s.Context(), r.ID))
		b.Serve(r)
		s.pass(0)
		if e := s.errorOf(r); e.Code != "" {
			s.Errorf("its row says %+v", e)
		}
		b.leave()
	})
}

// TestWhatSomebodyElseFoundStays in the row until he takes it away, also when it came after the row
// was read.
func TestWhatSomebodyElseFoundStays(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r, book := s.begin(sized("linux", 2)), s.serving("linux"), SetBook{s.store.Store}
		s.must(book.SetScaleSetError(s.Context(), r.ID, "github_failing", "it failed"))
		for range 2 {
			b.Serve(r)
			s.pass(0)
			if e := s.errorOf(r); e.Code != "github_failing" {
				s.Fatalf("its row says %+v", e)
			}
			r.ErrorInfo = s.errorOf(r)
		}
		s.must(book.ClearScaleSetError(s.Context(), r.ID))
		r.ErrorInfo = scalesets.ErrorInfo{}
		b.Serve(r)
		s.pass(0)
		if e := s.errorOf(r); e.Code != configInvalid {
			s.Errorf("then its row says %+v", e)
		}
		b.leave()
		// The next one has a size that fits, and by now the row says another thing.
		next := s.begin(sized("linux", 1))
		r.ErrorInfo = s.errorOf(r)
		s.must(SetBook{s.store.Store}.SetScaleSetError(s.Context(), r.ID, "github_failing", "it failed"))
		next.Serve(r)
		s.pass(0)
		if e := s.errorOf(r); e.Code != "github_failing" {
			s.Errorf("with a size that fits its row says %+v", e)
		}
		next.leave()
	})
}

// TestWhatTheStoreRefusesIsWrittenLater, and the log says once that it does not take it.
func TestWhatTheStoreRefusesIsWrittenLater(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, one, two := s.begin(sized("linux", 2), sized("java", 2)), s.serving("linux"), s.serving("java")
		mend := s.store.Break(statetest.Writes, statetest.Always(errors.New("the disk is full")))
		for range 5 {
			b.Serve(one)
			b.Serve(two)
			s.pass(time.Minute)
		}
		if n := strings.Count(s.logged(), "the state does not take which profiles take no job here"); n != 1 {
			s.Errorf("the log says %d times that the store refuses: %s", n, s.logged())
		}
		mend()
		b.Serve(one)
		b.Serve(two)
		s.pass(0)
		if first, second := s.errorOf(one), s.errorOf(two); first.Code != configInvalid || second.Code != configInvalid {
			s.Errorf("the rows say %+v and %+v", first, second)
		}
		b.leave()
	})
}

// TestAWriteThatAStopCutsIsNoTrouble of the store.
func TestAWriteThatAStopCutsIsNoTrouble(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 2)), s.serving("linux")
		mend := s.store.Break(statetest.Writes, statetest.Never())
		b.Serve(r)
		s.pass(time.Second)
		b.stop()
		b.many.Wait()
		if strings.Contains(s.logged(), "the state does not take") {
			s.Errorf("the log says %s", s.logged())
		}
		mend()
		b.kill()
	})
}

// TestAStopWithACauseIsNoTrouble of the store either, which gives that cause for a change that the stop
// ended before it was kept.
func TestAStopWithACauseIsNoTrouble(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("linux", 1))
		cut := s.store.Update(b.servings.inside, func(*state.Tx) error {
			b.servings.end(errUnleft)
			return nil
		})
		if !errors.Is(cut, errUnleft) {
			t.Fatalf("the change ended with %v; want the cause of the stop", cut)
		}
		if b.tells(&b.refused, "a change", cut); s.logged() != "" {
			t.Errorf("the log says %s", s.logged())
		}
		for _, err := range []error{errors.New("the disk is full"), nil, errors.New("the disk is full")} {
			b.tells(&b.refused, "a change", err)
		}
		if n := strings.Count(s.logged(), "the disk is full"); n != 2 {
			t.Errorf("a disk that is full twice as the stop comes is told %d times: %s", n, s.logged())
		}
		b.kill()
	})
}
