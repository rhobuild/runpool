// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package document

import (
	"fmt"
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

// Problems is all that is wrong in a file, in its order. It is an error that has
// one line for each.
type Problems []Problem

func (p Problems) Error() string {
	lines := make([]string, len(p))
	for i, problem := range p {
		lines[i] = problem.String()
	}
	return strings.Join(lines, "\n")
}
