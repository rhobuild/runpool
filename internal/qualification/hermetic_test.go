// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package qualification

import (
	"regexp"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

var passedCase = regexp.MustCompile(`-case ([a-z-]+)=passed`)

// TestTheHermeticSuiteIsEachJobOfCI. The hermetic suite of a release is each job
// of ci but those that others names, and its cases are those of Linux, the
// system of that suite. A new job is one of them until it is named here. That
// a job which always runs reads how each one ended is what test/tree holds.
func TestTheHermeticSuiteIsEachJobOfCI(t *testing.T) {
	const (
		asks = "qualification-evidence"
		mac  = "macos"
	)
	others := []string{
		asks, "ci-gate",
		"dependency-review", // of pull requests alone
		"iptables",          // of the next image, which no release has yet
		"engine",            // of the engine of each machine, which no suite runs on yet
		// The live Docker contracts: a release has them from the machine that it names.
		"daemon", "capsule", "lifecycle", "sqlite",
	}
	read, err := workflow.Read("../..")
	if err != nil {
		t.Fatal(err)
	}
	jobs := read["ci.yml"].Jobs
	var every, cases []string
	for name := range jobs {
		if !slices.Contains(others, name) {
			every = append(every, name)
		}
	}
	for _, name := range others {
		if _, ok := jobs[name]; !ok {
			t.Errorf("ci has no job %s, and it is named here", name)
		}
	}
	if got := jobs[asks].If; got != "always()" {
		t.Errorf("the job %s has the condition %q, so it is skipped when a job fails, and GitHub takes that for a pass", asks, got)
	}
	for _, step := range jobs[asks].Steps {
		for _, one := range passedCase.FindAllStringSubmatch(step.Run, -1) {
			cases = append(cases, one[1])
		}
	}
	inventory, err := ExpectedCases(SuiteHermetic)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(every)
	linux := slices.DeleteFunc(slices.Clone(every), func(name string) bool { return name == mac })
	for _, one := range []struct {
		what      string
		got, want []string
	}{
		{"it waits for", jobs[asks].Needs, every},
		{"it writes the cases", cases, linux},
		{"the inventory has the cases", inventory, linux},
	} {
		if slices.Sort(one.got); !slices.Equal(one.got, one.want) {
			t.Errorf("%s %v, and the jobs are %v", one.what, one.got, one.want)
		}
	}
}
