// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"slices"
	"testing"
)

func profiles(sets []Set) []string {
	var names []string
	for _, s := range sets {
		names = append(names, s.Profile)
	}
	return names
}

// TestAListGetsWhoeverHoldsEveryWord, whatever its order and its capitals. One word in common is not
// enough, and an empty list gets nobody: a set that holds every word of nothing would be any of them.
func TestAListGetsWhoeverHoldsEveryWord(t *testing.T) {
	sets := []Set{
		{Profile: "java", Labels: []string{"java", "jdk", "X64"}},
		{Profile: "java-large", Labels: []string{"java-large", "jdk", "big", "X64"}},
	}
	for _, tc := range []struct{ asked, want []string }{
		{[]string{"JAVA", "x64"}, []string{"java"}},
		{[]string{"big", "jdk"}, []string{"java-large"}},
		{[]string{"jdk"}, []string{"java", "java-large"}},
		{[]string{"jdk", "arm64"}, nil},
		{[]string{"jav"}, nil},
		{nil, nil},
	} {
		if got := profiles(Who(tc.asked, sets)); !slices.Equal(got, tc.want) {
			t.Errorf("%q gets %q, want %q", tc.asked, got, tc.want)
		}
	}
}

// TestALabelOfTwoProfilesIsTold once, with who has it. One that a single profile has is not, on one
// machine or on two.
func TestALabelOfTwoProfilesIsTold(t *testing.T) {
	got := Alone([]Set{
		at(X64, here, "java", "JDK", "tools"), at(X64, there, "Java", "tools"), at(X64, here, "large", "jdk"),
		at(X64, here, "small"), at(ARM64, there, "small"),
		{Labels: []string{"large"}},
	})
	want := []Shared{{"JDK", []Set{{Profile: "java"}, {Profile: "large"}}}, {"large", []Set{{Profile: "large"}, {}}}, {"small", []Set{{Profile: "small"}, {Profile: "small"}}}}
	if !slices.EqualFunc(got, want, func(got, want Shared) bool {
		return got.Label == want.Label && slices.Equal(profiles(got.Sets), profiles(want.Sets))
	}) {
		t.Errorf("it tells %+v, want %+v", got, want)
	}
}
