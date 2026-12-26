// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

func TestASecondSessionIsRefused(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		if _, err := l.client.OpenSession(w.Context(), l.set, "another"); !errors.Is(err, githubactions.ErrSessionConflict) {
			t.Errorf("a second session: %v; want the conflict", err)
		}
		if err := l.Close(w.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := l.client.OpenSession(w.Context(), l.set, "another"); err != nil {
			t.Errorf("after the first was closed: %v", err)
		}
	})
}

// A session whose owner died keeps its set for a time. One whose poll is held
// lives for as long as the poll, however short that time is.
func TestADeadSessionIsFreed(t *testing.T) {
	const life = 20 * time.Second
	bubble(t, func(b *simulator.Behavior) { b.SessionLife = life }, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		opens := func() bool {
			_, err := l.client.OpenSession(w.Context(), l.set, "successor")
			return err == nil
		}
		held := time.AfterFunc(2*life, func() {
			if opens() {
				t.Error("the set was freed while its poll was held")
			}
		})
		defer held.Stop()
		l.poll(1)
		w.pass(life - next)
		if opens() {
			t.Error("the set was freed too early")
		}
		w.pass(next)
		if !opens() {
			t.Error("the set was not freed")
		}
	})
	// To renew a session says that its owner lives, as a poll does.
	bubble(t, func(b *simulator.Behavior) { b.SessionLife = life }, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "linux")
		_, session := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
		w.pass(life - next)
		s.ask(http.MethodPatch, sets+"/1/sessions/"+text(session["sessionId"]), nil)
		w.pass(life - next)
		if status, _ := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "successor"}); status != http.StatusConflict {
			t.Errorf("a second session after a renewal: %d; want 409", status)
		}
	})
}

// An opening tells how many jobs the set has, and may say none while it has.
func TestAnOpeningTellsTheNumber(t *testing.T) {
	for _, atZero := range []bool{false, true} {
		bubble(t, func(b *simulator.Behavior) { b.OpensAtZero = atZero }, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			if n := l.Initial().Assigned; n != 0 {
				t.Errorf("a new set has %d jobs; want none", n)
			}
			w.Queue(job("linux"))
			l.poll(1)
			if err := l.Close(w.Context()); err != nil {
				t.Fatal(err)
			}
			want := 1
			if atZero {
				want = 0
			}
			if n := w.open(l.client, l.set).Initial().Assigned; n != want {
				t.Errorf("atZero = %t: the opening says %d; want %d", atZero, n, want)
			}
		})
	}
}

// The owner of a session that another one replaced is not told: its polls end
// empty, and only what it asks of the session is refused.
func TestAReplacedSessionHearsNothing(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		old := w.listen(repository, "linux")
		w.pass(simulator.Measured().SessionLife)
		young := w.open(old.client, old.set)
		run := w.Queue(job("linux"))
		if m := old.poll(1); m != nil || !w.Job(run).Assigned.IsZero() {
			t.Errorf("message = %+v, job = %+v; want nothing told and nothing assigned", m, w.Job(run))
		}
		if young.peek(1) == nil {
			t.Fatal("the job did not come to the new session")
		}
		if m := old.poll(1); m != nil {
			t.Errorf("message = %+v; want the one of the new session kept from the old", m)
		}
		if err := old.Close(w.Context()); err == nil {
			t.Error("the replaced session was closed")
		}
	})
}

func TestAClosedSessionIsNotValid(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "linux")
		_, session := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
		one := sets + "/1/sessions/" + text(session["sessionId"])
		if status, _ := s.ask(http.MethodDelete, one, nil); status != http.StatusNoContent {
			t.Fatalf("the first closing: %d; want 204", status)
		}
		for _, method := range []string{http.MethodDelete, http.MethodPatch} {
			if status, body := s.ask(method, one, nil); status != http.StatusBadRequest ||
				body["typeKey"] != "RunnerScaleSetSessionExpiredException" {
				t.Errorf("%s: %d %v; want the refusal of a session that is none", method, status, body)
			}
		}
	})
}

// The token of the queue ends by its time, or when the test says. The client
// renews the session by itself, and loses nothing.
func TestTheTokenOfTheQueueIsRenewed(t *testing.T) {
	for name, end := range map[string]func(*world){
		"by its time": func(w *world) { w.pass(simulator.Measured().QueueTokenLife) },
		"by the test": func(w *world) { w.ExpireQueueToken("linux") },
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			w.Queue(job("linux"))
			end(w)
			var refreshed bool
			mend := w.Break(simulator.Refresh, simulator.Always(http.StatusForbidden))
			l.SetCapacity(1)
			if _, err := l.Receive(w.Context()); err != nil {
				refreshed = true
			}
			mend()
			if m := l.poll(1); !refreshed || m == nil || len(m.Assigned) != 1 {
				t.Errorf("%s: renewed = %t, message = %+v; want the token refused, renewed, and the job", name, refreshed, m)
			}
		})
	}
	bubble(t, nil, func(t *testing.T, w *world) {
		w.listen(repository, "linux")
		other := w.listen(repository, "other")
		w.ExpireQueueToken("linux")
		w.Break(simulator.Refresh, simulator.Always(http.StatusForbidden))
		other.poll(1)
	})
}
