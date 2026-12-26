// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// at is a set of the machine of an instance, with the name of its profile among
// its labels.
func at(architecture, instance, profile string, others ...string) Set {
	return SetOf(Name{profile, architecture, instance, 1}.String(), 1, append([]string{profile}, others...))
}

const here, there = "b7f3c1d2", "9c41e2aa"

func TestASetSaysWhoseItIs(t *testing.T) {
	for name, want := range map[string]Set{
		"large.arm64.9c41e2aa-3": {Profile: "large", Architecture: ARM64, Instance: there},
		"large":                  {},
	} {
		got := SetOf(name, 7, []string{"big"})
		if got.Name != name || got.Group != 7 || !slices.Equal(got.Labels, []string{"big"}) {
			t.Errorf("%s is given as %+v", name, got)
		}
		if got.Profile != want.Profile || got.Architecture != want.Architecture || got.Instance != want.Instance {
			t.Errorf("%s is of %q, %q, %q", name, got.Profile, got.Architecture, got.Instance)
		}
	}
}

// TestANameThatAnotherSetHasIsTold: each way in which the name of a profile gets
// two, as each of the two machines finds it.
func TestANameThatAnotherSetHasIsTold(t *testing.T) {
	for name, tc := range map[string]struct {
		mine, other Set
		word        string
		kinds       [2]Kind
	}{
		"another architecture": {at(ARM64, here, "Standard"), at(X64, there, "standard"),
			"standard", [2]Kind{OtherArchitecture, OtherArchitecture}},
		"a name that is a label there": {at(X64, here, "large"), at(X64, there, "java", "Large"),
			"large", [2]Kind{NameIsTheirLabel, LabelIsTheirName}},
		"a set that is not of Runpool": {at(X64, here, "large"), SetOf("large", 1, []string{"large"}),
			"large", [2]Kind{NameIsTheirLabel, LabelIsTheirName}},
	} {
		t.Run(name, func(t *testing.T) {
			for i, side := range [][2]Set{{tc.mine, tc.other}, {tc.other, tc.mine}} {
				got := Clashes(side[0], []Set{at(X64, there, "nobody-asks"), side[1]})
				if len(got) != 1 || got[0].Kind != tc.kinds[i] || !strings.EqualFold(got[0].Word, tc.word) || got[0].With.Name != side[1].Name {
					t.Errorf("%s finds %+v; want %s, by %q", side[0].Name, got, tc.kinds[i], tc.word)
				}
			}
		})
	}
}

// TestBothNamesMayClash, and the operator has to change both.
func TestBothNamesMayClash(t *testing.T) {
	got := Clashes(at(X64, here, "large", "java"), []Set{at(X64, there, "java", "large")})
	if len(got) != 2 || got[0].Word != "large" || got[1].Word != "java" {
		t.Errorf("it finds %+v; want one of each name", got)
	}
}

func TestOneLabelOnTwoArchitecturesIsNoClash(t *testing.T) {
	mine := at(X64, here, "standard-x64", "standard", "linux")
	if got := Clashes(mine, []Set{at(ARM64, there, "standard-arm64", "standard", "linux")}); len(got) > 0 {
		t.Errorf("a matrix over both cannot be written: %+v", got)
	}
}

func TestTwoMachinesMayHaveOneProfile(t *testing.T) {
	if got := Clashes(at(X64, here, "standard", "linux"), []Set{at(X64, there, "Standard", "fast")}); len(got) > 0 {
		t.Errorf("a second machine cannot share the jobs of the first: %+v", got)
	}
}

