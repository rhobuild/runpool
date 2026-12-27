// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// exchanged is how many calls GitHub had that turn a credential into a token.
func (w *world) exchanged() (n int) {
	for _, call := range w.github.Calls() {
		if call.Route == simulator.Exchange {
			n++
		}
	}
	return n
}

// TestTheSameSecretKeepsItsClient, and the tokens that it has while they are new, however often
// it is refused. The file is not read at each time.
func TestTheSameSecretKeepsItsClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token)
		client := w.client("token", app)
		w.serves(client, "the first question")
		exchanged := w.exchanged()
		for range 1000 {
			w.refused("token", client)
			pass(50 * time.Millisecond)
			if again := w.client("token", app); again != client {
				t.Fatal("a refusal ended a client whose secret is the same")
			}
		}
		w.serves(client, "the last question")
		if n := w.exchanged() - exchanged; n != 0 {
			t.Errorf("GitHub was asked for %d tokens more", n)
		}
		if n := w.reads.Load(); n < 5 || n > 11 {
			t.Errorf("the file was read %d times in 50 seconds of refusals; want once in five", n)
		}
	})
}

// TestTheFileIsReadForARefusal, once for each, and for nothing else. What is not there counts as
// one, since GitHub says so of what a credential may not see, and ends no client.
func TestTheFileIsReadForARefusal(t *testing.T) {
	for name, test := range map[string]struct {
		err  error
		each int64 // how often the file is read for it
	}{
		"nothing went wrong":     {nil, 0},
		"a server that fails":    {fmt.Errorf("a question: %w", githubactions.ErrFailed), 0},
		"GitHub asks to wait":    {fmt.Errorf("a question: %w", githubactions.ErrLimited), 0},
		"something is not there": {fmt.Errorf("a set: %w", githubactions.ErrNotFound), 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.write("token", simulator.Token)
				client := w.client("token", app)
				for range 100 {
					pass(time.Minute)
					reads := w.reads.Load()
					if told := w.Heard("token", client, test.err); !errors.Is(told, test.err) {
						t.Errorf("it is told as %v", told)
					}
					for range 3 {
						if w.client("token", app) != client {
							t.Fatal("the client ended")
						}
						pass(6 * time.Second)
					}
					if n := w.reads.Load() - reads; n != test.each {
						t.Fatalf("the file was read %d times; want %d", n, test.each)
					}
				}
			})
		})
	}
}

// TestATokenThatEndsBeforeItsHourIsReplaced: the client would show it until the hour is over.
// The client of another address goes on, and so does the next one, though the refusals go on.
func TestATokenThatEndsBeforeItsHourIsReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token)
		client, other := w.client("token", app), w.client("token", web)
		w.serves(client, "the first question")
		pass(10 * time.Minute)
		w.github.ExpireTenant()
		err := w.asks(client)
		if !errors.Is(err, githubactions.ErrRefused) {
			t.Fatalf("a token that GitHub ended: %v", err)
		}
		if told := w.Heard("token", client, err); told.Error() != err.Error() {
			t.Errorf("a refusal while nothing is wrong with the file is told as %v", told)
		}
		next := w.client("token", app)
		if synctest.Wait(); w.github.Connections() != 0 {
			t.Error("the client that left has a connection still")
		}
		w.serves(next, "after the refusal")
		if w.client("token", web) != other {
			t.Error("the client of another address ended with it")
		}
		w.refused("token", next)
		pass(10*time.Minute - time.Second)
		w.refused("token", next)
		if w.client("token", app) != next {
			t.Error("a client whose token is new ended for a refusal")
		}
	})
}

// TestARefusalEndsTheOneThatWasRefused, and not the client that took its place, whose secret
// serves. Whoever listens goes on for long with the one that he began with.
func TestARefusalEndsTheOneThatWasRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "a-revoked-token")
		revoked := w.client("token", app)
		pass(time.Minute)
		w.write("token", simulator.Token)
		w.refused("token", revoked)
		client := w.client("token", app)
		pass(time.Hour)
		w.refused("token", revoked)
		if w.client("token", app) != client {
			t.Error("a client ended for the refusal of another one")
		}
	})
}

// way is a way to GitHub on which a test sees each request, and holds its answer until it is open.
type way struct {
	http.RoundTripper
	sees func(*http.Request)
	open chan struct{}
}

func (w way) RoundTrip(r *http.Request) (*http.Response, error) {
	w.sees(r)
	got, err := w.RoundTripper.RoundTrip(r)
	<-w.open
	return got, err
}

// CloseIdleConnections is what a client calls that ends.
func (w way) CloseIdleConnections() {
	if to, is := w.RoundTripper.(interface{ CloseIdleConnections() }); is {
		to.CloseIdleConnections()
	}
}

// TestACallOutlastsItsSecret: another secret comes while a call goes on, and then the end. The
// call has its answer all the same, and GitHub is told which part of Runpool asks.
func TestACallOutlastsItsSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		slow := way{w.via, func(r *http.Request) {
			if said := r.Header.Get("User-Agent"); !strings.Contains(said, subsystem) {
				t.Errorf("GitHub is told that %q asks; want %s in it", said, subsystem)
			}
		}, make(chan struct{})}
		w.Accounts.via = slow
		w.write("token", simulator.Token)
		client, answered := w.client("token", app), make(chan error)
		go func() { answered <- w.asks(client) }()
		synctest.Wait()
		w.write("token", "another-token")
		pass(5 * time.Second)
		w.refused("token", client)
		if w.client("token", app) == client {
			t.Error("the client has the secret of before")
		}
		w.Close()
		close(slow.open)
		if err := <-answered; err != nil {
			t.Errorf("the call that went on: %v", err)
		}
	})
}
