// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// TestAChangedSecretOpensTheNextSession: GitHub takes another key while a listener waits, and the file
// has it some time later. The same listener goes on by it.
func TestAChangedSecretOpensTheNextSession(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		file := filepath.Join(s.TempDir(), "key")
		install := func() string {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			s.must(err)
			s.github.Install(simulator.App{ClientID: "Iv1.app", Installation: 41, Account: "acme", Key: &key.PublicKey})
			return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
		}
		put(s.T, file, install())
		accounts := account.New([]config.Credential{{Name: "app", UnsafeFilePermissions: true,
			GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: 41, PrivateKeyFile: file}}}, "test", s, slog.New(slog.DiscardHandler))
		r := s.serving("linux")
		r.Credential = "app"
		b := s.beginBy(accounts, sized("linux", 1))
		b.Serve(r)
		s.pass(20 * time.Minute)
		next := install()
		s.github.ExpireTenant()
		s.github.ExpireQueueToken(r.Name)
		s.pass(20 * time.Minute)
		if b.Serve(r) || len(s.sessions()) != 0 && s.calls(simulator.Open) != 1 {
			s.Errorf("by the former key it has the sessions %v", s.sessions())
		}
		put(s.T, file, next)
		run := s.runs(time.Minute, "linux")
		s.pass(10 * time.Minute)
		if !b.Serve(r) || !s.succeeded(run) {
			s.Errorf("by the new key it is open: %t, and its job is %+v", b.Serve(r), s.github.Job(run))
		}
		b.leave()
		s.quiet(simulator.JobWaits)
	})
}

// offering has GitHub offer each job that it gives, and ask whoever takes one to wait, once it is on.
type offering struct {
	http.RoundTripper
	on atomic.Bool
}

func (o *offering) RoundTrip(q *http.Request) (*http.Response, error) {
	if !o.on.Load() {
		return o.RoundTripper.RoundTrip(q)
	}
	if strings.HasSuffix(q.URL.Path, "/acquirejobs") {
		refuses := httptest.NewRecorder()
		refuses.Header().Set("Retry-After", "180")
		refuses.WriteHeader(http.StatusTooManyRequests)
		return refuses.Result(), nil
	}
	answer, err := o.RoundTripper.RoundTrip(q)
	if err != nil {
		return nil, err
	}
	says, err := io.ReadAll(answer.Body)
	answer.Body, answer.ContentLength = io.NopCloser(bytes.NewReader(bytes.ReplaceAll(says, []byte("JobAssigned"), []byte("JobAvailable")))), -1
	return answer, err
}

// TestASetRestsWithItsCredential: GitHub asked one set to wait, in any of its calls, and another one
// with the same credential does not open meanwhile.
func TestASetRestsWithItsCredential(t *testing.T) {
	t.Parallel()
	// GitHub says it to each call until somebody has heard it: a poll may be cut as its answer comes.
	limit := simulator.Limited(1000, 3*time.Minute)
	in := func(route simulator.Route) func(*stand, *begun, scalesets.Row) func() {
		return func(s *stand, _ *begun, _ scalesets.Row) func() { return s.github.Break(route, limit) }
	}
	for name, asks := range map[string]func(s *stand, b *begun, first scalesets.Row) (heard func()){
		"a poll":                in(simulator.Poll),
		"an acknowledgement":    in(simulator.Acknowledge),
		"the start of a runner": in(simulator.JIT),
		"an offer": func(s *stand, _ *begun, _ scalesets.Row) func() {
			s.via.(*offering).on.Store(true)
			s.pass(time.Minute) // The next poll is by it.
			return func() {}
		},
		"an opening": func(s *stand, b *begun, first scalesets.Row) func() {
			heard := s.github.Break(simulator.Open, limit)
			b.Close(first)
			s.pass(0) // The pool finds no runner of it.
			b.Close(first)
			b.Serve(first)
			return heard
		},
		"the end of a session": func(s *stand, b *begun, first scalesets.Row) func() {
			heard := s.github.Break(simulator.Close, limit)
			b.Close(first)
			s.pass(0)
			b.Close(first)
			return heard
		},
		"the end of a silent one": func(s *stand, _ *begun, _ scalesets.Row) func() {
			s.github.Break(simulator.Poll, simulator.Times(80, http.StatusNotImplemented))
			return s.github.Break(simulator.Close, limit)
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.via = &offering{RoundTripper: s.via}
				first, second := s.serving("linux"), s.serving("java")
				b := s.begin(sized("linux", 1), sized("java", 1))
				b.Serve(first)
				s.pass(time.Second)
				heard := asks(s, b, first)
				run := s.runs(time.Minute, "linux")
				s.until("the credential rests", func() bool { return b.Accounts.Hold("token").Until().After(time.Now()) })
				heard()
				before := s.calls(simulator.Open)
				b.Serve(first)
				b.Serve(second)
				s.pass(3*time.Minute - 2*time.Second)
				if n := s.calls(simulator.Open); n != before {
					s.Errorf("GitHub was asked for %d sessions while it asked to wait", n-before)
				}
				s.pass(10 * time.Minute)
				if !b.Serve(first) || !b.Serve(second) || !s.succeeded(run) {
					s.Errorf("after it the sessions are %v, and the job %+v", s.sessions(), s.github.Job(run))
				}
				b.leave()
				s.quiet(simulator.JobWaits, simulator.CallRepeated) // A poll that fails as the room changes is not told from one that this ended.
			})
		})
	}
}

