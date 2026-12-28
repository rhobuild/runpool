// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package doctor

import "strings"

// minimumEngineMajor is the first version of Docker Engine with the isolated
// mode of a bridge, which the restricted profile needs. An older one is refused.
const minimumEngineMajor = 28

// majorVersion reads the first number of a version, and gives 0 for a text that
// does not begin with one.
func majorVersion(v string) int {
	major, _, _ := strings.Cut(v, ".")
	n := 0
	for _, r := range major {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
