// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"slices"
)

// code is what a call ends with.
type code int

const (
	holds   code = 0
	broken  code = 1 // the tree does not hold
	stopped code = 2 // it could not judge
	partial code = 3 // it judged nothing, or a part
)

// problem is one thing that is wrong, at its place in the tree.
type problem struct {
	path   string // from the root, with slashes
	line   int    // 0 when the whole file or folder is meant
	what   string // one line
	detail []string
	// compile says that a compiler told it, and so every check that compiles
	// tells the same one.
	compile bool
}

// verdict is what one check found.
type verdict struct {
	read     int    // how many of the unit it judged
	unit     string // files, packages or tests
	problems []problem
	left     []string // what it had to judge and did not
	waits    []string // what another call judges, declared as such
	err      error    // why it could not judge
}

// add takes a problem, once: a package of two builds, or one that others need,
// has it told for each.
func (v *verdict) add(problems ...problem) {
	for _, p := range problems {
		if !slices.ContainsFunc(v.problems, func(told problem) bool {
			return told.path == p.path && told.line == p.line && told.what == p.what
		}) {
			v.problems = append(v.problems, p)
		}
	}
}

// join adds what a part of a check found. A part that judged nothing says so by
// itself, since the ones beside it hide its zero.
func (v *verdict) join(what string, part verdict) {
	if part.code() == partial && len(part.left) == 0 {
		part.left = []string{what + ": there was nothing to judge"}
	}
	v.read += part.read
	v.add(part.problems...)
	v.left = append(v.left, part.left...)
	v.err = cmp.Or(v.err, part.err)
}

// code never says that a tree holds when nothing was read, but for what another
// call judges: the report then looks at the call as a whole. What is wrong
// comes before what could not be judged, and that before what was left.
func (v verdict) code() code {
	switch {
	case len(v.problems) > 0:
		return broken
	case v.err != nil:
		return stopped
	case v.read == 0 && len(v.waits) == 0 || len(v.left) > 0:
		return partial
	}
	return holds
}

// worst orders the codes by what a person has to look at first.
func worst(a, b code) code {
	order := map[code]int{holds: 0, partial: 1, stopped: 2, broken: 3}
	if order[b] > order[a] {
		return b
	}
	return a
}
