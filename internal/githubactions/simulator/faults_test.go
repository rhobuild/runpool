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
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// The client of the product repeats a 502 by itself, and gives a 501 to the
// product, each for as many calls as the test says.
func TestAFaultReachesAsManyCallsAsItSays(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		c := w.client(repository)
		ask := func() error { _, err := c.RunnerGroupID(w.Context(), ""); return err }
		if err := ask(); err != nil {
			t.Fatal(err)
		}
		w.Break(simulator.Group, simulator.Times(2, http.StatusBadGateway))
		if took := since(func() {
			if err := ask(); err != nil {
				t.Errorf("two answers of 502: %v; want them repeated by the client", err)
			}
		}); took < 3*time.Second {
			t.Errorf("the client took %s; want its two pauses", took)
		}
		w.Break(simulator.Group, simulator.Times(1, http.StatusNotImplemented))
		if err := ask(); err == nil {
			t.Error("a 501 did not reach the product")
		}
		if err := ask(); err != nil {
			t.Errorf("the call after it: %v", err)
		}
	})
}

// The product hears for how long GitHub asks to wait, or that it does not say it.
func TestALimitAsksToWait(t *testing.T) {
	for _, wait := range []time.Duration{0, 14 * time.Minute} {
		bubble(t, nil, func(t *testing.T, w *world) {
			c := w.client(repository)
			w.Break(simulator.JIT, simulator.Limited(1, wait))
			_, err := c.NewRunner(w.Context(), 1, "runner-1", "_work")
			if e, ok := errors.AsType[*githubactions.Error](err); !ok || !errors.Is(e, githubactions.ErrLimited) || e.RetryAfter != wait {
				t.Errorf("a limit of %s: %+v", wait, err)
			}
		})
	}
}

// An outage is every call refused, until it is mended.
func TestAnOutageLastsUntilItIsMended(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		mend := w.Break(simulator.Everything, simulator.Always(http.StatusServiceUnavailable))
		for range 2 {
			if _, err := l.Receive(w.Context()); err == nil {
				t.Error("a poll was answered in the outage")
			}
			if _, err := l.client.RunnerGroupID(w.Context(), ""); err == nil {
				t.Error("a group was found in the outage")
			}
		}
		mend()
		if m := l.poll(1); m != nil {
			t.Errorf("after the outage: %+v", m)
		}
		w.Break(simulator.Everything, simulator.Always(http.StatusNotImplemented))
		mend()
		if _, err := l.client.RunnerGroupID(w.Context(), ""); err == nil {
			t.Error("to mend the first outage again mended the second")
		}
	})
}

// A call may do its work and answer an error, which leaves a runner that the
// product never heard of.
func TestACallMayDoItsWorkAndAnswerAnError(t *testing.T) {
	for done, fault := range map[bool]simulator.Fault{
		true:  simulator.Done(1, http.StatusNotImplemented),
		false: simulator.Times(1, http.StatusNotImplemented),
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			w.Break(simulator.JIT, fault)
			if _, err := l.client.GenerateJITConfig(w.Context(), l.set, "runner-1", "_work"); err == nil {
				t.Fatal("the error did not reach the product")
			}
			if err := l.client.RemoveRunner(w.Context(), 1); (err == nil) != done {
				t.Errorf("done = %t: removal of the runner: %v", done, err)
			}
		})
	}
}

// An acknowledgement that is refused brings the message again.
func TestAMessageComesAgainWhenItsAcknowledgementFails(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		w.Break(simulator.Acknowledge, simulator.Times(1, http.StatusNotImplemented))
		first := l.peek(1)
		if err := l.Acknowledge(w.Context(), first.ID); err == nil {
			t.Fatal("the refusal did not reach the product")
		}
		if again := l.poll(1); again == nil || again.ID != first.ID {
			t.Errorf("message = %+v; want %d again", again, first.ID)
		}
	})
}

// A call with no answer, and an answer with no end, last until the caller
// leaves by its own limit.
func TestACallThatDoesNotEnd(t *testing.T) {
	for name, fault := range map[string]simulator.Fault{"never": simulator.Never(), "endless": simulator.Endless()} {
		for route, ask := range map[simulator.Route]func(context.Context, *listener) error{
			simulator.JIT: func(ctx context.Context, l *listener) error {
				_, err := l.client.GenerateJITConfig(ctx, l.set, "runner-1", "_work")
				return err
			},
			simulator.Poll: func(ctx context.Context, l *listener) error { _, err := l.Receive(ctx); return err },
		} {
			bubble(t, nil, func(t *testing.T, w *world) {
				l := w.listen(repository, "linux")
				w.Break(route, fault)
				ctx, cancel := context.WithTimeout(w.Context(), 10*time.Second)
				defer cancel()
				var err error
				if took := since(func() { err = ask(ctx, l) }); took != 10*time.Second || !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("%s, %s: ended after %s with %v; want the limit of the caller", name, route, took, err)
				}
			})
		}
	}
}

