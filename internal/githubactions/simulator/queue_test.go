// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// job is one for the set of a test, by its name.
func job(name string) simulator.Job {
	return simulator.Job{Repository: repository, Labels: []string{name}}
}

func TestAPollWithNothingToTellIsHeld(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		if took := since(func() {
			if m := l.poll(1); m != nil {
				t.Errorf("message = %+v; want none", m)
			}
		}); took != simulator.Measured().Hold {
			t.Errorf("the poll took %s; want %s", took, simulator.Measured().Hold)
		}
	})
}

// A poll announces a number, and names by another the last message that it had,
// when it had one, which does not come again.
func TestAPollGivesItsNumbers(t *testing.T) {
	for name, c := range map[string]struct {
		announced, query string
		want             int
	}{
		"with no message before":      {"1", "", http.StatusOK},
		"with the last message":       {"1", "?lastMessageId=100000001", http.StatusAccepted},
		"with nothing announced":      {"", "", http.StatusBadRequest},
		"with a word announced":       {"many", "", http.StatusBadRequest},
		"with a word for the message": {"1", "?lastMessageId=first", http.StatusBadRequest},
		"with no message named":       {"1", "?lastMessageId=", http.StatusBadRequest},
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			s := w.service(repository)
			s.make(1, "linux")
			w.Queue(job("linux"))
			_, session := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
			r, err := http.NewRequestWithContext(w.Context(), http.MethodGet, text(session["messageQueueUrl"])+c.query, nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Authorization", "Bearer "+text(session["messageQueueAccessToken"]))
			r.Header.Set("X-ScaleSetMaxCapacity", c.announced)
			resp, err := w.via.RoundTrip(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != c.want {
				t.Errorf("%s: status = %d; want %d", name, resp.StatusCode, c.want)
			}
		})
	}
}

func TestZeroHearsNothing(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.poll(0)
		w.Queue(job("linux"))
		for range 3 {
			if m := l.poll(0); m != nil {
				t.Fatalf("a set that announces zero heard %+v", m)
			}
		}
		if l.peek(1) == nil {
			t.Fatal("the job did not come")
		}
		if m := l.peek(0); m != nil {
			t.Errorf("a set that announces zero again heard %+v", m)
		}
		if l.peek(1) == nil {
			t.Error("the message was lost while the set announced zero")
		}
	})
}

// A raise brings the job that waited. GitHub lost it before, and a test may
// ask for that again.
func TestARaiseDeliversWhatWaited(t *testing.T) {
	for _, delivers := range []bool{true, false} {
		bubble(t, func(b *simulator.Behavior) { b.RaiseDelivers = delivers }, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			l.poll(0)
			run := w.Queue(job("linux"))
			l.poll(0)
			m := l.poll(1)
			if !delivers {
				if m != nil {
					t.Errorf("a job that was lost came: %+v", m)
				}
				return
			}
			if m == nil || len(m.Assigned) != 1 {
				t.Fatalf("message = %+v; want the job", m)
			}
			if got, want := string(m.Assigned[0].SourceWorkloadKey), w.Job(run).ID; got != want {
				t.Errorf("job = %s; want %s", got, want)
			}
			if m.Statistics.Assigned != 1 || m.Statistics.Available != 0 {
				t.Errorf("statistics = %+v; want one job assigned and none on offer", *m.Statistics)
			}
		})
	}
}

func TestAMessageComesUntilItIsAcknowledged(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		first, again := l.peek(1), l.poll(1)
		if first == nil || again == nil || first.ID != again.ID ||
			first.Assigned[0].SourceWorkloadKey != again.Assigned[0].SourceWorkloadKey {
			t.Fatalf("messages = %+v and %+v; want the same twice", first, again)
		}
		l.close()
		if m := w.open(l.client, l.set).poll(1); m != nil {
			t.Errorf("after the acknowledgement, a new session heard %+v", m)
		}
	})
}

// The numbers of the messages belong to the set, and a new session goes on
// from them.
func TestMessagesAreNumberedInEachSet(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		one, other := w.listen(repository, "one"), w.listen(repository, "other")
		w.Queue(job("one"))
		w.Queue(job("other"))
		if a, b := one.poll(2).ID, other.poll(1).ID; a != 100000001 || b != 100000001 {
			t.Errorf("the first messages are %d and %d; want 100000001 in each set", a, b)
		}
		if err := one.Close(w.Context()); err != nil {
			t.Fatal(err)
		}
		later := w.open(one.client, one.set)
		w.Queue(job("one"))
		if id := later.poll(2).ID; id != 100000002 {
			t.Errorf("the message after a new session is %d; want 100000002", id)
		}
	})
}

// A job that starts tells its set, by the poll in progress, by the next one or
// not at all.
func TestAStartIsTold(t *testing.T) {
	hold, connect := simulator.Measured().Hold, simulator.Measured().Connect
	for how, want := range map[simulator.Notice]time.Duration{
		simulator.AtOnce: connect, simulator.NextPoll: hold, simulator.Untold: -1,
	} {
		bubble(t, func(b *simulator.Behavior) { b.Started = how }, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			w.Queue(job("linux"))
			l.poll(1)
			l.runner("runner-1")
			begin := time.Now()
			m := l.poll(1)
			if m == nil {
				m = l.poll(1)
			}
			took := time.Since(begin)
			if want < 0 {
				if m != nil {
					t.Errorf("a start that is not told came: %+v", m)
				}
				return
			}
			if m == nil || len(m.Started) != 1 || string(m.Started[0].RuntimeName) != "runner-1" {
				t.Fatalf("%v: message = %+v; want the start on runner-1", how, m)
			}
			if took != want {
				t.Errorf("%v: the start came after %s; want %s", how, took, want)
			}
		})
	}
}

// A message that waits for the next poll comes with any other that ends this
// one, and before it.
func TestAMessageThatWaitsKeepsItsPlace(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(2)
		l.runner("runner-1")
		time.AfterFunc(20*time.Second, func() { w.Queue(job("linux")) })
		var m *githubactions.Message
		took := since(func() { m = l.poll(2) })
		if m == nil || len(m.Started) != 1 || len(m.Assigned) != 0 || took != 20*time.Second {
			t.Errorf("after %s came %+v; want the start, when the second job ended the poll", took, m)
		}
		if m := l.poll(2); m == nil || len(m.Assigned) != 1 {
			t.Errorf("then came %+v; want the second job", m)
		}
	})
}
