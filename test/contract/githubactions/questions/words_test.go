// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// verdict is what an answer says, or that there is none.
type verdict string

const (
	yes  verdict = "yes"
	no   verdict = "no"
	none verdict = "no answer"
)

// asked is a question, a GitHub, and what that one has to say.
type asked struct {
	question string
	rounds   int
	at       func(*testing.T) place.Place
	want     verdict
	says     string // a part of what it saw, or of why there is no answer
}

func answers(t *testing.T, all map[string]asked) {
	t.Helper()
	for name, test := range all {
		t.Run(name, func(t *testing.T) {
			answer, err := ask(t, test.question, test.rounds, test.at)
			got, said := no, strings.Join(answer.Saw, "\n")
			switch {
			case err != nil:
				got, said = none, err.Error()
			case answer.Holds:
				got = yes
			}
			if got != test.want || !strings.Contains(said, test.says) {
				t.Errorf("it gave %s, and said %q; want %s, with %q", got, said, test.want, test.says)
			}
		})
	}
}

func TestWhoGetsAJobIsAsked(t *testing.T) {
	const labels, levels, group = "labels-choose-the-set", "one-word-at-two-levels", "group-and-label"
	answers(t, map[string]asked{
		"the labels choose": {labels, 5, measured(as), yes, "[m]: 5 of 5 jobs went as they have to, 5 to {s, m, a}\n"},
		"another set has the free ones": {labels, 2, measured(func(b *simulator.Behavior) { b.MostRoomFirst = true }), yes,
			"[m]: 2 of 2 jobs went as they have to, 2 to {l, m, a}\n"},
		"a set has a job by its name":   {labels, 1, otherwise(goesByName), no, "[w]: 0 of 1 jobs went as they have to, 1 to {x}, called w"},
		"a set has a job by one of two": {labels, 1, otherwise(goesByTheFirst), no, "[m, b]: 0 of 1 jobs went as they have to, 1 to {s, m, a}\n"},
		"the case of a label counts":    {labels, 1, otherwise(runsOn(lowerAlone)), no, "[A, S], in capitals: 0 of 1 jobs went as they have to, 1 to nobody\n[l, m]: 1 of 1"},
		"the order of labels counts":    {labels, 1, otherwise(goesByTheOrder), no, "[s, a]: 1 of 1 jobs went as they have to, 1 to {s, m, a}\n[A, S], in capitals: 0 of 1 jobs"},
		"GitHub drops the labels":       {labels, 1, measured(func(b *simulator.Behavior) { b.DropsLabels = true }), no, "[s]: 0 of 1 jobs went as they have to, 1 to nobody\n"},
		"a job is given twice":          {labels, 1, otherwise(twice), no, "[s]: 0 of 1 jobs went as they have to, 1 more than once\n"},
		"a job comes again 29 s later":  {labels, 1, otherwise(again(29 * time.Second)), no, "[s]: 0 of 1 jobs went as they have to, 1 more than once\n"},
		"a job is told 100 s late": {labels, 1, func(t *testing.T) place.Place {
			return slow{simulated.New(t, simulator.Measured()), 8, 100 * time.Second}
		}, yes, "[s]: 1 of 1 jobs"},
		"a job lapses while its run is made": {labels, 1, otherwise(func(o *other) { o.lasts = 400 * time.Second }), yes, "[s]: 1 of 1 jobs"},
		"a job that nobody queued":           {labels, 1, otherwise(called("another")), none, "a job that its round did not queue"},
		"a job of another run":               {labels, 1, otherwise(ofAnotherRun), none, "a job that its round did not queue"},
		"a machine of GitHub's runs a job": {labels, 1, otherwise(records(place.Record{State: "in_progress", Runner: "GitHub Actions 1"})), none,
			"ran 8 jobs of a round"},
		"somebody cancels the run": {labels, 1, otherwise(endsTheRun(10 * time.Second)), none, "the job 1 ended, and no machine had had it"},
		"the repository comes first": {levels, 4, measured(as), yes,
			"[w]: 4 of 4 jobs went as they have to, 4 to the set of the repository\n"},
		"the older set comes first": {levels, 4, otherwise(goesByTheAge), yes,
			"[w]: 4 of 4 jobs went as they have to, 2 to the set of the organization, 2 to the set of the repository\n"},
		"self-hosted needs no set": {levels, 1, otherwise(runsOn(withoutSelfHosted)), no,
			"[self-hosted, w]: 0 of 1 jobs went as they have to, 1 to the set of the repository\n"},
		"the organization serves another repository": {levels, 1, unserved, none,
			"[o], of the organization alone went to nobody"},
		"the group and the label choose": {group, 2, measured(as), yes, "[w] of the second group: 2 of 2 jobs went as they have to, 2 to {w} of the second group\n"},
		"the group is not read":          {group, 1, otherwise(runsOn(withoutGroup)), no, "[w] of the second group: 0 of 1 jobs went as they have to, 1 to {w} of the first group\n"},
		"a group with no such label is not read": {group, 1, otherwise(func(o *other) {
			o.takes = func(job place.Job) []place.Job {
				if job.Name == "job 4" {
					job.RunsOn = withoutGroup(job.RunsOn)
				}
				return []place.Job{job}
			}
		}), no, "[v] of the second group: 0 of 1 jobs went as they have to, 1 to {v} of the first group"},
		"the group does not serve the jobs": {group, 1, otherwise(func(o *other) {
			o.serves = func([]place.Address) []place.Address { return []place.Address{place.RepositoryB} }
		}), none, "does not serve it"},
		"a set is made in another group": {group, 1, otherwise(func(o *other) { o.puts = func(int) int { return 1 } }), none, "in another group"},
	})
}

