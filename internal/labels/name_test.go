// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"strings"
	"testing"
)

// TestANameIsReadBack: another machine reads whose a set is, whatever its profile is called.
func TestANameIsReadBack(t *testing.T) {
	for text, want := range map[string]Name{
		"runpool-standard.x64.b7f3c1d2-1":    {"runpool-standard", X64, "b7f3c1d2", 1},
		"a.arm64.9c41e2aa-7.x64.b7f3c1d2-10": {"a.arm64.9c41e2aa-7", X64, "b7f3c1d2", 10},
	} {
		if got := want.String(); got != text {
			t.Errorf("the name is %s, want %s", got, text)
		}
		if got, ok := ParseName(text); !ok || got != want {
			t.Errorf("%s is read as %+v, %t", text, got, ok)
		}
	}
	if got, ok := ParseName("Runpool-Standard.ARM64.B7F3C1D2-1"); !ok || got != (Name{"Runpool-Standard", ARM64, "b7f3c1d2", 1}) {
		t.Errorf("one with other capitals is read as %+v, %t", got, ok)
	}
}

// TestWhatIsNoNameOfRunpool may be the set of somebody else.
func TestWhatIsNoNameOfRunpool(t *testing.T) {
	for _, text := range []string{
		"", "runpool-standard", "two words.x64.b7f3c1d2-1", "standard.b7f3c1d2-1", "standard.riscv64.b7f3c1d2-1",
		"standard.x64.b7f3c1d-1", "standard.x64.b7f3c1dg-1",
		"standard.x64.b7f3c1d2-", "standard.x64.b7f3c1d2-0", "standard.x64.b7f3c1d2-01",
	} {
		if got, ok := ParseName(text); ok || got != (Name{}) {
			t.Errorf("%q is read as %+v, %t", text, got, ok)
		}
	}
}

// TestARunnerIsNamedAfterItsProfile: the log of a job has nothing else of Runpool that says which one
// it got.
func TestARunnerIsNamedAfterItsProfile(t *testing.T) {
	if got := Runner("runpool-standard", "b7f3c1d2", [5]byte{0xc6, 0x75, 0xbe, 0x77, 0xdf}); got != "runpool-standard-b7f3-rstvwxyz" {
		t.Errorf("it is called %s", got)
	}
}

// TestTheLongestNamesFitAtGitHub, which takes 64 characters: a profile that the configuration accepts
// would have no scale set, or no runner, if one was refused.
func TestTheLongestNamesFitAtGitHub(t *testing.T) {
	profile := strings.Repeat("a", MaxProfile)
	for _, name := range []string{Name{profile, ARM64, "b7f3c1d2", 99_999_999}.String(), Runner(profile, "b7f3c1d2", [5]byte{})} {
		if len(name) > 64 {
			t.Errorf("%s has %d characters", name, len(name))
		}
	}
}
