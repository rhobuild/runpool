// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// is fails unless an answer holds as it has to, and tells its figures.
func is(t *testing.T, want bool, answer Answer) {
	t.Helper()
	if answer.Holds != want || len(answer.Saw) == 0 {
		t.Errorf("it gave %+v; want one that holds: %t", answer, want)
	}
}

// TestAListIsServedByTheSetThatHoldsIt: once, and by no other set.
func TestAListIsServedByTheSetThatHoldsIt(t *testing.T) {
	right := func() sharing { return sharing{0: {0}, 1: {0}, 2: {0}, 3: {1}, 4: {2}, 5: {3}, 6: {1}, 7: nil} }
	but := func(job int, sets ...int) sharing {
		one := right()
		one[job] = sets
		return one
	}
	for name, test := range map[string]struct {
		all   []sharing
		holds bool
	}{
		"each to its own":                   {[]sharing{right(), but(6, 2)}, true},
		"one to another set":                {[]sharing{right(), but(3, 0)}, false},
		"the free one to a set without it":  {[]sharing{right(), but(6, 3)}, false},
		"one to two sets":                   {[]sharing{right(), but(6, 0, 1)}, false},
		"one twice to its set":              {[]sharing{right(), but(0, 0, 0)}, false},
		"one to nobody":                     {[]sharing{right(), but(4)}, false},
		"the name of a set gets it a job":   {[]sharing{right(), but(7, 3)}, false},
		"a round that tells of one alone":   {[]sharing{right(), {3: {0}}}, false},
		"the last round is wrong, of three": {[]sharing{right(), right(), but(5)}, false},
	} {
		t.Run(name, func(t *testing.T) { is(t, test.holds, judgeShares(test.all, severalLabels())) })
	}
}

// TestAShareIsTold: whoever reads the answer knows where each job went, and the parts add up
// to the jobs. The last round was cut short, and tells of the one that it saw go wrong.
func TestAShareIsTold(t *testing.T) {
	answer := judgeShares([]sharing{{0: {0}, 1: nil}, {0: {1}, 1: nil}, {0: {1}, 1: nil}, {0: {0, 1}, 1: nil}, {0: nil, 1: nil}, {0: {0}, 1: {1}},
		{1: {0}}}, twoLevels())
	is(t, false, answer)
	want := []string{
		"[w]: 4 of 6 jobs went as they have to, 2 to the set of the organization, 2 to the set of the repository, 1 to nobody, 1 more than once",
		"[self-hosted, w]: 5 of 7 jobs went as they have to, 1 to the set of the organization, 1 to the set of the repository, 5 to nobody",
	}
	if !slices.Equal(answer.Saw[:2], want) {
		t.Errorf("it told %q; want %q", answer.Saw, want)
	}
}

// TestALapsedJobMayComeAgain: to a set that may have it, once its first time is over, and
// never to another.
func TestALapsedJobMayComeAgain(t *testing.T) {
	first := time.Now()
	for name, test := range map[string]struct {
		set   int // where it comes again
		after time.Duration
		want  []int
	}{
		"to its set":                    {0, lapses, []int{0}},
		"to its set, and too soon":      {0, lapses - time.Second, []int{0, 0}},
		"to a set that may not have it": {1, lapses, []int{0, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			c := crew{jobs: []errand{{to: []int{0}}}, runs: []int64{41}, heard: []heard{{given: map[string]given{}}, {given: map[string]given{}}}}
			c.heard[0].given["7"] = given{run: 41, name: jobName(0), assigned: first}
			c.heard[test.set].given["8"] = given{run: 41, name: jobName(0), assigned: first.Add(test.after)}
			if got := c.shares()[0]; !slices.Equal(got, test.want) {
				t.Errorf("it was given to the sets %v; want %v", got, test.want)
			}
		})
	}
}

