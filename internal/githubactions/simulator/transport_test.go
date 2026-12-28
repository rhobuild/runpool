// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// Each part of GitHub is at its own host, and a call to another finds nothing.
func TestACallToTheWrongHostFails(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		registration := "/orgs/acme/actions/runners/registration-token"
		for url, want := range map[string]int{
			"https://api.github.com" + registration:             http.StatusCreated,
			"https://github.acme.example/api/v3" + registration: http.StatusCreated,
			"https://github.com" + registration:                 http.StatusNotImplemented,
			strings.TrimSuffix(tenant, "/_apis") + registration: http.StatusNotImplemented,
		} {
			if status, _ := w.ask("Bearer "+simulator.Token, http.MethodPost, url, nil); status != want {
				t.Errorf("%s: %d; want %d", url, status, want)
			}
		}
		s := w.service(repository)
		for url, want := range map[string]int{
			sets: http.StatusOK,
			strings.Replace(sets, "broker.actions", "api", 1):    http.StatusNotImplemented,
			strings.Replace(sets, "broker.actions", "tenant", 1): http.StatusNotImplemented,
		} {
			if status, _ := s.ask(http.MethodGet, url+"?name=linux&runnerGroupId=1", nil); status != want {
				t.Errorf("%s: %d; want %d", url, status, want)
			}
		}
	})
}

// A poll that its caller ends has no answer, not even one that says nothing or that a fault
// puts in its place: whether it still arrives would be a matter of chance.
func TestAPollThatItsCallerEndsHasNoAnswer(t *testing.T) {
	for name, faults := range map[string][]simulator.Fault{
		"with no fault":              nil,
		"with an error in its place": {simulator.Done(1, http.StatusNotImplemented)},
		"with a field taken out":     {simulator.Without(1, "statistics")},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, nil, func(t *testing.T, w *world) {
				s := w.service(repository)
				s.make(1, "linux")
				_, session := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
				for _, f := range faults {
					w.Break(simulator.Poll, f)
				}
				ctx, leave := context.WithCancel(w.Context())
				r := httptest.NewRequestWithContext(ctx, http.MethodGet, text(session["messageQueueUrl"]), nil)
				r.Header.Set("Authorization", "Bearer "+text(session["messageQueueAccessToken"]))
				r.Header.Set("X-ScaleSetMaxCapacity", "1")
				has, how := httptest.NewRecorder(), make(chan any)
				go func() {
					defer func() { how <- recover() }()
					w.ServeHTTP(has, r)
				}()
				synctest.Wait()
				leave()
				// The server breaks the connection of a handler that ends so. A recorder has 200 until
				// something is written.
				ended := <-how
				if err, _ := ended.(error); !errors.Is(err, http.ErrAbortHandler) || has.Code != http.StatusOK {
					t.Errorf("it ended with %v and the answer %d; want no answer, and its connection broken", ended, has.Code)
				}
			})
		})
	}
}

// A client that has closed leaves no connection. One whose poll is held has it
// until the poll ends.
func TestAClosedClientLeavesNoConnection(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		go l.poll(1)
		synctest.Wait()
		l.client.Close()
		synctest.Wait()
		if n := w.Connections(); n != 1 {
			t.Errorf("%d connections while a poll is held; want 1", n)
		}
		w.pass(simulator.Measured().Hold + next)
		l.client.Close()
		synctest.Wait()
		if n := w.Connections(); n != 0 {
			t.Errorf("%d connections after the client closed; want 0", n)
		}
	})
}

// A client that closes before its session does leaves the connection by which
// the session was closed.
func TestAClientThatClosesTooEarlyLeavesAConnection(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		l.client.Close()
		l.close()
		synctest.Wait()
		if n := w.Connections(); n != 1 {
			t.Errorf("%d connections; want the one of the last call", n)
		}
	})
}

// Many sets poll at once, and each keeps its connection from one poll to the
// next.
func TestPollsKeepTheirConnections(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		const many = 12
		var all []*listener
		for i := range many {
			all = append(all, w.listen(repository, strings.Repeat("x", i+1)))
		}
		most := 0
		for range 3 {
			for _, l := range all {
				go l.poll(1)
			}
			synctest.Wait()
			most = max(most, w.Connections())
			w.pass(simulator.Measured().Hold + next)
			if n := w.Connections(); n < many {
				t.Errorf("%d connections between two polls; want one for each of %d sets", n, many)
			}
		}
		if most > many+1 {
			t.Errorf("%d connections at the most; want no more than one for each set", most)
		}
	})
}

// What is still held when a test ends, ends with it, though its caller set no
// limit. It ends as a connection that broke, and never as a whole answer.
func TestAHeldCallEndsWithItsTest(t *testing.T) {
	for _, fault := range []simulator.Fault{simulator.Never(), simulator.Endless()} {
		bubble(t, nil, func(t *testing.T, w *world) {
			w.Break(simulator.Exchange, fault)
			r, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
				api+"/orgs/acme/actions/runners/registration-token", nil)
			if err != nil {
				t.Fatal(err)
			}
			ended := make(chan error)
			go func() {
				resp, err := w.via.RoundTrip(r)
				if err == nil {
					_, err = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
				}
				ended <- err
			}()
			synctest.Wait()
			t.Cleanup(func() {
				if err := <-ended; err == nil {
					t.Error("an answer that has no end arrived whole")
				}
			})
		})
	}
}

// A day of polls takes the clock of the test and not the one of the machine.
func TestADayOfPolls(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		begin := time.Now()
		for time.Since(begin) < 24*time.Hour {
			if m := l.poll(1); m != nil {
				t.Fatalf("message = %+v; want none", m)
			}
		}
		l.close()
		w.wantBroken()
	})
}

// A Behavior that nobody filled would answer each poll at once, for ever.
func TestABehaviorBeginsAsMeasured(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a Behavior with nothing in it was accepted")
		}
	}()
	simulator.New(simulator.Behavior{})
}
