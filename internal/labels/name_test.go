// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"math"
	"strings"
	"testing"
)

// TestANameIsReadBack: another machine reads whose a set is, whatever its
// profile is called.
func TestANameIsReadBack(t *testing.T) {
	for text, want := range map[string]Name{
		"runpool-standard.x64.b7f3c1d2-1":                                       {"runpool-standard", X64, "b7f3c1d2", 1},
		"runpool-standard-arm64.arm64.9c41e2aa-7":                               {"runpool-standard-arm64", ARM64, "9c41e2aa", 7},
		"a.b-1.x64.00000000-12":                                                 {"a.b-1", X64, "00000000", 12},
		"a.arm64.9c41e2aa-7.x64.b7f3c1d2-1":                                     {"a.arm64.9c41e2aa-7", X64, "b7f3c1d2", 1},
		"Ends_with-.x64.b7f3c1d2-1":                                             {"Ends_with-", X64, "b7f3c1d2", 1},
		strings.Repeat("a", MaxProfile) + ".arm64.b7f3c1d2-9223372036854775807": {strings.Repeat("a", MaxProfile), ARM64, "b7f3c1d2", math.MaxInt64},
	} {
		if got := want.String(); got != text {
			t.Errorf("the name is %s; want %s", got, text)
		}
		if got, ok := ParseName(text); !ok || got != want {
			t.Errorf("%s is read as %+v, %t; want %+v", text, got, ok, want)
		}
	}
}

// TestTheCapitalsOfANameSayNothing but in its profile, which stays as somebody
// wrote it.
func TestTheCapitalsOfANameSayNothing(t *testing.T) {
	want := Name{"Runpool-Standard", ARM64, "b7f3c1d2", 1}
	if got, ok := ParseName("Runpool-Standard.ARM64.B7F3C1D2-1"); !ok || got != want {
		t.Errorf("it is read as %+v, %t; want %+v", got, ok, want)
	}
}

// TestWhatIsNoNameOfRunpool: each of these may be the set of somebody else.
func TestWhatIsNoNameOfRunpool(t *testing.T) {
	for name, text := range map[string]string{
		"nothing":                       "",
		"a word":                        "runpool-standard",
		"no profile":                    ".x64.b7f3c1d2-1",
		"a profile that nobody has":     "two words.x64.b7f3c1d2-1",
		"a profile that is too long":    strings.Repeat("a", MaxProfile+1) + ".x64.b7f3c1d2-1",
		"no architecture":               "standard.b7f3c1d2-1",
		"Go's name of the architecture": "standard.amd64.b7f3c1d2-1",
		"another architecture":          "standard.riscv64.b7f3c1d2-1",
		"no instance":                   "standard.x64-1",
		"an instance that is short":     "standard.x64.b7f3c1d-1",
		"an instance that is long":      "standard.x64.b7f3c1d2a-1",
		"an instance of other letters":  "standard.x64.b7f3c1dg-1",
		"no number":                     "standard.x64.b7f3c1d2",
		"an empty number":               "standard.x64.b7f3c1d2-",
		"the number 0":                  "standard.x64.b7f3c1d2-0",
		"a number with a 0 before it":   "standard.x64.b7f3c1d2-01",
		"a number with a sign":          "standard.x64.b7f3c1d2-+1",
		"a number that no store has":    "standard.x64.b7f3c1d2-9223372036854775808",
		"something after the number":    "standard.x64.b7f3c1d2-1 ",
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := ParseName(text); ok || got != (Name{}) {
				t.Errorf("%q is read as %+v, %t", text, got, ok)
			}
		})
	}
}

func FuzzParseName(f *testing.F) {
	for _, seed := range []string{"a.b-1.x64.b7f3c1d2-1", "A.ARM64.B7F3C1D2-10", "a.x64.b7f3c1d2-01", "a.x64.b7f3c1d2-\u0661", "\u212a.x64.b7f3c1d2-1", "-.-", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		n, ok := ParseName(text)
		if !ok {
			return
		}
		if !strings.EqualFold(n.String(), text) {
			t.Errorf("%q is read as the name %s", text, n)
		}
		if again, ok := ParseName(n.String()); !ok || again != n {
			t.Errorf("%s is read as %+v, %t; it was %+v", n, again, ok, n)
		}
	})
}

// TestARunnerIsNamedAfterItsProfile: the log of a job has nothing else of
// Runpool that says which one it got. What was drawn is in the 32 characters
// that nobody takes for another one.
func TestARunnerIsNamedAfterItsProfile(t *testing.T) {
	for want, random := range map[string][5]byte{
		"runpool-standard-b7f3-01234567": {0x00, 0x44, 0x32, 0x14, 0xc7},
		"runpool-standard-b7f3-89abcdef": {0x42, 0x54, 0xb6, 0x35, 0xcf},
		"runpool-standard-b7f3-ghjkmnpq": {0x84, 0x65, 0x3a, 0x56, 0xd7},
		"runpool-standard-b7f3-rstvwxyz": {0xc6, 0x75, 0xbe, 0x77, 0xdf},
	} {
		if got := Runner("runpool-standard", "b7f3c1d2", random); got != want {
			t.Errorf("%v gives %s; want %s", random, got, want)
		}
	}
}

// TestTheLongestNamesFitAtGitHub, which takes 64 characters: a profile that the
// configuration accepts would have no scale set, or no runner, if one was refused.
func TestTheLongestNamesFitAtGitHub(t *testing.T) {
	profile := strings.Repeat("a", MaxProfile)
	for of, name := range map[string]string{
		"a scale set": Name{Profile: profile, Architecture: ARM64, Instance: "b7f3c1d2", Number: 99_999_999}.String(),
		"a runner":    Runner(profile, "b7f3c1d2", [5]byte{}),
	} {
		if len(name) > 64 || !strings.HasPrefix(name, profile) {
			t.Errorf("%s is called %s, of %d characters; want the whole profile, in 64 at the most", of, name, len(name))
		}
	}
}
