// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestASessionIsOfItsInstance, so whoever is refused another one for the same set reads whose it is.
func TestASessionIsOfItsInstance(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		b.Serve(r)
		s.pass(time.Second)
		client, err := b.Accounts.Client(s.Context(), "token", r.Target.URL)
		s.must(err)
		if _, err := client.OpenSession(s.Context(), r.GitHubID, "another"); err == nil || !strings.Contains(err.Error(), "for owner one") {
			s.Errorf("another session is refused with %v", err)
		}
		b.leave()
		s.quiet()
	})
}

// TestAStoreThatRefusesTheSignOfLifeIsSaidOnce, though between two answers of GitHub there are passes
// that have nothing to write.
func TestAStoreThatRefusesTheSignOfLifeIsSaidOnce(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("linux", 1))
		b.Serve(s.serving("linux"))
		s.pass(time.Second)
		mend := s.store.Break(statetest.Writes, statetest.Always(errors.New("the disk is full")))
		for range 5 {
			s.github.Break(simulator.Poll, simulator.Times(1, http.StatusNotImplemented))
			s.pass(3 * time.Minute)
		}
		if n := strings.Count(s.logged(), "the state does not take how the sessions go"); n != 1 {
			s.Errorf("the log says it %d times: %s", n, s.logged())
		}
		mend()
		b.leave()
		s.quiet()
	})
}

// TestASetWithNoSessionLeavesItsPlace: GitHub has the set no more, and the place is not kept for the
// job that it had.
func TestASetWithNoSessionLeavesItsPlace(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b := s.begin(sized("linux", 1), sized("java", 1))
		b.Serve(s.serving("linux"))
		s.pass(time.Second)
		first := s.runs(3*time.Minute, "linux")
		// GitHub may hear a poll that was ended after the one that follows it. Then the job comes with the next.
		s.until("the other set has the only place", func() bool { return !s.github.Job(first).Started.IsZero() })
		java := s.set("java")
		s.queue(java, time.Minute)
		gone := s.served(java)
		b.Serve(gone)
		s.pass(time.Second)
		s.deletes(b, gone)
		s.github.ExpireQueueToken("java")
		next := s.runs(time.Minute, "linux")
		s.pass(6 * time.Minute)
		if n := s.calls(simulator.JIT); !s.succeeded(next) || n != 2 {
			s.Errorf("the next job of the other set is %+v, and GitHub was asked for %d runners", s.github.Job(next), n)
		}
		b.leave()
		s.quiet(simulator.JobWaits)
	})
}

// stuck gives no answer to the openings of one set.
type stuck struct {
	http.RoundTripper
	githubID int
}

func (w stuck) RoundTrip(q *http.Request) (*http.Response, error) {
	if q.Method == http.MethodPost && strings.HasSuffix(q.URL.Path, fmt.Sprintf("/%d/sessions", w.githubID)) {
		<-q.Context().Done()
		return nil, q.Context().Err()
	}
	return w.RoundTripper.RoundTrip(q)
}

// TestOneSetThatHangsHoldsNoOther, nor who serves and closes them, nor the stop.
func TestOneSetThatHangsHoldsNoOther(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		hangs, serves := s.serving("java"), s.serving("linux")
		s.via = stuck{s.via, hangs.GitHubID}
		b := s.begin(sized("java", 1), sized("linux", 1))
		run := s.runs(time.Minute, "linux")
		b.Serve(hangs)
		s.pass(time.Second)
		began := time.Now()
		for range 3 {
			b.Serve(hangs)
			b.Serve(serves)
			b.Close(hangs)
			b.Serve(hangs)
		}
		if took := time.Since(began); took != 0 {
			s.Errorf("they were served in %s", took)
		}
		s.pass(5 * time.Minute)
		if !b.Serve(serves) || b.Serve(hangs) || !s.succeeded(run) {
			s.Errorf("beside it the sessions are %v, and the job is %+v", s.sessions(), s.github.Job(run))
		}
		if took := b.leave(); took > 6*time.Second || len(s.sessions()) != 0 {
			s.Errorf("the stop took %s, and left the sessions %v", took, s.sessions())
		}
		if !strings.Contains(s.logged(), "a scale set was not left in order") {
			s.Errorf("the log does not say which set was not left: %s", s.logged())
		}
	})
}

