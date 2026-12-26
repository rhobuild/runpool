// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package labels knows the words that a workflow writes in runs-on: what one
// may be, what it says of the machine, and which profiles a list of them gets.
// It is the one answer for what reads the configuration, what makes the scale
// sets and what tells an operator who gets a job.
//
// The decision is in docs/adrs/2026-12-25-a-job-asks-by-an-exact-name-or-by-labels.md.
package labels

import "slices"

// Set is a scale set, by what decides which jobs it may get.
type Set struct {
	// Profile is the one that its runners have. It is empty when the set is
	// not one of Runpool's.
	Profile string
	// Labels are all those of the set at GitHub, where the name of the profile
	// is one of them and the name of the set is not.
	Labels []string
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
// order in which they came. GitHub chooses among them, and nothing says which.
func Who(asked []string, sets []Set) []Set {
	var who []Set
	for _, s := range sets {
		if s.Holds(asked) {
			who = append(who, s)
		}
	}
	return who
}