// A connection that ends half way through an answer, asked with no client. The
// call did its work.
func TestAnAnswerIsCutHalfWay(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		w.Break(simulator.Create, simulator.Cut(1))
		r, err := http.NewRequestWithContext(w.Context(), http.MethodPost, sets, strings.NewReader(`{"name":"linux","runnerGroupId":1}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+s.token)
		resp, err := w.via.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		if !errors.Is(err, io.ErrUnexpectedEOF) || len(got) == 0 || int64(len(got)) >= resp.ContentLength {
			t.Errorf("read %d of %d bytes and %v; want a part, and the connection ended", len(got), resp.ContentLength, err)
		}
		if status, _ := s.ask(http.MethodGet, sets+"/1", nil); status != http.StatusOK {
			t.Errorf("the set: %d; want it made", status)
		}
	})
}

// An answer may lack some of what it has, asked with no client. The call did its
// work, and the next answer is whole.
func TestAnAnswerMayLackAField(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "linux")
		w.Break(simulator.Open, simulator.Without(1, "messageQueueUrl", "statistics"))
		status, opened := s.ask(http.MethodPost, sets+"/1/sessions", map[string]any{"ownerName": "test"})
		if status != http.StatusOK || opened["messageQueueUrl"] != nil || opened["statistics"] != nil || text(opened["messageQueueAccessToken"]) == "" {
			t.Errorf("%d, %v; want a session with no address and no statistics alone", status, opened)
		}
		status, renewed := s.ask(http.MethodPatch, sets+"/1/sessions/"+text(opened["sessionId"]), nil)
		if status != http.StatusOK || text(renewed["messageQueueUrl"]) == "" || renewed["statistics"] == nil {
			t.Errorf("%d, %v; want the same session whole", status, renewed)
		}
	})
}

// What an answer has not cannot be taken out of it. That is a mistake of the test, which
// ends there and does not go on as if GitHub had answered well.
func TestAFieldThatIsNotThereIsAMistake(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		s := w.service(repository)
		s.make(1, "linux")
		for method, route := range map[string]simulator.Route{http.MethodGet: simulator.Find, http.MethodDelete: simulator.Delete} {
			w.Break(route, simulator.Without(1, "another"))
			r := httptest.NewRequestWithContext(w.Context(), method, sets+"/1", nil)
			r.Header.Set("Authorization", "Bearer "+s.token)
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s: the answer went as if it had the field", route)
					}
				}()
				w.ServeHTTP(httptest.NewRecorder(), r)
			}()
		}
	})
}

// A session that lacks something does not open for the product, and the next one
// does: at once when the first had an id to be closed by, and otherwise when GitHub
// gives it up.
func TestTheProductOpensNoSessionThatLacksSomething(t *testing.T) {
	for field, held := range map[string]bool{
		"sessionId": true, "messageQueueUrl": false, "messageQueueAccessToken": false, "statistics": false,
	} {
		bubble(t, nil, func(t *testing.T, w *world) {
			l := w.listen(repository, "linux")
			if err := l.Close(w.Context()); err != nil {
				t.Fatal(err)
			}
			w.Break(simulator.Open, simulator.Without(1, field))
			if _, err := l.client.OpenSession(w.Context(), l.set, "test"); !errors.Is(err, githubactions.ErrMalformed) {
				t.Errorf("with no %s: %v; want “%v”", field, err, githubactions.ErrMalformed)
			}
			if held {
				if _, err := l.client.OpenSession(w.Context(), l.set, "test"); !errors.Is(err, githubactions.ErrSessionConflict) {
					t.Errorf("the next one, with no %s: %v; want “%v”", field, err, githubactions.ErrSessionConflict)
				}
				w.pass(simulator.Measured().SessionLife)
			}
			w.open(l.client, l.set)
		})
	}
}

// A session that is renewed with no address is lost, and another one hears what the
// first did not.
func TestTheProductLosesASessionThatIsRenewedWithNoAddress(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Break(simulator.Refresh, simulator.Without(1, "messageQueueUrl"))
		w.ExpireQueueToken("linux")
		if _, err := l.Receive(w.Context()); !errors.Is(err, githubactions.ErrSessionLost) {
			t.Fatalf("a poll after the renewal: %v; want “%v”", err, githubactions.ErrSessionLost)
		}
		if err := l.Close(w.Context()); err != nil {
			t.Fatal(err)
		}
		w.Queue(job("linux"))
		if m := w.open(l.client, l.set).poll(1); m == nil {
			t.Error("the job did not come to the next session")
		}
	})
}

// The client repeats a cut acknowledgement by itself, and the message that was
// forgotten the first time is forgotten.
func TestACutAcknowledgementIsRepeated(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		w.Break(simulator.Acknowledge, simulator.Cut(1))
		if m := l.poll(1); m == nil {
			t.Fatal("the job did not come")
		}
		l.close()
		if m := w.open(l.client, l.set).poll(1); m != nil {
			t.Errorf("message = %+v; want it forgotten", m)
		}
	})
}

// A fault of a route goes before the one of every call.
func TestAFaultOfItsOwnGoesFirst(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		c := w.client(repository)
		w.Break(simulator.Everything, simulator.Always(http.StatusNotImplemented))
		w.Break(simulator.Exchange, simulator.Always(http.StatusTeapot))
		var err error
		if _, err = c.RunnerGroupID(w.Context(), ""); err == nil || !strings.Contains(err.Error(), "418") {
			t.Errorf("error = %v; want the fault of the exchange", err)
		}
	})
}
