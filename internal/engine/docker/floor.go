// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"regexp"
	"slices"
	"strconv"
)

// Floor is the oldest version of Docker Engine that Runpool supports. An older
// one is told and never refused by its number, since a distribution may carry the
// corrections under it.
const Floor = "29.10.1"

// numbered is a version of Docker: three numbers, and the letters of a candidate.
// What a distribution adds has a plus sign, or begins with a number of its own.
var numbered = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(-[A-Za-z])?`)

// Supports says whether a version is the floor or a later one. A candidate comes
// before its release, and a version that nobody can read is not supported.
func Supports(version string) bool {
	found, candidate := numbers(version)
	floor, _ := numbers(Floor)
	order := slices.Compare(found, floor)
	return order > 0 || order == 0 && !candidate
}

// numbers reads a version, and gives none for a text that is not one.
func numbers(version string) (three []int, candidate bool) {
	parts := numbered.FindStringSubmatch(version)
	if parts == nil {
		return nil, false
	}
	for _, part := range parts[1:4] {
		number, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		three = append(three, number)
	}
	return three, parts[4] != ""
}
