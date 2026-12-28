// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// rowOf is a set as the controller has it, by one of its credentials.
func rowOf(of set, credential string) scalesets.Row {
	return scalesets.Row{Name: of.name, GitHubID: int(of.githubID), Wanted: scalesets.Wanted{
		Credential: credential, Target: scalesets.Target{URL: "https://github.com/" + repository}}}
}

// asks is who asks GitHub about a set, as a controller that begins has it.
func (s *stand) asks(of set) GitHub {
	s.Helper()
	accounts, _ := accountsOf(s.T, s, simulator.Token)
	return GitHub{Accounts: accounts, Row: func() scalesets.Row { return rowOf(of, "token") }}
}

// TestARunnerIsLetGoWithTheNewSecret: the App gets another key while a job runs. Whoever leads the
// runner is refused until the file has that key, and then takes the runner out of GitHub.
func TestARunnerIsLetGoWithTheNewSecret(t *testing.T) {
	play(t, nil, func(s *stand) {
		file := filepath.Join(s.TempDir(), "key")
		// install has GitHub take one key alone, and gives it as it is written in a file.
		install := func() string {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			s.must(err)
			s.github.Install(simulator.App{ClientID: "Iv1.app", Installation: 41, Account: "acme", Key: &key.PublicKey})
			return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
		}
		put(s.T, file, install())
		accounts := account.New([]config.Credential{{Name: "app", UnsafeFilePermissions: true,
			GitHubApp: config.GitHubApp{ClientID: "Iv1.app", InstallationID: 41, PrivateKeyFile: file}}}, "test", s, slog.New(slog.DiscardHandler))
		s.Cleanup(accounts.Close)
		of := s.set("linux")
		run := s.queue(of, 20*time.Minute)
		c := s.control(of, nil, day)
		c.GitHub = func() (runners.GitHub, *runners.Hold) {
			return GitHub{Accounts: accounts, Row: func() scalesets.Row { return rowOf(of, "app") }}, accounts.Hold("app")
		}
		id := c.start(runners.Job)
		s.pass(10 * time.Minute)
		next := install()
		s.github.ExpireTenant()
		s.pass(20 * time.Minute)
		if r := s.rows()[id]; s.github.Job(run).Result != simulator.Succeeded || r.RemovedAt.IsZero() || !r.AbsentAtGitHubSince.IsZero() {
			s.Errorf("by the former key the store has %+v", r)
		}
		put(s.T, file, next)
		s.pass(20 * time.Minute)
		s.quiet()
	})
}

// TestASetIsAskedAboutByItsCredentialOfThatMoment: while it has none, or one that the
// configuration has no more, nobody is asked. Its runners are the same ones all along.
func TestASetIsAskedAboutByItsCredentialOfThatMoment(t *testing.T) {
	play(t, nil, func(s *stand) {
		s.set("another")
		of := s.set("linux")
		row := rowOf(of, "")
		g := s.asks(of)
		g.Row = func() scalesets.Row { return row }
		before := len(s.github.Calls())
		for credential, says := range map[string]string{"": "nobody knows yet by which credential", "gone": `no credential "gone"`} {
			row.Credential = credential
			_, given, made := g.NewRunner(s.Context(), "one")
			_, found, named := g.RunnerNamed(s.Context(), "one")
			absent, removed := g.RemoveRunner(s.Context(), 7)
			for _, err := range []error{made, named, removed} {
				if err == nil || !strings.Contains(err.Error(), says) {
					s.Errorf("by the credential %q: %v; want that there is %s", credential, err, says)
				}
				if _, asks := errors.AsType[*runners.Limited](err); asks {
					s.Errorf("%v asks to wait", err)
				}
			}
			if !given.IsZero() || found || absent {
				s.Errorf("by the credential %q a runner is given: %t, found: %t, absent: %t", credential, !given.IsZero(), found, absent)
			}
		}
		if asked := s.github.Calls()[before:]; len(asked) != 0 {
			s.Errorf("GitHub was asked %v", asked)
		}
		row.Credential = "token"
		githubID, given, err := g.NewRunner(s.Context(), "one")
		if err != nil || githubID == 0 || given.IsZero() {
			s.Fatalf("by the new credential the runner is %d, with no credential of its own: %t, %v", githubID, given.IsZero(), err)
		}
		if all, err := of.client.RunnersOf(s.Context(), row.GitHubID); err != nil || len(all) != 1 || all[0].Name != "one" {
			s.Errorf("the set has the runners %+v, %v; want the new one", all, err)
		}
		if named, found, err := g.RunnerNamed(s.Context(), "one"); err != nil || !found || named != githubID {
			s.Errorf("by its name it is %d, %t, %v; want %d", named, found, err, githubID)
		}
		for range 2 { // The second time GitHub has it no more, which is as well.
			if absent, err := g.RemoveRunner(s.Context(), githubID); err != nil || !absent {
				s.Errorf("it is absent: %t, %v", absent, err)
			}
		}
	})
}

// TestAFailureIsNoAnswerAboutARunner: nobody said that it is not there, not even who does not find
// its target.
func TestAFailureIsNoAnswerAboutARunner(t *testing.T) {
	const silence = 0
	for _, status := range []int{401, 403, 404, 429, 500, 501, 503, silence} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				g := s.asks(s.set("linux"))
				githubID, _, err := g.NewRunner(s.Context(), "one")
				s.must(err)
				fault := simulator.Always(status)
				if status == silence {
					fault = simulator.Never()
				}
				s.github.Break(simulator.Everything, fault)
				if named, found, err := g.RunnerNamed(s.Context(), "one"); err == nil || found {
					s.Errorf("by its name it is %d, %t, %v", named, found, err)
				}
				if absent, err := g.RemoveRunner(s.Context(), githubID); err == nil || absent {
					s.Errorf("it is absent: %t, %v", absent, err)
				}
				if rests := g.Accounts.Hold("token").Until().After(time.Now()); rests != (status == 429) {
					s.Errorf("the credential rests: %t", rests)
				}
			})
		})
	}
}

// reading is a way to GitHub that gives the body of each request to a function first.
type reading struct {
	http.RoundTripper
	by func(body string)
}

func (r reading) RoundTrip(q *http.Request) (*http.Response, error) {
	if q.Body != nil {
		body, err := io.ReadAll(q.Body)
		if err != nil {
			return nil, err
		}
		r.by(string(body))
		q = q.Clone(q.Context())
		q.Body = io.NopCloser(bytes.NewReader(body))
	}
	return r.RoundTripper.RoundTrip(q)
}

// TestARunnerIsToldWhereItsJobsWork: in the folder _work of its own.
func TestARunnerIsToldWhereItsJobsWork(t *testing.T) {
	play(t, nil, func(s *stand) {
		g, told := s.asks(s.set("linux")), false
		s.via = reading{s.via, func(body string) { told = told || strings.Contains(body, `"workFolder":"_work"`) }}
		if _, _, err := g.NewRunner(s.Context(), "one"); err != nil || !told {
			s.Errorf("GitHub was told of a folder: %t, %v", told, err)
		}
	})
}
