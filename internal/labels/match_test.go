// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"slices"
	"testing"
)

// machines are the sets of two machines at one address, and one that is not of
// Runpool.
var machines = []Set{
	{Profile: "standard-x64", Labels: []string{"standard-x64", "standard", "linux", "x64"}},
	{Profile: "large", Labels: []string{"large", "big", "linux", "x64"}},
	{Profile: "java", Labels: []string{"java", "jdk", "linux", "x64"}},
	{Profile: "java-large", Labels: []string{"java-large", "jdk", "big", "linux", "x64"}},
	{Profile: "standard-arm64", Labels: []string{"standard-arm64", "standard", "linux", "arm64"}},
	{Labels: []string{"gpu"}},
}

func profiles(sets []Set) []string {
	var names []string
	for _, s := range sets {
		names = append(names, s.Profile)
	}
	return names
}

// TestAListGetsWhoeverHoldsEveryWord: one word in common is not enough, and a
// word that nobody holds leaves the whole list with nobody.
func TestAListGetsWhoeverHoldsEveryWord(t *testing.T) {
	for _, tc := range []struct {
		asked []string
		want  []string
	}{
		{[]string{"java"}, []string{"java"}},
		{[]string{"java", "x64"}, []string{"java"}},
		{[]string{"jdk", "big"}, []string{"java-large"}},
		{[]string{"big", "jdk"}, []string{"java-large"}},
		{[]string{"jdk"}, []string{"java", "java-large"}},
		{[]string{"standard", "arm64"}, []string{"standard-arm64"}},
		{[]string{"standard"}, []string{"standard-x64", "standard-arm64"}},
		{[]string{"gpu"}, []string{""}},
		{[]string{"java", "arm64"}, nil},
		{[]string{"jdk", "cpu=6"}, nil},
		{[]string{"jav"}, nil},
	} {
		if got := profiles(Who(tc.asked, machines)); !slices.Equal(got, tc.want) {
			t.Errorf("%q gets %q; want %q", tc.asked, got, tc.want)
		}
	}
}

// TestAnEmptyListGetsNobody, since a set that holds every word of nothing would
// be any of them.
func TestAnEmptyListGetsNobody(t *testing.T) {
	for _, asked := range [][]string{nil, {}, {""}} {
		if got := Who(asked, machines); len(got) > 0 {
			t.Errorf("%q gets %q; want nobody", asked, profiles(got))
		}
	}
}

// TestCaseDoesNotMatter, neither in what a workflow asks nor in what GitHub
// gives back of a set.
func TestCaseDoesNotMatter(t *testing.T) {
	set := Set{Labels: []string{"Runpool-Standard", "ARM64", "linux"}}
	for _, asked := range [][]string{
		{"runpool-standard"},
		{"RUNPOOL-STANDARD", "arm64"},
		{"Runpool-Standard", "ARM64", "Linux"},
	} {
		if !set.Holds(asked) {
			t.Errorf("a set with %q does not get a job that asks for %q", set.Labels, asked)
		}
	}
}

// TestALabelOfTwoProfilesIsTold, with who has it. One that a single profile has
// is not, on one machine or on two.
func TestALabelOfTwoProfilesIsTold(t *testing.T) {
	sets := append([]Set{{Labels: []string{"gpu", "BIG"}}}, machines...)
	sets = append(sets, Set{Profile: "Java", Labels: []string{"Java", "tools"}}, Set{Profile: "java", Labels: []string{"java", "tools"}})
	want := []struct {
		label string
		who   []string
	}{
		{"BIG", []string{"", "large", "java-large"}},
		{"standard", []string{"standard-x64", "standard-arm64"}},
		{"linux", []string{"standard-x64", "large", "java", "java-large", "standard-arm64"}},
		{"x64", []string{"standard-x64", "large", "java", "java-large"}},
		{"jdk", []string{"java", "java-large"}},
	}
	got := Alone(sets)
	if len(got) != len(want) {
		t.Fatalf("it tells %+v; want %d labels", got, len(want))
	}
	for i, shared := range got {
		if shared.Label != want[i].label || !slices.Equal(profiles(shared.Sets), want[i].who) {
			t.Errorf("%q alone gets %q; want %q to get %q", shared.Label, profiles(shared.Sets), want[i].label, want[i].who)
		}
	}
}

// TestANameOnTwoArchitecturesIsTold: whoever writes it gets either.
func TestANameOnTwoArchitecturesIsTold(t *testing.T) {
	got := Alone([]Set{at(X64, here, "standard"), at(ARM64, there, "standard")})
	if len(got) != 1 || got[0].Label != "standard" || len(got[0].Sets) != 2 {
		t.Errorf("it tells %+v", got)
	}
}