// TestAGroupNarrowsTheLabels: the other set with the label is no answer to the group.
func TestAGroupNarrowsTheLabels(t *testing.T) {
	for name, test := range map[string]struct {
		last  sharing
		holds bool
	}{
		"each to its group":           {sharing{0: {0}, 1: {1}, 2: {2}, 3: nil}, true},
		"one to the other group":      {sharing{0: {1}, 1: {1}, 2: {2}, 3: nil}, false},
		"the group without the label": {sharing{0: {0}, 1: {1}, 2: {2}, 3: {1}}, false},
		"the label without the group": {sharing{0: {0}, 1: {1}, 2: {2}, 3: {2}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			is(t, test.holds, judgeShares([]sharing{{0: {0}, 1: {1}, 2: {2}, 3: nil}, test.last}, twoGroups([2]place.Group{})))
		})
	}
}

// TestAJobThatWaitedIsServed: in 6 minutes, whichever of the two it is, and by the set that
// holds its label.
func TestAJobThatWaitedIsServed(t *testing.T) {
	after := func(took time.Duration) waited { return waited{came: true, took: took} }
	quick := after(time.Second)
	for name, test := range map[string]struct {
		last  map[int]waited
		holds bool
		says  string
	}{
		"soon":         {map[int]waited{0: quick, 1: after(3 * time.Second)}, true, "removed: 2 of 2 jobs went to the new set in 6m0s, 0 later, 0 never, and 0"},
		"in 6 minutes": {map[int]waited{0: after(6 * time.Minute), 1: after(6 * time.Minute)}, true, "the longest that came took 6m0s"},
		"a second later, never held": {map[int]waited{0: after(6*time.Minute + time.Second), 1: quick}, false,
			"held: 1 of 2 jobs went to the new set in 6m0s, 1 later, 0 never, and 0 to another set or twice; the longest that came took 6m1s"},
		"a second later, after another": {map[int]waited{0: quick, 1: after(6*time.Minute + time.Second)}, false, "removed: 1 of 2 jobs went to the new set in 6m0s, 1 later"},
		"never": {map[int]waited{0: quick, 1: {}}, false,
			"removed: 1 of 2 jobs went to the new set in 6m0s, 0 later, 1 never, and 0 to another set or twice; the longest that came took 1s"},
		"to the other set":                {map[int]waited{0: quick, 1: {came: true, strayed: true}}, false, "removed: 1 of 2 jobs went to the new set in 6m0s, 0 later, 0 never, and 1 to another"},
		"a round that tells of one alone": {map[int]waited{1: {came: true, strayed: true}}, false, "held: 1 of 1 jobs"},
	} {
		t.Run(name, func(t *testing.T) {
			answer := judgeWaits([]map[int]waited{{0: quick, 1: quick}, test.last})
			is(t, test.holds, answer)
			if said := strings.Join(answer.Saw, "\n"); !strings.Contains(said, test.says) {
				t.Errorf("it told %q; want %q in it", said, test.says)
			}
		})
	}
	if said := judgeWaits([]map[int]waited{{0: {}, 1: quick}}).Saw[0]; strings.Contains(said, "took") {
		t.Errorf("no job came, and it told %q", said)
	}
}

// TestARaiseIsSoon: within 3 s in 99 cases of 100, and within 10 s in all.
func TestARaiseIsSoon(t *testing.T) {
	after := func(took time.Duration) raised { return raised{came: true, took: took} }
	for name, test := range map[string]struct {
		all    int
		others []raised
		holds  bool
	}{
		"all at the limit":            {100, nil, true},
		"one of 100 at the last":      {100, []raised{after(10 * time.Second)}, true},
		"one of 100 after the last":   {100, []raised{after(10*time.Second + time.Millisecond)}, false},
		"one of 100 that never comes": {100, []raised{{took: told}}, false},
		"two of 100 a little later":   {100, slices.Repeat([]raised{after(3*time.Second + time.Millisecond)}, 2), false},
		"two of 200 a little later":   {200, slices.Repeat([]raised{after(3*time.Second + time.Millisecond)}, 2), true},
	} {
		t.Run(name, func(t *testing.T) {
			is(t, test.holds, judgeRaises(append(slices.Repeat([]raised{after(3 * time.Second)}, test.all-len(test.others)), test.others...)))
		})
	}
}

