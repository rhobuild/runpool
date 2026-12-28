// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// One job, from its queue to its end, by every call that the product makes.
func TestAJobRunsToItsEnd(t *testing.T) {
	bubble(t, func(b *simulator.Behavior) { b.Completed = simulator.AtOnce }, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}, Lasts: 7 * time.Minute})
		if m := l.poll(1); m == nil || len(m.Assigned) != 1 || m.Assigned[0].SourceRunID != int64(run) ||
			string(m.Assigned[0].TenantKey) != "acme" || string(m.Assigned[0].ProjectKey) != "app" {
			t.Fatalf("message = %+v; want the job of acme/app", m)
		}
		r := l.runner("runner-1")
		<-r.Done()
		var completed int
		for range 3 {
			if m := l.poll(1); m != nil {
				for _, x := range m.Completed {
					completed++
					if x.Result != simulator.Succeeded || string(x.RuntimeName) != "runner-1" || m.Statistics.Assigned != 0 {
						t.Errorf("end = %+v with %+v; want a success on runner-1 and no job left", x, m.Statistics)
					}
				}
			}
		}
		got := w.Job(run)
		if completed != 1 || got.Result != simulator.Succeeded || got.Runner != "runner-1" || got.Returns != 0 ||
			got.Ended.Sub(got.Started) != 7*time.Minute || got.Started.Sub(got.Assigned) != simulator.Measured().Connect {
			t.Errorf("told %d times, job = %+v; want it told once and run for its time", completed, got)
		}
		if err := l.client.RemoveRunner(w.Context(), 1); err == nil {
			t.Error("the runner stayed at GitHub after its job")
		}
	})
}

// An end that is not told leaves the set with the number of its last message.
func TestAnEndMayNotBeTold(t *testing.T) {
	for how, c := range map[string]struct {
		change func(*simulator.Behavior)
		want   int
	}{
		"as it was measured": {nil, 0},
		"with the next poll": {func(b *simulator.Behavior) { b.Completed = simulator.NextPoll }, 1},
	} {
		bubble(t, c.change, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			run := w.Queue(job("linux"))
			l.poll(1)
			r := l.runner("runner-1")
			w.pass(time.Minute)
			w.Finish(run, simulator.Failed)
			<-r.Done()
			told := 0
			for range 10 {
				if m := l.poll(1); m != nil {
					told += len(m.Completed)
				}
			}
			if told != c.want || w.Job(run).Result != simulator.Failed {
				t.Errorf("%s: told %d times, job = %+v; want %d", how, told, w.Job(run), c.want)
			}
		})
	}
}

// A job that no runner takes in time goes back, and its set hears that it was
// cancelled.
func TestAJobThatIsNotTakenGoesBack(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		first := l.poll(1).Assigned[0].SourceWorkloadKey
		var m *githubactions.Message
		lapse := since(func() { m = l.told(1) })
		if len(m.Completed) != 1 || m.Statistics.Assigned != 0 {
			t.Fatalf("message = %+v with %+v; want the end of the job, and none left", m, m.Statistics)
		}
		if x := m.Completed[0]; !x.Canceled || x.RuntimeName != "" || x.SourceWorkloadKey != first {
			t.Errorf("end = %+v; want the first identity cancelled, with no runner", x)
		}
		if want := simulator.Measured().Lapse; lapse != want {
			t.Errorf("back after %s; want %s", lapse, want)
		}
	})
}

// The set that lost a job gets it again, under another identity.
func TestAJobThatWentBackIsGivenAgain(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(job("linux"))
		first := l.poll(1).Assigned[0].SourceWorkloadKey
		l.told(1)
		var m *githubactions.Message
		again := since(func() { m = l.told(1) })
		if len(m.Assigned) != 1 || m.Statistics.Assigned != 1 {
			t.Fatalf("message = %+v with %+v; want the job again, once", m, m.Statistics)
		}
		if x := m.Assigned[0]; x.SourceRunID != int64(run) || x.SourceWorkloadKey == first {
			t.Errorf("assignment = %+v; want the same run under another identity", x)
		}
		if want := simulator.Measured().Return; again != want {
			t.Errorf("again after %s; want %s", again, want)
		}
	})
}

