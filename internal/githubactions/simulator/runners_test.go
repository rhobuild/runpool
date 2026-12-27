// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"errors"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// A runner takes the job that its set was given first, whatever job it was
// started for, and one with no job waits for the next.
func TestARunnerTakesTheJobThatWasAssignedFirst(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(owner, "linux")
		first := w.Queue(simulator.Job{Repository: "acme/web", Labels: []string{"linux"}})
		second := w.Queue(job("linux"))
		l.poll(3)
		for _, name := range []string{"for-the-second", "for-the-first", "for-nobody"} {
			l.runner(name)
			w.pass(time.Second)
		}
		w.pass(time.Minute)
		third := w.Queue(job("linux"))
		for run, want := range map[simulator.Run]string{first: "for-the-second", second: "for-the-first", third: "for-nobody"} {
			if got := w.Job(run).Runner; got != want {
				t.Errorf("%s has %q; want %q", run, got, want)
			}
		}
	})
}

func TestARunnerIsRegisteredBeforeItStarts(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l, s := w.listen(repository, "linux"), w.service(repository)
		jit, err := l.client.GenerateJITConfig(w.Context(), l.set, "runner-1", "_work")
		if err != nil {
			t.Fatal(err)
		}
		found := func() []any {
			_, all := s.ask(http.MethodGet, tenant+"/distributedtask/pools/0/agents?agentName=runner-1", nil)
			runners, _ := all["value"].([]any)
			return runners
		}
		_, elsewhere := w.service(owner).ask(http.MethodGet, tenant+"/distributedtask/pools/0/agents?agentName=runner-1", nil)
		if elsewhere["count"] != 0.0 {
			t.Errorf("runners of another address = %v; want none", elsewhere)
		}
		if all := found(); len(all) != 1 {
			t.Errorf("runners = %v; want the one that was registered", all)
		} else if r, _ := all[0].(map[string]any); r["id"] != float64(jit.RunnerID) || r["runnerScaleSetId"] != float64(l.set) {
			t.Errorf("runner = %v; want number %d of set %d", r, jit.RunnerID, l.set)
		}
		if err := l.client.RemoveRunner(w.Context(), jit.RunnerID); err != nil {
			t.Fatal(err)
		}
		if all := found(); len(all) != 0 {
			t.Errorf("runners = %v after the removal; want none", all)
		}
	})
}

func TestTwoRunnersOfOneName(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s, other := w.service(repository), w.service(owner)
		s.make(1, "linux")
		other.make(1, "linux")
		ask := func(s *service) (int, map[string]any) {
			return s.ask(http.MethodPost, sets+"/1/generatejitconfig", map[string]any{"name": "runner-1", "workFolder": "_work"})
		}
		if status, _ := ask(s); status != http.StatusOK {
			t.Fatalf("the first: %d; want 200", status)
		}
		if status, _ := ask(other); status != http.StatusOK {
			t.Errorf("at another address: %d; want 200", status)
		}
		if status, body := ask(s); status != http.StatusConflict || body["typeKey"] != "AgentExistsException" {
			t.Errorf("the second: %d %v; want the refusal of a runner that exists", status, body)
		}
	})
}

// GitHub removes a runner with no job, whose program ends, and refuses to
// remove one with a job.
func TestARunnerIsRemovedUnlessItHasAJob(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(1)
		l.runner("busy")
		w.pass(time.Minute)
		idle := l.runner("idle")
		if err := w.client(owner).RemoveRunner(w.Context(), 2); !errors.Is(err, githubactions.ErrRunnerNotFound) {
			t.Errorf("the idle one, at another address: %v; want it not found", err)
		}
		if err := l.client.RemoveRunner(w.Context(), 1); !errors.Is(err, githubactions.ErrJobStillRunning) {
			t.Errorf("the busy one: %v; want the refusal", err)
		}
		if err := l.client.RemoveRunner(w.Context(), 2); err != nil {
			t.Fatalf("the idle one: %v", err)
		}
		<-idle.Done()
		if err := l.client.RemoveRunner(w.Context(), 2); !errors.Is(err, githubactions.ErrRunnerNotFound) {
			t.Errorf("the idle one again: %v; want it not found", err)
		}
	})
}

