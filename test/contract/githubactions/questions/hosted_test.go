// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"context"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// githubs is a label of GitHub's own machines, the one of the question.
const githubs = "ubuntu-24.04"

// leaves has another run hold a set with these labels at an address, with room for 20 jobs,
// and nobody there any more.
func leaves(at place.Address, labels ...string) func(*other) {
	return func(o *other) {
		ctx, group := o.t.Context(), place.Group{Number: 1}
		if at == place.Organization { // and not in its default group
			var err error
			if group, err = o.Place.Group(ctx, "of-another-run", place.RepositoryA); err != nil {
				o.t.Fatal(err)
			}
		}
		set, err := o.Place.Set(ctx, at, place.Set{Name: "of-another-run", Labels: labels, Group: group.Number})
		if err != nil {
			o.t.Fatal(err)
		}
		client, err := o.Place.Client(at)
		if err != nil {
			o.t.Fatal(err)
		}
		session, err := client.MessageSessionClient(ctx, set.ID, "another")
		if err != nil {
			o.t.Fatal(err)
		}
		during, done := context.WithTimeout(ctx, time.Second)
		defer done()
		if message, err := session.GetMessage(during, 0, 20); message != nil || during.Err() == nil {
			o.t.Fatalf("it was told %+v and %v before there was a job", message, err)
		}
	}
}

func TestAWordOfGitHubIsAsked(t *testing.T) {
	const question = "a-word-of-github"
	who := func(h simulator.Hosted, changes ...func(*other)) func(*testing.T) place.Place {
		return func(t *testing.T) place.Place {
			behavior := simulator.Measured()
			behavior.Hosted = h
			return doing(t, behavior, func(o *other) {
				for _, change := range changes {
					change(o)
				}
			})
		}
	}
	// GitHub shows the first job otherwise, while no machine has it.
	shows := func(state, runner string) func(*other) {
		return func(o *other) {
			o.tells = func(all []place.Record) ([]place.Record, error) {
				if all[0].Runner == "" {
					all[0].State, all[0].Runner = state, runner
				}
				return all, nil
			}
		}
	}
	meanwhile := func(o *other) {
		o.made = func(place.Batch, []place.Job) {
			o.made = nil
			leaves(place.RepositoryA, githubs)(o)
		}
	}
	const (
		all    = "20 went to the set, 0 only once it had room for all, and 0 to a machine"
		nobody = "0 went to the set, 20 only once it had room for all, and 0 to a machine"
		theirs = "0 went to the set, 0 only once it had room for all, and 20 to a machine"
	)
	answers(t, map[string]asked{
		"the set keeps its jobs": {question, 20, who(simulator.HostedNever), yes, "with room: of 20 jobs, " + all + " of GitHub's own\nwith none: of 20 jobs, " + nobody},
		"GitHub runs them when it is full": {question, 20, who(simulator.HostedWithNoRoom), no,
			"with room: of 20 jobs, " + all + " of GitHub's own\nwith none: of 20 jobs, " + theirs},
		"GitHub runs them all": {question, 20, measured(as), no, "with room: of 20 jobs, " + theirs + " of GitHub's own\nwith none: of 20 jobs, " + theirs},
		"what waited never comes": {question, 20, func(t *testing.T) place.Place {
			behavior := simulator.Measured()
			behavior.Hosted, behavior.RaiseDelivers = simulator.HostedNever, false
			return doing(t, behavior, func(*other) {})
		}, no, "with none: of 20 jobs, 0 went to the set, 0 only once it had room for all, and 0 to a machine"},
		"a machine of GitHub's has one still": {question, 2, who(simulator.HostedNever, shows("in_progress", "GitHub Actions 1")), no,
			"with room: of 2 jobs, 2 went to the set, 0 only once it had room for all, and 1 to a machine"},
		"more jobs than may run at GitHub": {question, 21, who(simulator.HostedNever), none, "21 jobs are more than the 20"},
		"a job of which the run says nothing": {question, 2, who(simulator.HostedNever, func(o *other) {
			o.tells = func(all []place.Record) ([]place.Record, error) { return all[1:], nil }
		}), none, "does not tell of its job 1"},
		"a job that ended with no machine": {question, 2, who(simulator.HostedNever, shows("completed", "")), none, "the job 1 ended, and no machine had had it"},
		"another run left a set with the word": {question, 20, who(simulator.HostedNever, leaves(place.RepositoryA, "Ubuntu-24.04", "large")), none,
			"another scale set of the repository a holds ubuntu-24.04"},
		"another run left one of the organization": {question, 20, who(simulator.HostedNever, leaves(place.Organization, githubs)), none,
			"another scale set of the organization holds ubuntu-24.04"},
		"another run left one with no word of this": {question, 2, who(simulator.HostedNever, leaves(place.RepositoryA, "ubuntu-22.04")), yes, ""},
		"another run makes one at the same moment":  {question, 20, who(simulator.HostedWithNoRoom, meanwhile), none, "another scale set of the repository a holds"},
		"another run queues jobs of the same names": {question, 5, who(simulator.HostedNever, ofAnotherRun), none, "a job that its round did not queue"},
	})
}

