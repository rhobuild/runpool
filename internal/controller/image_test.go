// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// add gives a runner of a set its row as the pool does.
func (s *stand) add(name string, purpose runners.Purpose, of set) (runners.Runner, error) {
	return s.book().AddRunner(s.Context(), runners.Runner{Name: name, Purpose: purpose, ScaleSetID: of.id, Profile: of.name, Size: one},
		runners.Resources{NanoCPUs: s.room, MemoryBytes: s.room})
}

func (s *stand) retireImages() {
	s.Helper()
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error { return tx.RetireImages("java") }))
}

// TestARunnerKeepsTheImageThatItBeganWith: another one is in force before its capsule is made, and
// then the configuration names neither. The store has it for as long as the runner is there.
func TestARunnerKeepsTheImageThatItBeganWith(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c, first := s.control(of, new(runners.Hold), day), s.image
		r, err := c.Crew.Add("runner-1", func() (runners.Runner, error) { return s.add("runner-1", runners.Job, of) })
		s.must(err)
		s.force("2")
		c.many.Go(func() { c.Start(c.ctx, c.writing, r, day) })
		s.pass(5 * time.Minute)
		s.retireImages()
		forget := func() error {
			return s.store.Update(s.Context(), func(tx *state.Tx) error { return tx.ForgetImage(first.Reference, first.Digest) })
		}
		if row := runnerOf(s.rows()[r.ID]); s.began[r.Name] != first || row.Image != first || row.State != runners.Registered {
			s.Errorf("its capsule was made in %+v, and the store has %+v", s.began[r.Name], row)
		}
		if err := forget(); !errors.Is(err, state.ErrWrongState) {
			s.Errorf("while it is there its image is forgotten with %v", err)
		}
		s.pass(6 * time.Minute)
		if end := s.end(r.ID); end.ExitCode == nil || *end.ExitCode != 0 || end.StopReason != "" {
			s.Errorf("it finished with %+v", end)
		}
		s.quiet()
		s.must(forget())
	})
}

// TestNobodyBeginsInNoImage, nor in a scale set that is retired: it has no row, so nobody makes it.
// The refusal is of that runner alone, since the store takes those of others.
func TestNobodyBeginsInNoImage(t *testing.T) {
	t.Parallel()
	for name, is := range map[string]func(s *stand, of set){
		"its profile has none in force": func(s *stand, of set) { s.bare = of.name },
		"it retires":                    func(s *stand, _ set) { s.retireImages() },
		"the store does not have it":    func(s *stand, _ set) { s.image.Digest = "9" },
		"its set is retired": func(s *stand, of set) {
			s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
				return errors.Join(tx.RetireScaleSet(of.id), tx.MarkScaleSetRetired(of.id))
			}))
		},
	} {
		for _, purpose := range []runners.Purpose{runners.Job, runners.Probe} {
			t.Run(fmt.Sprint(name, "/", purpose), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					of := s.set("linux")
					is(s, of)
					if _, err := s.add("runner-1", purpose, of); !errors.Is(err, runners.ErrOver) {
						s.Errorf("the store gives %v", err)
					}
					if rows := s.rows(); len(rows) != 0 {
						s.Errorf("the store has %+v", rows)
					}
				})
			})
		}
	}
}

// TestNobodyBeginsWithNoRoom beside the others in the store, which is no refusal of that runner alone.
func TestNobodyBeginsWithNoRoom(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		_, err := s.add("runner-1", runners.Job, of)
		s.must(err)
		if _, err := s.add("runner-2", runners.Job, of); !errors.Is(err, state.ErrNoRoom) || errors.Is(err, runners.ErrOver) || len(s.rows()) != 1 {
			s.Errorf("the store gives %v, and has %+v", err, s.rows())
		}
	})
}

// TestAProfileWithNoImageHoldsNobody: its jobs wait for an image, and those of another profile have
// the machine meanwhile.
func TestAProfileWithNoImageHoldsNobody(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of, other := s.set("linux"), s.set("windows")
		s.bare = of.name
		p := s.pool(of, other)
		waits := p.works(of, time.Minute)
		p.works(other, 2*time.Minute)
		s.pass(time.Minute)
		if rows := s.rows(); len(rows) != 1 || rows[1].ScaleSetID != other.id {
			s.Errorf("the store has %+v", rows)
		}
		s.mu.Lock()
		s.bare = ""
		s.mu.Unlock()
		s.pass(5 * time.Minute)
		if job := s.github.Job(waits); job.Result != simulator.Succeeded {
			s.Errorf("once its profile has an image the job is %+v", job)
		}
		p.kill()
		s.quiet()
	})
}

