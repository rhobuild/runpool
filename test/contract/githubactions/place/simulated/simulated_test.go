// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulated_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// open gives the session of a new set, which is one of a repository when it names no group.
func open(t *testing.T, p *simulated.Place, at place.Address, asked place.Set) *scaleset.MessageSessionClient {
	t.Helper()
	set, err := p.Set(t.Context(), at, asked)
	if err != nil {
		t.Fatal(err)
	}
	client, err := p.Client(at)
	if err != nil {
		t.Fatal(err)
	}
	session, err := client.MessageSessionClient(t.Context(), set.ID, "some")
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// The jobs that are queued together are one run, for whoever is told of them and for whoever
// reads it, and end with it.
func TestTheJobsOfABatchAreOneRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := simulated.New(t, simulator.Measured())
		session := open(t, p, place.RepositoryA, place.Set{Name: "linux"})
		labels := func(label string) place.RunsOn { return place.RunsOn{Labels: []string{label}} }
		batch, err := p.Queue(t.Context(), place.RepositoryA, place.Job{Name: "first", RunsOn: labels("linux")}, place.Job{Name: "second", RunsOn: labels("linux")},
			place.Job{Name: "third", RunsOn: labels("ubuntu-24.04"), Lasts: time.Minute}, place.Job{Name: "fourth", RunsOn: labels("nobody-holds-this")})
		if err != nil {
			t.Fatal(err)
		}
		told := map[string]int64{}
		for last := 0; len(told) < 2; {
			message, err := session.GetMessage(t.Context(), last, 2)
			if err != nil || message == nil {
				t.Fatalf("it told %v, and then %v and %v", told, message, err)
			}
			last = message.MessageID
			for _, job := range message.JobAssignedMessages {
				told[job.JobDisplayName] = job.WorkflowRunID
			}
		}
		if told["first"] != batch.Run || told["second"] != batch.Run {
			t.Errorf("the messages tell of the runs %v; want %d for both", told, batch.Run)
		}
		synctest.Sleep(20 * time.Second)
		stands := func() (all []string) {
			records, err := p.Jobs(t.Context(), batch)
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range records {
				if (one.Runner != "") != (one.Name == "third") {
					t.Errorf("the job %s has the runner %q", one.Name, one.Runner)
				}
				all = append(all, one.Name+" "+one.State+" "+one.Result)
			}
			return all
		}
		if got, want := stands(), []string{"first queued ", "second queued ", "third in_progress ", "fourth queued "}; !slices.Equal(got, want) {
			t.Errorf("the jobs stand as %q; want %q", got, want)
		}
		if err := p.Cancel(t.Context(), batch); err != nil {
			t.Fatal(err)
		}
		if got, want := stands(), []string{"first completed cancelled", "second completed cancelled", "third completed cancelled", "fourth completed cancelled"}; !slices.Equal(got, want) {
			t.Errorf("once it is cancelled they stand as %q; want %q", got, want)
		}
	})
}

// A set of a group is given the jobs of the repositories that the group serves, and is listed
// among those of the organization.
func TestAGroupServesItsRepositoriesAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := simulated.New(t, simulator.Measured())
		group, err := p.Group(t.Context(), "some", place.RepositoryB)
		if err != nil {
			t.Fatal(err)
		}
		session := open(t, p, place.Organization, place.Set{Name: "linux", Group: group.Number})
		open(t, p, place.Organization, place.Set{Name: "small"})
		open(t, p, place.RepositoryA, place.Set{Name: "large"})
		for name, in := range map[string]place.Address{"of a": place.RepositoryA, "of b": place.RepositoryB, "of c": place.RepositoryC} {
			if _, err := p.Queue(t.Context(), in, place.Job{Name: name, RunsOn: place.RunsOn{Labels: []string{"linux"}}}); err != nil {
				t.Fatal(err)
			}
		}
		message, err := session.GetMessage(t.Context(), 0, 3)
		if err != nil || message == nil || len(message.JobAssignedMessages) != 1 || message.JobAssignedMessages[0].JobDisplayName != "of b" {
			t.Errorf("the set was told %+v and %v; want the job of the repository b alone", message, err)
		}
		for at, want := range map[place.Address][]string{place.Organization: {"linux", "small"}, place.RepositoryA: {"large"}, place.RepositoryB: nil} {
			all, err := p.Sets(t.Context(), at)
			var got []string
			for _, one := range all {
				got = append(got, one.Name)
			}
			slices.Sort(got)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("the %s has the sets %q, and it gave %v; want %q", at, got, err, want)
			}
		}
	})
}

func TestARunnerIsAsItIsListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := simulated.New(t, simulator.Measured())
		set, err := p.Set(t.Context(), place.RepositoryA, place.Set{Name: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Runner(t.Context(), place.RepositoryA, set.ID, "linux-1")
		if err != nil || got == nil || got.Name != "linux-1" || got.ID == 0 || got.RunnerScaleSetID != set.ID {
			t.Errorf("it gave %+v and %v; want the runner of the set", got, err)
		}
	})
}
