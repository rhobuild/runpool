// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// took fails the test unless who asks for a client of the token has it, or an error with some
// words, after just that time.
func (w *world) took(ctx context.Context, want time.Duration, says string) {
	w.t.Helper()
	began := time.Now()
	_, err := w.Client(ctx, "token", app)
	if lasted := time.Since(began); lasted != want {
		w.t.Errorf("whoever asked waited %s; want %s", lasted, want)
	}
	if (err == nil) != (says == "") || err != nil && !strings.Contains(err.Error(), says) {
		w.t.Errorf("whoever asked has the error %v; want one with %q", err, says)
	}
}

// TestAFileThatDoesNotAnswerHoldsNobody for longer than a few seconds, whether there is a secret
// to go on with or none, and one reading goes on at a time.
func TestAFileThatDoesNotAnswerHoldsNobody(t *testing.T) {
	const silent = "was not read in 5s"
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.took(t.Context(), 0, w.file("token"))
		pass(5 * time.Second)

		w.write("token", simulator.Token)
		w.write("password", "a password")
		reads, answers := w.reads.Load(), make(chan struct{})
		w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
			<-answers
			return read()
		})
		stopped, stop := context.WithCancel(t.Context())
		go func() {
			pass(time.Second)
			stop()
		}()
		w.took(stopped, time.Second, "context canceled")
		w.took(t.Context(), 4*time.Second, silent)
		for range 50 {
			w.took(t.Context(), 0, silent)
			pass(time.Minute)
		}
		if _, err := w.Login(t.Context(), "login", "ghcr.io"); err != nil {
			t.Errorf("another credential: %v", err)
		}
		answers <- struct{}{}
		synctest.Wait()
		w.took(t.Context(), 0, "")
		w.took(stopped, 0, "context canceled")

		client := w.client("token", app)
		w.logged()
		w.refused("token", client)
		w.took(t.Context(), 5*time.Second, "")
		for range 50 {
			w.refused("token", client)
			w.took(t.Context(), 0, "")
			pass(time.Minute)
		}
		if said := w.logged(); strings.Count(said, "\n") != 1 || !strings.Contains(said, w.file("token")) {
			t.Errorf("the log has %q; want one line that names the file", said)
		}
		close(answers)
		synctest.Wait()
		if n := w.reads.Load() - reads; n != 3 {
			t.Errorf("%d files were read; want that of the login, and the other one for each time that it did not answer", n)
		}
	})
}

// TestAReadingThatNeverEndsKeepsNoSecretOut: after an hour another one begins with no refusal
// more, and what the first one had does not count, whenever it comes.
func TestAReadingThatNeverEndsKeepsNoSecretOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "a-revoked-token")
		revoked := w.client("token", app)
		pass(time.Minute)
		var begun atomic.Int64
		ends := make(chan struct{})
		w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
			first := begun.Add(1) == 1
			text, err := read()
			if first {
				<-ends
			}
			return text, err
		})
		w.refused("token", revoked)
		w.took(t.Context(), 5*time.Second, "")
		w.write("token", simulator.Token)
		pass(59 * time.Minute)
		if w.client("token", app) != revoked {
			t.Error("another reading began within the hour")
		}
		pass(time.Minute)
		client := w.client("token", app)
		w.serves(client, "after an hour")
		w.logged()
		close(ends)
		synctest.Wait()
		w.serves(w.client("token", web), "after the end of the reading that was left")
		if said := w.logged(); said != "" {
			t.Errorf("a reading that was left is told of: %q", said)
		}
	})
}

// TestTheEndIsTheLastOfAll: whoever waits for a file is let go, no file is read any more, and
// what a reading still brings is not taken and not told.
func TestTheEndIsTheLastOfAll(t *testing.T) {
	for name, test := range map[string]struct{ slow, waits time.Duration }{
		"a reading goes on":            {time.Minute, 2 * time.Second},
		"another secret was seen once": {0, time.Second / 2},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.write("token", "the-one-of-before")
				client := w.client("token", app)
				pass(time.Minute)
				w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
					pass(test.slow)
					return read()
				})
				w.write("token", simulator.Token)
				w.refused("token", client)
				go func() {
					pass(test.waits)
					w.Close()
				}()
				w.took(t.Context(), test.waits, errClosed.Error())
				reads := w.reads.Load()
				pass(time.Hour)
				if n := w.reads.Load() - reads; test.slow == 0 && n != 0 {
					t.Errorf("the file was read %d times after the end", n)
				}
				if said := w.logged(); said != "" {
					t.Errorf("after the end the log has %q", said)
				}
				if !w.named["token"].held.Equal(secret.Hide("the-one-of-before")) {
					t.Error("a secret was taken after the end")
				}
			})
		})
	}
}

// TestEachReasonIsToldOnce while the trouble lasts, however many reasons take turns, and again
// when it comes again.
func TestEachReasonIsToldOnce(t *testing.T) {
	broken := errors.New("input/output error")
	for name, test := range map[string]struct {
		takes time.Duration
		ends  error
		lines int
	}{
		"it fails at once":            {0, broken, 1},
		"it is slow, and fails":       {20 * time.Second, broken, 2},
		"it is slow, and ends well":   {20 * time.Second, nil, 1},
		"it is slow, and never fails": {10 * time.Minute, nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.write("token", simulator.Token)
				client := w.client("token", app)
				var well atomic.Bool
				w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
					if well.Load() {
						return read()
					}
					pass(test.takes)
					if test.ends != nil {
						return secret.Text{}, test.ends
					}
					return read()
				})
				for range 2 {
					well.Store(false)
					for range 120 {
						w.refused("token", client)
						w.client("token", app)
						pass(30 * time.Second)
					}
					if said := w.logged(); strings.Count(said, "\n") != test.lines {
						t.Errorf("the log of an hour has %q; want %d lines", said, test.lines)
					}
					well.Store(true)
					pass(10 * time.Minute)
					w.client("token", app)
					pass(5 * time.Second)
					w.refused("token", client)
					w.client("token", app)
				}
			})
		})
	}
}