// TestAStoreThatHangsHoldsNoCall: who keeps the sets is told at once what is open.
func TestAStoreThatHangsHoldsNoCall(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 2)), s.serving("linux")
		mend := s.store.Break(statetest.Writes, statetest.Never())
		began := time.Now()
		b.Serve(r)
		s.pass(time.Second)
		b.Serve(r)
		b.Close(r)
		if took := time.Since(began); took != time.Second {
			s.Errorf("it was served and closed in %s", took-time.Second)
		}
		b.Serve(r)
		s.pass(time.Minute)
		mend()
		b.Serve(r)
		s.pass(0)
		if now := s.errorOf(r); now.Code != configInvalid {
			s.Errorf("once the store takes it the row has %+v", now)
		}
		b.leave()
	})
}

// TestASessionThatIsNotClosedIsSaid once, whether its set is over or the controller stops. The next
// session of the set is refused until GitHub lets that one go. A controller that is cut closes none.
func TestASessionThatIsNotClosedIsSaid(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		ends func(s *stand, b *begun, r scalesets.Row)
		want int
	}{
		"its set is over":      {func(s *stand, b *begun, r scalesets.Row) { s.retires(b, r) }, 1},
		"the controller stops": {func(_ *stand, b *begun, _ scalesets.Row) { b.Leave(b.inside) }, 1},
		"the controller is cut": {func(_ *stand, b *begun, _ scalesets.Row) {
			b.stop()
			b.many.Wait()
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				b, r := s.begin(sized("linux", 1)), s.serving("linux")
				for !b.Serve(r) {
					s.pass(time.Second)
				}
				mend := s.github.Break(simulator.Close, simulator.Always(http.StatusNotImplemented))
				tc.ends(s, b, r)
				if n := strings.Count(s.logged(), "a scale set was not left in order"); n != tc.want || strings.Count(s.logged(), "501") != n {
					s.Errorf("the log says it %d times and not %d: %s", n, tc.want, s.logged())
				}
				mend()
				b.leave()
			})
		})
	}
}

// TestASetThatNeverHadASessionIsLeftInSilence: whoever listens has said already why there is none.
func TestASetThatNeverHadASessionIsLeftInSilence(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		s.github.Break(simulator.Open, simulator.Always(http.StatusNotImplemented))
		b.Serve(r)
		s.pass(time.Minute)
		told := s.logged()
		if s.retires(b, r); !strings.Contains(told, "a scale set is not heard as it should be") || s.logged() != told {
			s.Errorf("the log had %q, and has %q", told, s.logged())
		}
		b.leave()
	})
}

// retires closes a set until nothing of it is left.
func (s *stand) retires(b *begun, r scalesets.Row) {
	r.State = scalesets.Retiring
	for !b.Close(r) {
		s.pass(time.Second)
	}
}

// TestAHundredSets each have their session, and a stop closes them in the time of one.
func TestAHundredSets(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 20
		var rows []scalesets.Row
		var profiles []config.Profile
		var jobs []simulator.Run
		for i := range 100 {
			name := fmt.Sprintf("linux-%d", i)
			rows, profiles = append(rows, s.serving(name)), append(profiles, sized(name, 1))
			if i%10 == 0 {
				jobs = append(jobs, s.runs(time.Minute, name))
			}
		}
		b := s.begin(profiles...)
		for _, r := range rows {
			b.Serve(r)
		}
		s.pass(5 * time.Minute)
		for _, run := range jobs {
			if !s.succeeded(run) {
				s.Errorf("a job is %+v", s.github.Job(run))
			}
		}
		if n := len(s.sessions()); n != 100 || s.calls(simulator.Open) != 100 {
			s.Errorf("there are %d sessions, after %d openings", n, s.calls(simulator.Open))
		}
		if took := b.leave(); took > leaves {
			s.Errorf("the stop took %s", took)
		}
		s.quiet()
	})
}