// TestAnImageThatLacksSomethingIsCounted for it and for the scale set, whose next start waits. For the
// scale set alone counts what the engine could not do, and what the helper found out of order in the
// capsule, which a slow or a full machine gives with a good image too.
func TestAnImageThatLacksSomethingIsCounted(t *testing.T) {
	t.Parallel()
	refuses := func(call enginetest.Call) func(*stand) {
		return func(s *stand) { s.engine.Break(call, enginetest.Done(1, engine.ErrUnavailable)) }
	}
	says := func(after time.Duration, w protocol.Word) func(*stand) {
		return func(s *stand) { s.slow, s.refuses = after, w }
	}
	for name, tc := range map[string]struct {
		fails   func(s *stand)
		ofImage int
	}{
		"it lacks a program":            {says(0, lacking), 1},
		"nothing is heard":              {says(time.Hour, lacking), 0},
		"its Docker had no time":        {says(2*time.Minute, failed("Docker did not answer: it had 2m0s, and it said nothing")), 0},
		"its Docker ended":              {says(time.Second, failed("Docker ended before it answered: exit status 1: no space left on device")), 0},
		"its runner had no time":        {says(40*time.Second, failed(`the version of the runner: it had 30s: ""`)), 0},
		"the kernel gives no way out":   {says(0, failed("the default route by 10.0.0.2: network is unreachable")), 0},
		"the kernel sets no limit":      {says(0, failed("the capsule was given no controller")), 0},
		"no network could be made":      {refuses(enginetest.OpenJobNetwork), 0},
		"no container could be made":    {refuses(enginetest.Create), 0},
		"no file could be given to it":  {refuses(enginetest.Copy), 0},
		"no container could be started": {refuses(enginetest.Start), 0},
	} {
		for _, purpose := range []runners.Purpose{runners.Job, runners.Probe} {
			t.Run(fmt.Sprint(name, "/", purpose), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					of := s.set("linux")
					tc.fails(s)
					c := s.control(of, new(runners.Hold), day)
					c.start(purpose)
					s.pass(5 * time.Minute)
					if ofSet, ofImage := s.failures(of); ofSet != 1 || ofImage != tc.ofImage {
						s.Errorf("%d starts of the set failed, and %d of the image: %s", ofSet, ofImage, s.logged())
					}
					s.quiet()
				})
			})
		}
	}
}

// TestAGoodStartInAnySetEndsTheFailuresOfItsImage, and those of its own set alone.
func TestAGoodStartInAnySetEndsTheFailuresOfItsImage(t *testing.T) {
	t.Parallel()
	for _, purpose := range []runners.Purpose{runners.Job, runners.Probe} {
		t.Run(string(purpose), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of, other := s.set("linux"), s.set("windows")
				fails := func() {
					s.refuses = lacking
					s.control(of, new(runners.Hold), day).start(runners.Job)
					s.pass(time.Minute)
					s.refuses = protocol.Word{}
				}
				fails()
				fails()
				if ofSet, ofImage := s.failures(of); ofSet != 2 || ofImage != 2 {
					s.Errorf("%d starts of the set failed, and %d of the image", ofSet, ofImage)
				}
				s.control(other, new(runners.Hold), time.Minute).start(purpose)
				s.pass(5 * time.Minute)
				if ofSet, ofImage := s.failures(of); ofSet != 2 || ofImage != 0 {
					s.Errorf("after it %d starts of the set failed, and %d of the image", ofSet, ofImage)
				}
				fails()
				if ofSet, ofImage := s.failures(of); ofSet != 3 || ofImage != 1 {
					s.Errorf("then %d starts of the set failed, and %d of the image", ofSet, ofImage)
				}
			})
		})
	}
}

// TestOnlyAGoodJobRetiresTheImageBefore: what a runner did says that jobs run in the current image when
// it had one, and it ended by itself with no error.
func TestOnlyAGoodJobRetiresTheImageBefore(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		idle bool
		end  runners.End
		want state.ImageState
	}{
		"it went well":                {end: runners.End{ExitCode: new(0)}, want: state.ImageRetiring},
		"it had no job":               {idle: true, end: runners.End{ExitCode: new(0)}, want: state.ImagePrevious},
		"it ended with an error":      {end: runners.End{ExitCode: new(1)}, want: state.ImagePrevious},
		"nobody knows how it ended":   {want: state.ImagePrevious},
		"it was stopped at its limit": {end: runners.End{ExitCode: new(0), StopReason: runners.JobTimeout}, want: state.ImagePrevious},
		"it went on after its job":    {end: runners.End{ExitCode: new(0), StopReason: runners.JobCompleted}, want: state.ImagePrevious},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of, book := s.set("linux"), s.book()
				s.force("2")
				r, err := s.add("runner-1", runners.Job, of)
				s.must(errors.Join(err, book.MarkRunnerProvisioned(s.Context(), r.ID), book.MarkRunnerRegistered(s.Context(), r.ID, 1, time.Now().Add(day))))
				if !tc.idle {
					s.must(book.RecordRunnerBusy(s.Context(), r.ID, time.Now()))
				}
				s.must(book.MarkRunnerFinished(s.Context(), r.ID, tc.end))
				if got := s.images()["1"].State; got != tc.want {
					s.Errorf("the one before is %s; want %s", got, tc.want)
				}
			})
		})
	}
}

