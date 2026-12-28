// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestQuietNamesEachRuleThatBroke. The tests of the controller hold by it that no job waits while
// there is room and that nothing is left at GitHub. Of a rule that went silent they would tell
// nothing, but for the sessions that are left.
func TestQuietNamesEachRuleThatBroke(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		github := simulator.New(simulator.Measured())
		client, err := githubactions.NewClient(githubactions.ClientConfig{ConfigURL: "https://github.com/acme/app",
			Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: github.Transport(t)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		hears := func(set, room int, until time.Duration) <-chan error {
			ended := make(chan error, 1)
			session, err := client.OpenSession(t.Context(), set, "one owner")
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				var err error
				for begun := time.Now(); err == nil && time.Since(begun) < until; {
					var u githubactions.Update
					if u, err = session.Poll(t.Context(), room); err == nil && u.ID != 0 {
						err = session.Handled(t.Context(), u.ID)
					}
				}
				ended <- err
			}()
			return ended
		}
		var ends []<-chan error
		for room, name := range []string{"waits", "served", "idle"} {
			set, err := client.MakeSet(t.Context(), 1, name, []string{name})
			if err != nil {
				t.Fatal(err)
			}
			ends = append(ends, hears(set.ID, 2*room, 6*time.Minute))
		}
		<-time.After(time.Second)
		for _, label := range []string{"waits", "served", "served"} {
			github.Queue(simulator.Job{Repository: "acme/app", Labels: []string{label}})
		}
		runner, err := client.NewRunner(t.Context(), 3, "runner", "_work")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := github.StartRunner(runner.Encoded.Reveal()); err != nil {
			t.Fatal(err)
		}
		for _, end := range ends {
			if err := <-end; err != nil {
				t.Fatal(err)
			}
		}
		github.Break(simulator.Find, simulator.Always(http.StatusForbidden))
		for range 2 {
			if _, _, err := client.SetNamed(t.Context(), 1, "waits"); err == nil {
				t.Fatal("a broken call was answered")
			}
		}
		var named []simulator.Rule
		for _, breach := range github.Quiet() {
			named = append(named, breach.Rule)
		}
		slices.Sort(named)
		want := []simulator.Rule{simulator.JobWaits, simulator.JobUnserved, simulator.SetOvertaken, simulator.RunnerIdle,
			simulator.CallRepeated, simulator.SessionLeft, simulator.RunnerLeft}
		slices.Sort(want)
		if named = slices.Compact(named); !slices.Equal(named, want) {
			t.Errorf("it names %v; want %v", github.Quiet(), want)
		}
	})
}