// The job of a runner that GitHub no longer has goes on to its end.
func TestARunnerMayBeRemovedInTheMiddleOfItsJob(t *testing.T) {
	bubble(t, func(b *simulator.Behavior) { b.RemovesBusy = true }, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}, Lasts: 5 * time.Minute})
		l.poll(1)
		r := l.runner("busy")
		<-r.Busy()
		if err := l.client.RemoveRunner(w.Context(), 1); err != nil {
			t.Fatal(err)
		}
		if err := l.client.RemoveRunner(w.Context(), 1); !errors.Is(err, githubactions.ErrRunnerNotFound) {
			t.Errorf("removed again: %v; want it not found", err)
		}
		<-r.Done()
		if got := w.Job(run); got.Result != simulator.Succeeded || got.Ended.Sub(got.Started) != 5*time.Minute {
			t.Errorf("job = %+v; want it to run to its end", got)
		}
	})
}

func TestAConfigurationStartsOneRunner(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		configure := func(name string) githubactions.JITConfig {
			jit, err := l.client.GenerateJITConfig(w.Context(), l.set, name, "_work")
			if err != nil {
				t.Fatal(err)
			}
			return jit
		}
		used, removed := configure("used"), configure("removed")
		if _, err := w.StartRunner(used.Encoded.Reveal()); err != nil {
			t.Fatal(err)
		}
		if err := l.client.RemoveRunner(w.Context(), removed.RunnerID); err != nil {
			t.Fatal(err)
		}
		for name, encoded := range map[string]string{"used": used.Encoded.Reveal(), "removed": removed.Encoded.Reveal(), "invented": "e30="} {
			if _, err := w.StartRunner(encoded); !errors.Is(err, simulator.ErrNoSuchRunner) {
				t.Errorf("%s: %v; want it to start nothing", name, err)
			}
		}
	})
}

// The program of a runner that is stopped says nothing to GitHub. With no job
// its runner stays registered, and with one the job fails later, also when its
// steps would have ended before.
func TestARunnerThatIsStoppedSaysNothing(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		run := w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}, Lasts: 5 * time.Minute})
		l.poll(1)
		r := l.runner("busy")
		w.pass(time.Minute)
		r.Stop()
		<-r.Done()
		idle := l.runner("idle")
		idle.Stop()
		<-idle.Done()
		w.pass(simulator.Measured().Lost - next)
		if got := w.Job(run); got.Result != "" {
			t.Errorf("job = %+v; want it shown as running still", got)
		}
		w.pass(2 * next)
		if got := w.Job(run); got.Result != simulator.Failed || got.Returns != 0 {
			t.Errorf("job = %+v; want it failed, and given to nobody else", got)
		}
		if err := l.client.RemoveRunner(w.Context(), 2); err != nil {
			t.Errorf("the idle one: %v; want it still there to remove", err)
		}
	})
}

// A set is told how many runners it has, and how many of them have a job or
// wait for one. One that has not come, or that went, is a runner all the same.
func TestASetIsToldOfItsRunners(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(1)
		l.runner("busy")
		w.pass(time.Minute)
		l.runner("idle")
		l.runner("silent").Stop()
		w.pass(time.Minute)
		if _, err := l.client.GenerateJITConfig(w.Context(), l.set, "registered", "_work"); err != nil {
			t.Fatal(err)
		}
		l.runner("connecting")
		l.close()
		_, session := w.service(repository).ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
		got, _ := session["statistics"].(map[string]any)
		want := map[string]any{"totalAvailableJobs": 0.0, "totalAcquiredJobs": 0.0, "totalAssignedJobs": 1.0,
			"totalRunningJobs": 1.0, "totalRegisteredRunners": 5.0, "totalBusyRunners": 1.0, "totalIdleRunners": 1.0}
		if !maps.Equal(got, want) {
			t.Errorf("statistics = %v; want %v", got, want)
		}
	})
}
