// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"encoding/base32"
	"fmt"
	"strconv"
	"strings"
)

// Name is what a scale set of Runpool is called at GitHub, which has no field
// for any of its parts. So another machine reads there whose the set is, and no
// workflow writes it.
type Name struct {
	Profile      string
	Architecture string // X64 or ARM64
	Instance     string // the 8 hexadecimal digits of the machine's store
	Number       int64  // which that store gives once, from 1
}

func (n Name) String() string {
	return fmt.Sprintf("%s.%s.%s-%d", n.Profile, n.Architecture, n.Instance, n.Number)
}

// ParseName reads the name of a scale set, and says whether it is one that
// Runpool gives. It reads from the right, since a profile may have dots and
// hyphens in its own. The capitals are those of whoever wrote the profile, and
// of the rest they say nothing.
func ParseName(name string) (Name, bool) {
	rest, digits := cutLast(name, "-")
	rest, instance := cutLast(rest, ".")
	profile, architecture := cutLast(rest, ".")
	number, err := strconv.ParseInt(digits, 10, 64)
	n := Name{Profile: profile, Architecture: Fold(architecture), Instance: Fold(instance), Number: number}
	ours := err == nil && number > 0 && ProfileFault(profile) == "" &&
		(n.Architecture == X64 || n.Architecture == ARM64) &&
		len(n.Instance) == 8 && strings.Trim(n.Instance, "0123456789abcdef") == "" &&
		Fold(n.String()) == Fold(name) // a number has no sign, and no 0 before it
	if !ours {
		return Name{}, false
	}
	return n, true
}

// cutLast parts a text at the last separator, or gives it whole as what follows.
func cutLast(s, separator string) (before, after string) {
	i := strings.LastIndex(s, separator)
	if i < 0 {
		return "", s
	}
	return s[:i], s[i+len(separator):]
}

// drawn has no letter that is read as another one or as a digit: i, l, o and u.
var drawn = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz")

// Runner is what one runner is called, from random bytes of its own. GitHub
// prints it in the log of the job, where it tells whoever wrote the workflow
// which profile the job got.
//
// It has the profile whole, and with the longest one it is shorter than the 64
// characters that GitHub publishes for the runners that it hosts. For the others it
// publishes no limit: https://docs.github.com/en/rest/actions/hosted-runners
func Runner(profile, instance string, random [5]byte) string {
	return fmt.Sprintf("%s-%.4s-%s", profile, instance, drawn.EncodeToString(random[:]))
}