// TestThePreviousImageStaysUntilAJobFinished in the current one, by itself. A start that went well
// is not enough, and nor is a job in another image.
func TestThePreviousImageStaysUntilAJobFinished(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		runs := func(purpose runners.Purpose, lasts, limit time.Duration, meanwhile func()) {
			if purpose == runners.Job {
				s.queue(of, lasts)
			}
			s.control(of, new(runners.Hold), limit).start(purpose)
			s.pass(time.Minute)
			meanwhile()
			s.pass(20 * time.Minute)
		}
		is := func(when string, want state.ImageState) {
			s.Helper()
			if got := s.images()["1"].State; got != want {
				s.Errorf("%s the one before is %s; want %s", when, got, want)
			}
		}
		runs(runners.Job, 10*time.Minute, day, func() { s.force("2") })
		is("after a job in itself", state.ImagePrevious)
		runs(runners.Probe, 0, day, func() {})
		is("after a probe", state.ImagePrevious)
		runs(runners.Job, 10*time.Minute, 5*time.Minute, func() {})
		is("after a job that was stopped", state.ImagePrevious)
		runs(runners.Job, 10*time.Minute, day, func() { is("while a job runs", state.ImagePrevious) })
		is("after a job", state.ImageRetiring)
	})
}

// TestEachStartIsToldOnce of a store that refuses any one of the writes: what a runner says of its
// scale set and of its image is in the change of its own step, which is made once.
func TestEachStartIsToldOnce(t *testing.T) {
	t.Parallel()
	const writes = 6 // the most that a runner has after its row
	for name, tc := range map[string]struct {
		says protocol.Word
		want int // failures
	}{"it fails": {lacking, 2}, "it goes well": {protocol.Word{}, 0}} {
		for taken := range writes {
			for how, fault := range map[string]statetest.Fault{"refused": statetest.Times(1, errDisk), "lost": statetest.Done(1, errDisk)} {
				t.Run(fmt.Sprintf("%s/%s after %d", name, how, taken), func(t *testing.T) {
					play(t, nil, func(s *stand) {
						of := s.set("linux")
						s.refuses = lacking
						c := s.control(of, new(runners.Hold), day)
						c.start(runners.Job)
						s.pass(time.Minute)
						s.refuses = tc.says
						s.queue(of, time.Minute)
						s.store.Break(statetest.Writes, fault.After(taken+1))
						c.start(runners.Job)
						s.pass(10 * time.Minute)
						if ofSet, ofImage := s.failures(of); ofSet != tc.want || ofImage != tc.want {
							s.Errorf("%d starts of the set failed, and %d of the image", ofSet, ofImage)
						}
						s.quiet(simulator.JobUnserved)
					})
				})
			}
		}
	}
}

// TestAStepThatIsToldAgainSaysNothingMore of the scale set nor of the image, whose failures may be
// those of other runners by then.
func TestAStepThatIsToldAgainSaysNothingMore(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 2
		of := s.set("linux")
		good, err := s.add("runner-1", runners.Job, of)
		s.must(err)
		bad, err := s.add("runner-2", runners.Job, of)
		s.must(err)
		failed := runners.End{NoJob: true, Failed: &runners.StartFailure{Wait: time.Minute, OfImage: true}}
		for range 2 {
			s.must(s.book().MarkRunnerProvisioned(s.Context(), good.ID))
			s.must(s.book().MarkRunnerFinished(s.Context(), bad.ID, failed))
		}
		if ofSet, ofImage := s.failures(of); ofSet != 1 || ofImage != 1 {
			s.Errorf("%d starts of the set failed, and %d of the image", ofSet, ofImage)
		}
	})
}

// TestTheCountOfAScaleSetIsKept: how many jobs it has, and which of its runners have none of them.
func TestTheCountOfAScaleSetIsKept(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, time.Minute)
		id, book := s.control(of, new(runners.Hold), day).start(runners.Job), s.book()
		s.pass(5 * time.Minute)
		finished := s.rows()[id].FinishedAt
		s.must(book.RecordAssignedJobs(s.Context(), of.id, runners.Number{AssignedJobs: 3, CountedAt: time.Now()}))
		s.must(book.RecordJobsUncounted(s.Context(), of.id, finished))
		if r, there := s.rows()[id]; !there || !r.AbsentFromAssignedJobsSince.IsZero() {
			s.Errorf("of a runner that finished at that moment the store has %+v", r)
		}
		s.must(book.RecordJobsUncounted(s.Context(), of.id, finished.Add(time.Second)))
		if rows := s.rows(); len(rows) != 0 {
			s.Errorf("the store has %+v", rows)
		}
		s.must(s.store.View(s.Context(), func(v *state.View) error {
			all, err := v.ScaleSets()
			if err == nil && all[0].AssignedJobs != 3 {
				s.Errorf("it has %d jobs", all[0].AssignedJobs)
			}
			return err
		}))
		s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
			return errors.Join(tx.RetireScaleSet(of.id), tx.MarkScaleSetRetired(of.id))
		}))
		if err := errors.Join(book.RecordAssignedJobs(s.Context(), of.id, runners.Number{AssignedJobs: 1, CountedAt: time.Now()}), book.RecordJobsUncounted(s.Context(), of.id, finished)); !errors.Is(err, runners.ErrOver) {
			s.Errorf("of a set that is retired it gives %v", err)
		}
	})
}
