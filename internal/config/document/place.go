// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package document

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Place is where something stands in a file. Line and Column count from 1, the
// second in characters, and both are 0 when it is the whole file.
type Place struct {
	File         string
	Line, Column int
}

// String has the form that an editor and a terminal open: config.yaml:45:13.
func (p Place) String() string {
	if p.Line == 0 {
		return p.File
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// Problem is one thing that is wrong in a file. What says it with no text of the
// file, since that may be a secret in a field that is not for one.
type Problem struct {
	Place Place
	Field string // empty when it is of no field
	What  string
}

func (p Problem) String() string {
	if p.Field == "" {
		return p.Place.String() + ": " + p.What
	}
	return p.Place.String() + ": " + p.Field + ": " + p.What
}

// maxTold is how many problems an error says. It goes to the log of a program that
// starts again and again, and a file of 1 MiB can have 40,000.
const maxTold = 100

// Problems is all that is wrong in a file, in its order. It is an error that has
// one line for each, up to a hundred, and then says how many are left.
type Problems []Problem

func (p Problems) Error() string {
	var lines []string
	for _, problem := range p[:min(len(p), maxTold)] {
		lines = append(lines, problem.String())
	}
	if left := len(p) - len(lines); left > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", left))
	}
	return strings.Join(lines, "\n")
}

// Sort puts them in the order of the file. Those of one place keep theirs.
func (p Problems) Sort() {
	slices.SortStableFunc(p, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
	})
}
