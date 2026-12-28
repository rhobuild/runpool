// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import "slices"

// reasons are those of one trouble that were logged. It may come back at each try for days, by
// turns for one reason and for another, and the log may be on the disk that is full.
type reasons []string

// mostReasons is how many of one trouble are logged. One with a number in it that is another at
// each try would have no end.
const mostReasons = 10

// news says whether a reason is to be logged, which it is once.
func (r *reasons) news(why error) bool {
	if len(*r) == mostReasons || slices.Contains(*r, why.Error()) {
		return false
	}
	*r = append(*r, why.Error())
	return true
}