// TestAWaitingJobIsAsked: GitHub queues it late here, which is as if a set got it late.
func TestAWaitingJobIsAsked(t *testing.T) {
	const question = "label-before-its-set"
	late := func(most int, by time.Duration) func(*testing.T) place.Place {
		return func(t *testing.T) place.Place { return slow{simulated.New(t, simulator.Measured()), most, by} }
	}
	answers(t, map[string]asked{
		"it goes to the new set": {question, 5, measured(as), yes, "the label of a set that was removed: 5 of 5 jobs went to the new set in 6m0s, 0 later, 0 never, and 0 to"},
		"it goes in 5 min 50 s":  {question, 1, late(2, 6*time.Minute+20*time.Second), yes, "the longest that came took 5m50s"},
		"it goes in 6 min 10 s": {question, 1, late(2, 6*time.Minute+40*time.Second), no,
			"0 of 1 jobs went to the new set in 6m0s, 1 later, 0 never, and 0 to another set or twice; the longest that came took 6m10s"},
		"one lapses while the other comes": {question, 1, otherwise(secondLater(6*time.Minute + 20*time.Second)), yes,
			"0 to another set or twice; the longest that came took 0s\nthe label of a set that was removed: 1 of 1 jobs"},
		"the one of the old set never goes": {question, 1, late(1, 0), no,
			"a label that no set had held: 1 of 1 jobs went to the new set in 6m0s, 0 later, 0 never, and 0 to another set or twice; the longest that came took 0s\n" +
				"the label of a set that was removed: 0 of 1 jobs went to the new set in 6m0s, 0 later, 1 never, and 0 to another set or twice"},
		"the label of a set that polled is lost": {question, 1, otherwise(losesTheLabelOfAPoll), no, "removed: 0 of 1 jobs went to the new set in 6m0s, 0 later, 1 never"},
		"each goes to the set of the other":      {question, 1, otherwise(swaps), no, "held: 0 of 1 jobs went to the new set in 6m0s, 0 later, 0 never, and 1 to another"},
		"a set takes 20 s to be made":            {question, 1, otherwise(func(o *other) { o.makes = 20 * time.Second }), yes, "the longest that came took 40s"},
		"a job that nobody queued":               {question, 1, otherwise(called("another")), none, "a job that its round did not queue"},
		"somebody cancels the run":               {question, 1, otherwise(endsTheRun(10 * time.Second)), none, "the job 1 ended, and no machine had had it"},
		"a machine of GitHub's runs a job":       {question, 1, otherwise(records(place.Record{State: "in_progress", Runner: "GitHub Actions 1"})), none, "ran 2 jobs of a round"},
	})
}

// TestTheSetComesAfterTheJob: 30 s after it, or the job would be new to GitHub and would not
// have waited.
func TestTheSetComesAfterTheJob(t *testing.T) {
	var at *other
	answer, err := ask(t, "label-before-its-set", 1, func(t *testing.T) place.Place {
		at = doing(t, simulator.Measured(), func(*other) {})
		return at
	})
	if err != nil || !answer.Holds {
		t.Fatalf("it gave %+v and %v", answer, err)
	}
	made := 0
	for _, call := range at.GitHub.Calls() {
		if call.Route == simulator.Create && !call.At.Before(at.last.Add(30*time.Second)) {
			made++
		}
	}
	if made != 2 {
		t.Errorf("%d sets were made 30 s after the jobs; want the two that hold their labels", made)
	}
}

// TestAJobThatNobodyMayHaveIsNotWaitedFor: the time that GitHub has to tell of a job is for
// the others, and each round would take it.
func TestAJobThatNobodyMayHaveIsNotWaitedFor(t *testing.T) {
	answer, err := ask(t, "labels-choose-the-set", 1, func(t *testing.T) place.Place {
		begun := time.Now()
		t.Cleanup(func() {
			if took := time.Since(begun); took > time.Minute {
				t.Errorf("a round took %s", took)
			}
		})
		return measured(as)(t)
	})
	if err != nil || !answer.Holds {
		t.Errorf("it gave %+v and %v", answer, err)
	}
}
