// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

var labelsChooseTheSet = Question{
	Name: "labels-choose-the-set",
	Asks: "A job goes once, to a set that holds every label that it asks for, in any order and case, and the name of a set that is not " +
		"one of its labels brings it none.",
	Else: "If a job goes to a set that lacks a label, a profile has no label beside its name. " +
		"If a set gets a job by its name alone, Runpool counts that name as a label when it says who gets a job.",
	Whole: 20, Short: 1, Lanes: 4,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes,
			func(ctx context.Context, r *round) (sharing, error) { return split(ctx, r, severalLabels()) },
			func(all []sharing) Answer { return judgeShares(all, severalLabels()) })
	},
}

// severalLabels has jobs that one set alone holds, one that three do, and one that asks for
// the name of a set.
func severalLabels() scene {
	s, l, t, m, a, b, x, w := word(), word(), word(), word(), word(), word(), word(), word()
	asks := func(labels ...string) place.RunsOn { return place.RunsOn{Labels: labels} }
	return scene{
		sets: []offer{
			{told: "{s, m, a}", at: here, name: word(), labels: []string{s, m, a}},
			{told: "{l, m, a}", at: here, name: word(), labels: []string{l, m, a}},
			{told: "{t, m, b}", at: here, name: word(), labels: []string{t, m, b}},
			{told: "{x}, called w", at: here, name: w, labels: []string{x}},
		},
		jobs: []errand{
			{told: "[s]", asks: asks(s), to: []int{0}},
			{told: "[s, a]", asks: asks(s, a), to: []int{0}},
			{told: "[A, S], in capitals", asks: asks(strings.ToUpper(a), strings.ToUpper(s)), to: []int{0}},
			{told: "[l, m]", asks: asks(l, m), to: []int{1}},
			{told: "[m, b]", asks: asks(m, b), to: []int{2}},
			{told: "[x]", asks: asks(x), to: []int{3}},
			{told: "[m]", asks: asks(m), to: []int{0, 1, 2}},
			{told: "[w]", asks: asks(w)},
		},
	}
}

var oneWordAtTwoLevels = Question{
	Name: "one-word-at-two-levels",
	Asks: "A job for a word that a set of the organization and one of the repository hold goes once, to one of the two. " +
		"With `self-hosted` beside the word, which neither holds, it goes to nobody.",
	Else: "If the job goes to both or to none, no machine serves a repository by its own entry and by that of its organization. " +
		"If `self-hosted` needs no set that holds it, Runpool counts it as a label of every profile.",
	Whole: 10, Lanes: 2,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, func(ctx context.Context, r *round) (sharing, error) {
			s := twoLevels()
			// The other set is the older one in each second round, so an answer that goes by
			// the age of a set is not taken for one that goes by its level.
			s.backwards = r.number%2 == 1
			return split(ctx, r, s)
		}, func(all []sharing) Answer { return judgeShares(all, twoLevels()) })
	},
}

// twoLevels has a word that both sets hold, and one of each: a set of the organization is no
// share when its group does not serve the repository.
func twoLevels() scene {
	w, o, r := word(), word(), word()
	asks := func(labels ...string) place.RunsOn { return place.RunsOn{Labels: labels} }
	return scene{
		sets: []offer{
			{told: "the set of the organization", at: place.Organization, name: word(), labels: []string{w, o}},
			{told: "the set of the repository", at: here, name: word(), labels: []string{w, r}},
		},
		jobs: []errand{
			{told: "[w]", asks: asks(w), to: []int{0, 1}},
			{told: "[self-hosted, w]", asks: asks(labels.SelfHosted, w)},
			{told: "[o], of the organization alone", asks: asks(o), to: []int{0}, proves: true},
			{told: "[r], of the repository alone", asks: asks(r), to: []int{1}, proves: true},
		},
	}
}

var groupAndLabel = Question{
	Name:  "group-and-label",
	Asks:  "A job that names a runner group and a label goes to the set of that group that holds the label, and to no other set that holds it.",
	Else:  "The pages tell workflows to name no runner group.",
	Whole: 5, Short: 1, Lanes: 1,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		var groups [2]place.Group
		for i := range groups {
			var err error
			if groups[i], err = at.Group(ctx, word(), here); err != nil {
				return Answer{}, err
			}
			if !slices.Contains(groups[i].Repositories, here) {
				return Answer{}, fmt.Errorf("a runner group that was made for %s does not serve it", here)
			}
		}
		return judged(ctx, at, rounds, lanes,
			func(ctx context.Context, r *round) (sharing, error) { return split(ctx, r, twoGroups(groups)) },
			func(all []sharing) Answer { return judgeShares(all, twoGroups(groups)) })
	},
}

func twoGroups(groups [2]place.Group) scene {
	v, w := word(), word()
	asks := func(group place.Group, label string) place.RunsOn {
		return place.RunsOn{Labels: []string{label}, Group: group.Name}
	}
	return scene{
		sets: []offer{
			{told: "{w} of the first group", at: place.Organization, name: word(), labels: []string{w}, group: groups[0]},
			{told: "{w} of the second group", at: place.Organization, name: word(), labels: []string{w}, group: groups[1]},
			{told: "{v} of the first group", at: place.Organization, name: word(), labels: []string{v}, group: groups[0]},
		},
		jobs: []errand{
			{told: "[w] of the first group", asks: asks(groups[0], w), to: []int{0}},
			{told: "[w] of the second group", asks: asks(groups[1], w), to: []int{1}},
			{told: "[v] of the first group", asks: asks(groups[0], v), to: []int{2}},
			{told: "[v] of the second group", asks: asks(groups[1], v)},
		},
	}
}