// TestARunnerWaitsForTheCredentialOfItsSet, by which GitHub asked another set to wait in a poll.
func TestARunnerWaitsForTheCredentialOfItsSet(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 2
		b, first, second := s.begin(sized("linux", 1), sized("java", 1)), s.serving("linux"), s.serving("java")
		b.Serve(first)
		s.pass(20 * time.Second)
		b.Serve(second)
		s.pass(time.Second)
		s.github.Break(simulator.Poll, simulator.Limited(1, 3*time.Minute))
		s.until("the credential rests", func() bool { return b.Accounts.Hold("token").Until().After(time.Now()) })
		run := s.runs(time.Minute, "java") // whose poll goes on
		s.pass(2 * time.Minute)
		if n := s.calls(simulator.JIT); n != 0 {
			s.Errorf("while GitHub asked to wait it was asked for %d runners", n)
		}
		s.pass(10 * time.Minute)
		if !s.succeeded(run) {
			s.Errorf("after it the job is %+v", s.github.Job(run))
		}
		b.leave()
		s.quiet()
	})
}

// two gives the accounts of two credentials of one person, named token and second. GitHub may ask each
// of them alone to wait.
func (s *stand) two() *account.Accounts {
	s.Helper()
	var all []config.Credential
	for _, name := range []string{"token", "second"} {
		file := filepath.Join(s.TempDir(), name)
		put(s.T, file, simulator.Token)
		all = append(all, config.Credential{Name: name, GitHubTokenFile: file, UnsafeFilePermissions: true})
	}
	return account.New(all, "test", s, slog.New(slog.DiscardHandler))
}

// TestARowWithNoCredentialTakesNoneAway, nor the address by which that one reaches the set: what a set
// that retires has in its row may be a former one, until somebody has asked GitHub about it again.
func TestARowWithNoCredentialTakesNoneAway(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		b.Serve(r)
		s.pass(time.Second)
		run := s.runs(time.Hour, "linux")
		s.pass(5 * time.Minute)
		r.Credential, r.Target.URL = "", "https://github.com/acme/former"
		b.Close(r)
		s.github.Break(simulator.Poll, simulator.Limited(1, 3*time.Minute))
		s.until("the credential rests", func() bool { return b.Accounts.Hold("token").Until().After(time.Now()) })
		s.until("another session opens", func() bool { return s.calls(simulator.Open) == 2 })
		next := s.runs(time.Minute, "linux")
		s.pass(2 * time.Hour)
		if job := s.github.Job(next); !s.succeeded(run) || !job.Assigned.IsZero() {
			s.Errorf("its job is %+v, and the next one %+v", s.github.Job(run), job)
		}
		s.until("the set is over", func() bool { return b.Close(r) })
		b.leave()
		s.quiet(simulator.JobWaits)
	})
}

// TestASessionGoesOnByItsCredential when the set gets another one, and the next session is by that one.
func TestASessionGoesOnByItsCredential(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.beginBy(s.two(), sized("linux", 1)), s.serving("linux")
		b.Serve(r)
		s.pass(time.Minute)
		r.Credential = "second"
		b.Serve(r)
		s.pass(20 * time.Minute)
		if !b.Serve(r) || s.calls(simulator.Open) != 1 {
			s.Errorf("it is open: %t, after %d openings", b.Serve(r), s.calls(simulator.Open))
		}
		s.github.Break(simulator.Open, simulator.Limited(1, 10*time.Minute))
		mend := s.github.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
		s.pass(8 * time.Minute)
		if first, second := b.Accounts.Hold("token").Until(), b.Accounts.Hold("second").Until(); !first.IsZero() || !second.After(time.Now()) {
			s.Errorf("the next opening has the first credential rest until %v, and the second until %v", first, second)
		}
		mend()
		s.pass(15 * time.Minute)
		if !b.Serve(r) {
			s.Error("after it the set has no session")
		}
		b.leave()
		s.quiet(simulator.CallRepeated) // Who leaves says the zero at once, also after a poll that failed.
	})
}

// TestAnotherCredentialEndsTheRest that GitHub asked of the first one, also of a set that closes: it
// has a runner, and by the last number that it announced GitHub would give it another job.
func TestAnotherCredentialEndsTheRest(t *testing.T) {
	t.Parallel()
	for name, tell := range map[string]func(*begun, scalesets.Row) bool{"served": (*begun).Serve, "closed": (*begun).Close} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room = 2
				b, r := s.beginBy(s.two(), sized("linux", 1)), s.serving("linux")
				b.Serve(r)
				s.pass(time.Second)
				first := s.runs(2*time.Hour, "linux")
				s.pass(5 * time.Minute)
				s.github.Break(simulator.Poll, simulator.Limited(1, time.Hour))
				s.pass(3 * time.Minute)
				if tell(b, r) || b.Accounts.Hold("token").Until().IsZero() {
					s.Fatalf("it has a session while its credential rests until %v", b.Accounts.Hold("token").Until())
				}
				r.Credential = "second"
				tell(b, r)
				s.pass(time.Minute)
				next := s.runs(time.Minute, "linux")
				s.pass(5 * time.Minute)
				if s.succeeded(next) != (name == "served") || s.github.Job(next).Assigned.IsZero() != (name == "closed") {
					s.Errorf("a few minutes after it got the other one the next job is %+v", s.github.Job(next))
				}
				if n := s.calls(simulator.Open); n != 2 {
					s.Errorf("GitHub was asked for %d sessions; want one by each credential", n)
				}
				s.pass(2 * time.Hour)
				if !s.succeeded(first) {
					s.Errorf("its job is %+v", s.github.Job(first))
				}
				b.leave()
				s.quiet(simulator.JobWaits)
			})
		})
	}
}