// TestAnInstanceDoesNotClashWithItself: a label became the name of a profile,
// and the set that had it still serves. An instance that has no store yet knows
// none of its own, and that makes no other set its own.
func TestAnInstanceDoesNotClashWithItself(t *testing.T) {
	if got := Clashes(at(X64, here, "large"), []Set{at(X64, here, "big", "large")}); len(got) > 0 {
		t.Errorf("a label cannot move: %+v", got)
	}
	unmade := Set{Profile: "large", Architecture: X64, Labels: []string{"large"}}
	if got := Clashes(unmade, []Set{SetOf("large", 1, []string{"large"})}); len(got) != 1 {
		t.Errorf("before the first start it finds %+v; want the set that is not of Runpool", got)
	}
}

// TestEachSetOfAnAddressIsJudged, also after one that is no clash: the former set
// of a word, and a second machine with the profile.
func TestEachSetOfAnAddressIsJudged(t *testing.T) {
	others := []Set{
		at(X64, here, "big", "large"), at(X64, there, "large"),
		at(X64, "5d0a77e3", "java", "large"), at(ARM64, "e19b4c06", "large"),
	}
	got := Clashes(at(X64, here, "large"), others)
	if len(got) != 2 || got[0].With.Name != others[2].Name || got[1].With.Name != others[3].Name {
		t.Errorf("it finds %+v; want the last two", got)
	}
}

// drawFile gives the sets of a machine as a configuration may have them: no name
// is there twice, and none is a label.
func drawFile(draw *rand.Rand, instance string) []Set {
	words := []string{"standard", "large", "java", "fast", "linux", "x64"}
	draw.Shuffle(len(words), func(i, j int) { words[i], words[j] = words[j], words[i] })
	architecture := []string{X64, ARM64}[draw.IntN(2)]
	profiles, others := words[:1+draw.IntN(2)], words[3:]
	var sets []Set
	for _, profile := range profiles {
		held := slices.DeleteFunc(slices.Clone(others), func(string) bool { return draw.IntN(3) > 0 })
		if draw.IntN(2) == 0 {
			profile = strings.ToUpper(profile)
		}
		sets = append(sets, at(architecture, instance, profile, held...))
	}
	return sets
}

// different reports whether some of the sets differ in their profile or in
// their architecture.
func different(sets []Set) bool {
	return slices.ContainsFunc(sets, func(s Set) bool {
		return !strings.EqualFold(s.Profile, sets[0].Profile) || s.Architecture != sets[0].Architecture
	})
}

// TestNoListWithAProfilesNameGetsTwoProfiles, on one machine or among those of
// an address where nothing clashes. And what clashes is a name that alone gets
// two, so nobody is closed for less.
func TestNoListWithAProfilesNameGetsTwoProfiles(t *testing.T) {
	draw := rand.New(rand.NewPCG(0x6c6162656c73, 0x636c617368))
	quiet, loud := 0, 0
	for range 20_000 {
		first, all := drawFile(draw, here), drawFile(draw, there)
		if draw.IntN(4) == 0 {
			all = append(all, SetOf("of-somebody", 1, []string{"gpu", []string{"standard", "linux"}[draw.IntN(2)]}))
		}
		for _, mine := range first {
			clashes := false
			for _, other := range all {
				two := []Set{mine, other}
				want := different(Who([]string{mine.Profile}, two)) || other.Profile != "" && different(Who([]string{other.Profile}, two))
				got := len(Clashes(mine, []Set{other})) > 0
				if got != want {
					t.Fatalf("of %+v and %+v it says that they clash: %t; want %t", mine, other, got, want)
				}
				clashes = clashes || got
			}
			list := []string{strings.ToLower(mine.Profile), mine.Labels[draw.IntN(len(mine.Labels))]}
			if who := Who(list, first); len(who) != 1 {
				t.Fatalf("on one machine %q gets %+v", list, who)
			}
			if clashes {
				loud++
				continue
			}
			quiet++
			if who := Who(list, append(slices.Clone(first), all...)); different(who) {
				t.Fatalf("%q gets %+v, and nothing clashes", list, who)
			}
		}
	}
	if quiet < 1000 || loud < 1000 {
		t.Errorf("%d sets clash and %d do not; want many of both", loud, quiet)
	}
}
