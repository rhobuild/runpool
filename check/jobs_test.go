// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A check that has the function of another judges nothing, and its line in the
// report still says that it holds.
func TestEachCheckHasAFunctionOfItsOwn(t *testing.T) {
	of := map[uintptr]string{}
	for _, c := range checks {
		at := reflect.ValueOf(c.judge).Pointer()
		if other, taken := of[at]; taken {
			t.Errorf("%s and %s are judged by one function", other, c.name)
		}
		of[at] = c.name
	}
}

// A cache is kept once for each key. So the key names the sums of each module
// that the job brings, or a new version is brought again in every run, and no
// two jobs have the same one, or the first to end leaves the other without.
func TestTheKeyOfACacheNamesWhatItsJobBrings(t *testing.T) {
	ci, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, system := range []struct{ begins, shape string }{
		{"cache-dependency-path: |", `cache-dependency-path: \|\n(?<key>(?:\s+\S*[^\s:]\n)+)\s+- name: .*\n\s+run: go tool check (?<judged>\w+)\n`},
		{"- judge: ", `- judge: (?<judged>\w+)\n\s+key: \|\n(?<key>(?:\s+\S*[^\s:]\n)+)`},
	} {
		shape, of := regexp.MustCompile(system.shape), map[string]string{}
		found := shape.FindAllStringSubmatch(string(ci), -1)
		if want := strings.Count(string(ci), system.begins); len(found) != want || want == 0 {
			t.Errorf("%d of the %d jobs with %q can be read", len(found), want, system.begins)
		}
		for _, job := range found {
			judged, key := job[shape.SubexpIndex("judged")], strings.Fields(job[shape.SubexpIndex("key")])
			a, err := read([]string{judged})
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for _, module := range a.modules() {
				want = append(want, file(module, "go.sum"))
			}
			sums := slices.DeleteFunc(slices.Clone(key), func(name string) bool { return path.Base(name) != "go.sum" })
			if !slices.Equal(sums, want) {
				t.Errorf("the key of %s has %v, and it brings %v", judged, sums, want)
			}
			if other, taken := of[strings.Join(key, " ")]; taken {
				t.Errorf("%s and %s have one key: %v", other, judged, key)
			}
			of[strings.Join(key, " ")] = judged
		}
	}
}
