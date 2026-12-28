// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"slices"
	"testing"
)

const here, there = "b7f3c1d2", "9c41e2aa"

// at is a set of the machine of an instance, with the name of its profile among its labels.
func at(architecture, instance, profile string, others ...string) Set {
	return SetOf(Name{profile, architecture, instance, 1}.String(), 1, append([]string{profile}, others...))
}

// TestANameThatAnotherSetHasIsTold: a job that asks for a profile by its name would get the runners of
// another one. What two machines may share is no clash.
func TestANameThatAnotherSetHasIsTold(t *testing.T) {
	for name, tc := range map[string]struct {
		mine   Set
		others []Set
		want   []Clash // whose set is the last of the others
	}{
		"its name on another architecture": {at(ARM64, here, "Standard"), []Set{at(X64, there, "standard")}, []Clash{{Word: "Standard", Kind: OtherArchitecture}}},
		"its name is a label there":        {at(X64, here, "large"), []Set{at(X64, there, "java", "Large")}, []Clash{{Word: "large", Kind: NameIsTheirLabel}}},
		"its label is a name there":        {at(X64, here, "java", "Large"), []Set{at(X64, there, "large")}, []Clash{{Word: "large", Kind: LabelIsTheirName}}},
		"both": {at(X64, here, "large", "java"), []Set{at(X64, there, "java", "large")},
			[]Clash{{Word: "large", Kind: NameIsTheirLabel}, {Word: "java", Kind: LabelIsTheirName}}},
		"a set that is not of Runpool, before this machine has a store": {Set{Profile: "large", Architecture: X64, Labels: []string{"large"}},
			[]Set{SetOf("large", 1, []string{"large"})}, []Clash{{Word: "large", Kind: NameIsTheirLabel}}},
		"after others that are no clash": {at(X64, here, "large"),
			[]Set{at(X64, here, "big", "large"), at(X64, there, "large"), at(X64, "5d0a77e3", "java", "large")}, []Clash{{Word: "large", Kind: NameIsTheirLabel}}},
		"one label on two architectures":  {at(X64, here, "standard-x64", "standard"), []Set{at(ARM64, there, "standard-arm64", "standard")}, nil},
		"a second machine with a profile": {at(X64, here, "standard"), []Set{at(X64, there, "Standard", "fast")}, nil},
		"the former set of a word":        {at(X64, here, "large"), []Set{at(X64, here, "big", "large")}, nil},
	} {
		got := Clashes(tc.mine, tc.others)
		if !slices.EqualFunc(got, tc.want, func(got, want Clash) bool {
			return got.Word == want.Word && got.Kind == want.Kind && got.With.Name == tc.others[len(tc.others)-1].Name
		}) {
			t.Errorf("%s: it finds %+v, want %+v", name, got, tc.want)
		}
	}
}
