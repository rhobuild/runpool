// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestWhoIsRefusedHearsWhatIsWrongWithTheFile: he goes on with the client of before, and would
// take the new secret for a bad one. It ends when the file is good.
func TestWhoIsRefusedHearsWhatIsWrongWithTheFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "a-revoked-token")
		client := w.client("token", app)
		refusal := w.asks(client)
		pass(time.Minute)
		w.write("token", simulator.Token+"\nand a line more")
		if told := w.Heard("token", client, refusal); told.Error() != refusal.Error() {
			t.Errorf("before the file is read again a refusal is told as %q", told)
		}
		w.client("token", app)

		told := w.Heard("token", client, refusal)
		if _, is := errors.AsType[*githubactions.Error](told); !is || !errors.Is(told, githubactions.ErrRefused) {
			t.Errorf("the refusal is lost in %v", told)
		}
		for _, says := range []string{"credential token", refusal.Error(), w.file("token"), "a line break"} {
			if !strings.Contains(told.Error(), says) {
				t.Errorf("whoever is refused is told %q; want %q in it", told, says)
			}
		}
		if strings.HasPrefix(told.Error(), refusal.Error()) {
			t.Errorf("%q begins as the refusal alone, and who keeps the beginning of a text sees nothing new", told)
		}
		if other := w.Heard("token", client, githubactions.ErrFailed); other.Error() != githubactions.ErrFailed.Error() {
			t.Errorf("what is no refusal is told as %q", other)
		}

		w.write("token", simulator.Token)
		pass(5 * time.Second)
		w.serves(w.client("token", app), "the file that is good at last")
		if told := w.Heard("token", client, refusal); told.Error() != refusal.Error() {
			t.Errorf("after a good reading a refusal is told as %q", told)
		}
	})
}

// TestAFileThatOthersMayUseIsWarnedOf at the start, before it is read and whatever its mode is.
func TestAFileThatOthersMayUseIsWarnedOf(t *testing.T) {
	var log strings.Builder
	New([]config.Credential{
		{Name: "open", GitHubTokenFile: "/run/open", UnsafeFilePermissions: true},
		{Name: "closed", GitHubTokenFile: "/run/closed"},
	}, subsystem, nil, slog.New(slog.NewTextHandler(&log, nil)))
	if said := log.String(); strings.Count(said, "\n") != 1 || !strings.Contains(said, "level=WARN") || !strings.Contains(said, "/run/open") {
		t.Errorf("the log has %q; want one warning, of the file that is open", said)
	}
}

// lone is a log that nobody may wait for: who writes there has the lock of no account.
type lone struct {
	slog.Handler
	lines func(locked bool)
	of    *account
}

func (l lone) Handle(context.Context, slog.Record) error {
	free := l.of.mu.TryLock()
	if free {
		l.of.mu.Unlock()
	}
	l.lines(!free)
	return nil
}

// TestNobodyWaitsForTheLog, which may be a pipe that nobody reads.
func TestNobodyWaitsForTheLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", "the-one-of-before")
		client, one := w.client("token", app), w.named["token"]
		var lines, takes atomic.Int64
		one.log = slog.New(lone{slog.NewTextHandler(io.Discard, nil), func(locked bool) {
			if n := lines.Add(1); locked {
				t.Errorf("the lock is held while the line %d is logged", n)
			}
		}, one})
		w.reading("token", func(read func() (secret.Text, error)) (secret.Text, error) {
			pass(time.Duration(takes.Load()) * time.Second)
			return read()
		})
		takes.Store(1)
		for _, text := range []string{"two\nlines", "another-one"} {
			pass(time.Minute)
			w.write("token", text)
			w.refused("token", client)
			// Whoever asked is gone before the line comes, or he might have the lock then.
			gone, end := context.WithTimeout(t.Context(), time.Second/2)
			w.took(gone, time.Second/2, "deadline exceeded")
			end()
		}
		pass(time.Minute)
		takes.Store(6)
		w.refused("token", client)
		w.took(t.Context(), 5*time.Second, "")
		if pass(time.Minute); lines.Load() != 3 {
			t.Errorf("the log has %d lines; want one for each time", lines.Load())
		}
	})
}

// TestAllAtOnce is for the race detector: whoever asks by one credential does so beside the
// others, while its file changes and until the end.
func TestAllAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.write("token", simulator.Token)
		w.write("password", "a password")
		ask := func(url string) error {
			client, err := w.Client(t.Context(), "token", url)
			login, other := w.Login(t.Context(), "login", "ghcr.io")
			if other == nil && login.Password.IsZero() {
				t.Error("a login has no password")
			}
			w.refused("token", client)
			w.refused("login", nil)
			w.Hold("token").Until()
			return errors.Join(err, other)
		}
		var all sync.WaitGroup
		for i := range 20 {
			all.Go(func() {
				for j := range 100 {
					if err := ask([]string{app, web}[j%2]); err != nil {
						t.Error(err)
					}
					if i == 0 && j%10 == 0 {
						more := strings.Repeat("x", j%20)
						w.write("token", simulator.Token+more)
						w.write("password", "a password"+more)
					}
					pass(time.Duration(i*j%97) * 10 * time.Millisecond)
				}
			})
		}
		all.Wait()
		for range 5 {
			all.Go(func() {
				if err := ask(app); err != nil && !errors.Is(err, errClosed) {
					t.Error(err)
				}
			})
			all.Go(w.Close)
		}
		all.Wait()
	})
}