// TestNoJobIsSpentOnASetOfAnotherRun: what it holds is seen before the first job.
func TestNoJobIsSpentOnASetOfAnotherRun(t *testing.T) {
	var at *other
	answer, err := ask(t, "a-word-of-github", 20, func(t *testing.T) place.Place {
		at = doing(t, simulator.Measured(), leaves(place.RepositoryA, githubs))
		return at
	})
	if err == nil || len(at.asked) != 0 {
		t.Errorf("it queued %d jobs, and gave %+v and %v; want no job and no answer", len(at.asked), answer, err)
	}
}

// unlabelled is a GitHub whose list of scale sets tells no labels.
type unlabelled struct{ *other }

func (u unlabelled) Sets(ctx context.Context, at place.Address) ([]scaleset.RunnerScaleSet, error) {
	sets, err := u.other.Sets(ctx, at)
	for i := range sets {
		sets[i].Labels = nil
	}
	return sets, err
}

// TestAListThatTellsNoLabelsIsNoProof: that no other set is seen there says nothing.
func TestAListThatTellsNoLabelsIsNoProof(t *testing.T) {
	var at *other
	answer, err := ask(t, "a-word-of-github", 20, func(t *testing.T) place.Place {
		at = doing(t, simulator.Measured(), leaves(place.RepositoryA, githubs))
		return unlabelled{at}
	})
	if err == nil || len(at.asked) != 0 {
		t.Errorf("it queued %d jobs, and gave %+v and %v; want no job and no answer", len(at.asked), answer, err)
	}
}

// TestTheJobsForGitHubAreFewAndShort: a machine of GitHub's own may run each one, so neither
// an answer nor a call that is lost queues more than 40, and none lasts more than 1 s.
func TestTheJobsForGitHubAreFewAndShort(t *testing.T) {
	for name, tells := range map[string]func([]place.Record) ([]place.Record, error){
		"with an answer":  nil,
		"with a lost one": func([]place.Record) ([]place.Record, error) { return nil, errRefused },
	} {
		t.Run(name, func(t *testing.T) {
			var at *other
			_, err := ask(t, "a-word-of-github", 20, func(t *testing.T) place.Place {
				at = doing(t, simulator.Measured(), func(o *other) { o.tells = tells })
				return at
			})
			if (err != nil) != (tells != nil) || len(at.asked) > 40 || len(at.asked) < 20 || len(at.waiting) != 0 {
				t.Errorf("it queued %d jobs, left %d runs and gave %v; want 40 jobs at the most, and no run", len(at.asked), len(at.waiting), err)
			}
			for _, job := range at.asked {
				if job.Lasts > time.Second {
					t.Fatalf("a job lasts %s", job.Lasts)
				}
			}
		})
	}
}