// With no return at all, a job ends the first time that nobody takes it.
func TestAJobThatGoesBackTooOftenEnds(t *testing.T) {
	for _, returns := range []int{simulator.Measured().Returns, 0} {
		bubble(t, func(b *simulator.Behavior) { b.Returns = returns }, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			run := w.Queue(job("linux"))
			given, cancelled := 0, 0
			for w.Job(run).Result == "" {
				if m := l.poll(1); m != nil {
					given += len(m.Assigned)
					cancelled += len(m.Completed)
				}
			}
			if got := w.Job(run); given != returns+1 || cancelled != given || got.Returns != returns || got.Result != simulator.Canceled {
				t.Errorf("given %d times and cancelled %d, job = %+v; want it given once, back %d times and ended", given, cancelled, got, returns)
			}
		})
	}
}

// A job may wait a day from its beginning, also when it went back once.
func TestAJobWaitsNoLongerThanADay(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		run := w.Queue(job("linux"))
		w.pass(24*time.Hour - next)
		if got := w.Job(run).Result; got != "" {
			t.Fatalf("result = %q before a day; want none", got)
		}
		w.pass(2 * next)
		if got := w.Job(run).Result; got != simulator.Canceled {
			t.Errorf("result = %q after a day; want %q", got, simulator.Canceled)
		}
	})
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(job("linux"))
		l.poll(1)
		l.poll(0)
		w.pass(25 * time.Hour)
		if got := w.Job(run); got.Returns != 1 || got.Ended.Sub(got.Queued) != 24*time.Hour {
			t.Errorf("job = %+v; want it back once, and ended a day after it was queued", got)
		}
	})
}

// A person cancels a run that waits, that is assigned and that runs. Only the
// second is told at once: nobody had the first, and the runner of the third
// ends with it. One that is between two sets stays ended, and so does one whose
// runner had gone.
func TestACancelledRun(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		waits := w.Queue(job("linux"))
		w.Cancel(waits)
		if m := l.poll(1); m != nil || w.Job(waits).Result != simulator.Canceled {
			t.Errorf("while it waits: message = %+v, job = %+v; want it ended and nobody told", m, w.Job(waits))
		}

		assigned := w.Queue(job("linux"))
		l.poll(1)
		w.Cancel(assigned)
		if m := l.poll(1); m == nil || len(m.Completed) != 1 || !m.Completed[0].Canceled || m.Statistics.Assigned != 0 {
			t.Errorf("while it is assigned: message = %+v; want its cancellation", m)
		}

		runs := w.Queue(job("linux"))
		l.poll(1)
		r := l.runner("runner-1")
		w.pass(time.Minute)
		w.Cancel(runs)
		<-r.Done()
		if got := w.Job(runs); got.Result != simulator.Canceled || got.Runner != "runner-1" {
			t.Errorf("while it runs: job = %+v; want it cancelled on its runner", got)
		}

		before := w.Job(runs)
		w.pass(time.Minute)
		if w.Cancel(runs); w.Job(runs) != before {
			t.Errorf("once it ended: job = %+v; want %+v still", w.Job(runs), before)
		}

		away := w.Queue(job("linux"))
		l.poll(1)
		w.pass(simulator.Measured().Lapse + simulator.Measured().Return/2)
		w.Cancel(away)
		before = w.Job(away)
		w.pass(time.Minute)
		if got := w.Job(away); got.Result != simulator.Canceled || got.Returns != 1 || got != before {
			t.Errorf("between two sets: job = %+v; want %+v still", got, before)
		}

		alone := w.Queue(job("linux"))
		l.poll(1)
		r = l.runner("runner-2")
		w.pass(time.Minute)
		r.Stop()
		w.Cancel(alone)
		before = w.Job(alone)
		w.pass(simulator.Measured().Lost + next)
		if got := w.Job(alone); got.Result != simulator.Canceled || got != before {
			t.Errorf("with its runner gone: job = %+v; want %+v still", got, before)
		}
	})
}