// TestAWordOfGitHubStays: with the set alone, while it has room and while it has none, and the
// set is given then what waited for it.
func TestAWordOfGitHubStays(t *testing.T) {
	ours, waits, theirs := fate{given: true}, fate{late: true}, fate{hosted: true}
	all := func(one fate) []fate { return slices.Repeat([]fate{one}, 20) }
	but := func(one, last fate) []fate { return append(slices.Repeat([]fate{one}, 19), last) }
	for name, test := range map[string]struct {
		roomed, full []fate
		holds        bool
	}{
		"all to the set, and then all wait":   {all(ours), all(waits), true},
		"one goes late to a set with room":    {but(ours, waits), all(waits), false},
		"one goes nowhere with room":          {but(ours, fate{}), all(waits), false},
		"one to a machine of GitHub's":        {but(ours, theirs), all(waits), false},
		"one to both":                         {but(ours, fate{given: true, hosted: true}), all(waits), false},
		"one with no room, to GitHub's":       {all(ours), but(waits, theirs), false},
		"one with no room, to the set":        {all(ours), but(waits, ours), false},
		"one with no room, that never came":   {all(ours), but(waits, fate{}), false},
		"one with no room, to the set and it": {all(ours), but(waits, fate{late: true, hosted: true}), false},
	} {
		t.Run(name, func(t *testing.T) { is(t, test.holds, judgeFates(test.roomed, test.full)) })
	}
}

// TestALabelComesBackAsItWasGiven: every form of a round, or the answer is a no that names
// the one that does not.
func TestALabelComesBackAsItWasGiven(t *testing.T) {
	right := []shape{{told: "one", is: equal, jobs: 2, reached: 2}, {told: "two", is: equal, jobs: 1, reached: 1}, {told: "three", is: equal}}
	but := func(form int, other shape) []shape {
		all := slices.Clone(right)
		all[form] = other
		return all
	}
	for name, test := range map[string]struct {
		all   [][]shape
		holds bool
		says  string
	}{
		"all of them":             {[][]shape{right}, true, "2 of its 2 jobs"},
		"one is refused":          {[][]shape{but(1, shape{told: "two", is: refused})}, false, "two: GitHub refused it"},
		"one comes back as other": {[][]shape{but(1, shape{told: "two", is: altered, jobs: 1, reached: 1})}, false, "two: it was taken, and given back as another"},
		"one is listed nowhere":   {[][]shape{but(2, shape{told: "three", is: unlisted})}, false, "three: it was taken, and GitHub lists none of that name"},
		"one job of two arrives":  {[][]shape{but(0, shape{told: "one", is: equal, jobs: 2, reached: 1})}, false, "1 of its 2 jobs"},
		"the second round of two": {[][]shape{right, but(1, shape{told: "two", is: refused})}, false, "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			answer := judgeForms(test.all)
			is(t, test.holds, answer)
			if said := strings.Join(answer.Saw, "\n"); !strings.Contains(said, test.says) {
				t.Errorf("it told %q; want %q in it", said, test.says)
			}
		})
	}
}

// TestASetIsAsItWasWritten: but for the case and the order of its labels, and the case of its
// name.
func TestASetIsAsItWasWritten(t *testing.T) {
	asked := form{name: "Some.set", labels: []string{"Large", "java"}}
	for name, test := range map[string]struct {
		name   string
		labels []string
		want   bool
	}{
		"the same":            {"Some.set", []string{"Large", "java"}, true},
		"another case, order": {"some.SET", []string{"JAVA", "large"}, true},
		"a name that was cut": {"Some.se", []string{"Large", "java"}, false},
		"a label cut":         {"Some.set", []string{"Larg", "java"}, false},
		"a label less":        {"Some.set", []string{"Large"}, false},
		"a label more":        {"Some.set", []string{"Large", "java", "x64"}, false},
		"no label":            {"Some.set", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			set := &scaleset.RunnerScaleSet{Name: test.name}
			for _, label := range test.labels {
				set.Labels = append(set.Labels, scaleset.Label{Name: label})
			}
			if got := asWritten(asked, set); got != test.want {
				t.Errorf("it gave %t; want %t", got, test.want)
			}
		})
	}
}
