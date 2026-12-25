// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// broken are the rules that did not hold, each once, in the order in which
// they broke.
func (w *world) broken() []simulator.Rule {
	var rules []simulator.Rule
	for _, b := range w.Quiet() {
		if !slices.Contains(rules, b.Rule) {
			rules = append(rules, b.Rule)
		}
	}
	return rules
}

func (w *world) wantBroken(want ...simulator.Rule) {
	w.Helper()
	if got := w.broken(); !slices.Equal(got, want) {
		w.Errorf("broken rules = %v; want %v", w.Quiet(), want)
	}
}

// close ends the session, as a product that stops does.
func (l *listener) close() {
	l.w.Helper()
	if err := l.Close(l.w.Context()); err != nil {
		l.w.Fatal(err)
	}
}

func TestAWholeJobBreaksNoRule(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		for range 3 {
			w.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}, Lasts: time.Hour})
			l.poll(1)
			<-l.runner("runner-1").Done()
		}
		l.close()
		w.wantBroken()
	})
}

// A job waits while its owner has room in another set. The rule names it after
// a time that is enough to offer the room to every set, and goes on naming it
// once it was served. The room of another owner is no room for it.
func TestAJobThatWaitsWithRoomIsNamed(t *testing.T) {
	for name, c := range map[string]struct {
		owner  string
		rounds int
		broken bool
	}{
		"for a short time":           {"test", 1, false},
		"for a long time":            {"test", 3, true},
		"with the room of another's": {"another", 3, false},
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			one := w.listen(repository, "one")
			s := w.service(repository)
			s.make(1, "other")
			session, err := one.client.OpenSession(w.Context(), 2, c.owner)
			if err != nil {
				t.Fatal(err)
			}
			other := &listener{Session: session, w: w, client: one.client, set: 2}
			run := w.Queue(job("one"))
			for range c.rounds {
				done := make(chan struct{})
				go func() { defer close(done); other.poll(1) }()
				one.poll(0)
				<-done
			}
			named := func() bool { return slices.Contains(w.broken(), simulator.JobWaits) }
			if named() != c.broken {
				t.Errorf("%s: %v; want the job named = %t", name, w.Quiet(), c.broken)
			}
			if one.poll(1); w.Job(run).Set != "one" || named() != c.broken {
				t.Errorf("%s, once it was served: %v; want the job named = %t", name, w.Quiet(), c.broken)
			}
		})
	}
}

// The owner of two sets dies while a job waits for its turn. Nobody has room
// for it until he comes back, however late, and the time begins again then.
func TestTheRoomOfADeadOwnerIsNone(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		one, other := w.listen(repository, "one"), w.listen(repository, "other")
		ctx, kill := context.WithCancel(w.Context())
		one.SetCapacity(0)
		other.SetCapacity(1)
		ended := make(chan struct{}, 2)
		for _, l := range []*listener{one, other} {
			go func() {
				var err error
				for err == nil {
					_, err = l.Receive(ctx)
				}
				// A set that went on after a refusal would ask again at
				// once, and the simulated clock would never move.
				if ctx.Err() == nil {
					t.Errorf("a set whose owner lives is refused: %v", err)
				}
				ended <- struct{}{}
			}()
		}
		w.pass(35 * time.Second)
		run := w.Queue(job("one"))
		w.pass(25 * time.Second)
		kill()
		<-ended
		<-ended
		named := func() bool { return slices.Contains(w.broken(), simulator.JobWaits) }
		w.pass(40 * time.Second)
		if named() {
			t.Errorf("before the session is freed: %v; want no job named", w.Quiet())
		}
		w.pass(10 * time.Minute)
		one = w.open(one.client, one.set)
		w.open(other.client, other.set)
		if one.poll(1) == nil || w.Job(run).Set != "one" || named() {
			t.Errorf("once he is back: %v; want the job served and not named", w.Quiet())
		}
	})
	// A job that is lost waits with room at its own set.
	bubble(t, func(b *simulator.Behavior) { b.RaiseDelivers = false }, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.poll(0)
		w.Queue(job("linux"))
		l.poll(1)
		w.pass(10 * time.Minute)
		l = w.open(l.client, l.set)
		l.poll(1)
		if got := w.broken(); slices.Contains(got, simulator.JobWaits) {
			t.Errorf("after two short times: %v; want no job named", w.Quiet())
		}
		l.poll(1)
		if got := w.broken(); !slices.Contains(got, simulator.JobWaits) {
			t.Errorf("after a long time: %v; want the job named", w.Quiet())
		}
	})
}

// A set whose session has died has no room to give, whatever it announced and
// though its owner lives by another set.
func TestTheRoomOfADeadSessionIsNone(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		one, other := w.listen(repository, "one"), w.listen(repository, "other")
		other.poll(1)
		one.poll(0)
		w.Queue(job("one"))
		for range 3 {
			one.poll(0)
		}
		if got := w.broken(); slices.Contains(got, simulator.JobWaits) {
			t.Errorf("%v; want no job named", w.Quiet())
		}
	})
}

