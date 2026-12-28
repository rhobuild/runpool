// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package labels knows the words that a workflow writes in runs-on: what one
// may be, what it says of the machine, and which profiles a list of them gets.
// It also gives a scale set the name in which another machine reads its profile.
// It is the one answer for what reads the configuration, what makes the scale
// sets and what tells an operator who gets a job.
//
// The decision is in docs/adr/2026-12-25-a-job-asks-by-an-exact-name-or-by-labels.md.
package labels

import "slices"

// Set is a scale set, by what decides which jobs it may get and whose it is.
type Set struct {
	// Name is the one at GitHub, which no other set of its runner group has.
	// Group is GitHub's number of that group.
	Name  string
	Group int
	// Profile is the one that its runners have, on a machine of this
	// Architecture that is this Instance. The three are empty when the set is
	// not one of Runpool's.
	Profile, Architecture, Instance string
	// Labels are all those of the set at GitHub, where the name of the profile
	// is one of them and the name of the set is not.
	Labels []string
}

// SetOf is a scale set as anybody at its address sees it.
func SetOf(name string, group int, labels []string) Set {
	n, _ := ParseName(name)
	return Set{Name: name, Group: group, Profile: n.Profile, Architecture: n.Architecture, Instance: n.Instance, Labels: labels}
}

// Holds reports whether a job that asks for these labels may go to the set,
// which has to hold every one, in any order and case.
//
// A list with nothing in it gets nobody. A job that names a runner group and no
// label may go to any set of that group, and that is not asked here.
func (s Set) Holds(asked []string) bool {
	for _, word := range asked {
		if !slices.ContainsFunc(s.Labels, func(label string) bool { return Fold(label) == Fold(word) }) {
			return false
		}
	}
	return len(asked) > 0
}

// Who gives the sets that may get a job that asks for these labels, in the
// order in which they came. GitHub chooses among them, and documents no order: it
// was seen to take a set of the repository before one of the organization, as
// internal/githubactions/simulator/marks.go says.
func Who(asked []string, sets []Set) []Set {
	var who []Set
	for _, s := range sets {
		if s.Holds(asked) {
			who = append(who, s)
		}
	}
	return who
}

// Shared is a label that alone gets more than one profile, with the sets that
// hold it.
type Shared struct {
	Label string
	Sets  []Set
}

// Alone gives each label that more than one profile has, among the sets of one
// address. A job that writes it with no other word gets any of them, which may
// be what the operator wants. A profile that two machines have is one, and what
// is not of Runpool counts as another.
func Alone(sets []Set) []Shared {
	var shared []Shared
	told := map[string]bool{}
	for _, s := range sets {
		for _, label := range s.Labels {
			word := Fold(label)
			if told[word] {
				continue
			}
			told[word] = true
			who := Who([]string{label}, sets)
			if slices.ContainsFunc(who, func(other Set) bool {
				return Fold(other.Profile) != Fold(who[0].Profile) || other.Architecture != who[0].Architecture
			}) {
				shared = append(shared, Shared{label, who})
			}
		}
	}
	return shared
}