// A runner may have no job for two minutes, whatever becomes of it then.
func TestARunnerWithNoJobIsNamed(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		r := l.runner("short")
		w.pass(2 * time.Minute)
		if err := l.client.RemoveRunner(w.Context(), 1); err != nil {
			t.Fatal(err)
		}
		<-r.Done()
		l.close()
		w.wantBroken()

		l = w.open(l.client, l.set)
		l.runner("long")
		w.pass(3 * time.Minute)
		l.close()
		w.wantBroken(simulator.RunnerIdle, simulator.RunnerLeft)
		if err := l.client.RemoveRunner(w.Context(), 2); err != nil {
			t.Fatal(err)
		}
		w.wantBroken(simulator.RunnerIdle)
	})
}

func TestAJobWithNoRunnerIsNamed(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(1)
		l.close()
		w.wantBroken()
		w.pass(simulator.Measured().Lapse + next)
		w.wantBroken(simulator.JobUnserved)
	})
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Queue(job("nobody"))
		w.pass(simulator.Measured().QueueLimit - next)
		w.wantBroken()
		w.pass(2 * next)
		w.wantBroken(simulator.JobUnserved)
	})
}

// A set is served twice while one that has a job waits.
func TestASetThatIsOvertakenIsNamed(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		busy, waits := w.listen(repository, "busy"), w.listen(repository, "waits")
		done := make(chan struct{})
		go func() { defer close(done); waits.poll(0) }()
		busy.poll(2)
		// A poll that is still held when its test ends would fail it.
		<-done
		w.Queue(job("waits"))
		w.Queue(job("busy"))
		if got := w.broken(); slices.Contains(got, simulator.SetOvertaken) {
			t.Errorf("one job of another set: %v; want no such rule broken", w.Quiet())
		}
		w.Queue(job("busy"))
		if got := w.broken(); !slices.Contains(got, simulator.SetOvertaken) {
			t.Errorf("two jobs of another set: %v; want the rule broken", w.Quiet())
		}
		busy.close()
		waits.close()
	})
}

// A call that failed may come again after a pause. With none it may come once
// for a token that ended or a connection that was cut.
func TestACallThatIsRepeatedWithNoPauseIsNamed(t *testing.T) {
	for name, c := range map[string]struct {
		fault  simulator.Fault
		calls  int
		pause  time.Duration
		broken bool
	}{
		"a refusal":                {simulator.Always(http.StatusForbidden), 2, 0, true},
		"a refusal, with a pause":  {simulator.Always(http.StatusForbidden), 3, time.Second, false},
		"a token that ended":       {simulator.Always(http.StatusUnauthorized), 2, 0, false},
		"a token that ended twice": {simulator.Always(http.StatusUnauthorized), 3, 0, true},
		"an answer":                {simulator.Times(1, http.StatusForbidden), 1, 0, false},
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			s := w.service(repository)
			w.Break(simulator.Find, c.fault)
			for range c.calls {
				s.ask(http.MethodGet, sets+"?runnerGroupId=1", nil)
				w.pass(c.pause)
			}
			var want []simulator.Rule
			if c.broken {
				want = append(want, simulator.CallRepeated)
			}
			if got := w.broken(); !slices.Equal(got, want) {
				t.Errorf("%s: %v; want %v", name, w.Quiet(), want)
			}
		})
	}
}

// Two questions are two calls, though one path takes both. A poll that failed
// is the same call from a new session.
func TestWhatMakesTwoCallsOne(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		w.Break(simulator.Find, simulator.Always(http.StatusForbidden))
		s.ask(http.MethodGet, sets+"?runnerGroupId=1&name=one", nil)
		s.ask(http.MethodGet, sets+"?runnerGroupId=1&name=other", nil)
		w.wantBroken()
	})
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
		for range 2 {
			if _, err := l.Receive(w.Context()); err == nil {
				t.Fatal("the poll was answered")
			}
			l.close()
			l = w.open(l.client, l.set)
		}
		l.close()
		w.wantBroken(simulator.CallRepeated)
	})
}

// The client of the product repeats and renews by itself, and breaks nothing.
// The polls of two sets are two calls, though their path is one.
func TestTheClientOfTheProductPauses(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		one, other := w.listen(repository, "one"), w.listen(repository, "other")
		mend := w.Break(simulator.Poll, simulator.Always(http.StatusBadGateway))
		ended := make(chan error)
		go func() { _, err := one.Receive(w.Context()); ended <- err }()
		_, second := other.Receive(w.Context())
		if first := <-ended; first == nil || second == nil {
			t.Errorf("the polls ended with %v and %v; want each refused", first, second)
		}
		mend()
		w.pass(time.Second)
		w.ExpireQueueToken("one")
		one.poll(1)
		w.Break(simulator.Poll, simulator.Cut(1))
		one.poll(1)
		one.close()
		other.close()
		w.wantBroken()
	})
}

func TestWhatIsLeftIsNamed(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.runner("runner-1")
		w.wantBroken(simulator.RunnerLeft, simulator.SessionLeft)
		if all := w.Quiet(); len(all) != 2 || all[1].Of != "acme/app/linux" {
			t.Errorf("what is left = %v; want the session named by its address and its set", all)
		}
		if err := l.client.RemoveRunner(w.Context(), 1); err != nil {
			t.Fatal(err)
		}
		l.close()
		w.wantBroken()
	})
}
