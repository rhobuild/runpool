// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package qualification

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var (
	jobResult  = regexp.MustCompile(`^\$\{\{ needs\.([a-z-]+)\.result \}\}$`)
	passedCase = regexp.MustCompile(`-case ([a-z-]+)=passed`)
)

// TestTheHermeticSuiteIsEachJobOfCI. The branch requires `hermetic evidence` and
// not each job of ci, so a job whose result it does not read may fail and the
// change lands. What it writes for a release names the jobs of Linux, the system
// of that suite.
func TestTheHermeticSuiteIsEachJobOfCI(t *testing.T) {
	const (
		asks  = "qualification-evidence"
		alone = "dependency-review" // of pull requests only, and required by its own name
		mac   = "macos"
	)
	text, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var ci struct {
		Jobs map[string]yaml.Node
	}
	if err := yaml.Unmarshal(text, &ci); err != nil {
		t.Fatal(err)
	}
	var every []string
	for name := range ci.Jobs {
		if name != asks && name != alone {
			every = append(every, name)
		}
	}
	slices.Sort(every)
	var evidence struct {
		Needs []string
		Steps []struct {
			Run string
			Env map[string]string
		}
	}
	job := ci.Jobs[asks]
	if err := job.Decode(&evidence); err != nil {
		t.Fatal(err)
	}
	var read, cases []string
	for _, step := range evidence.Steps {
		for name, value := range step.Env {
			if of := jobResult.FindStringSubmatch(value); of != nil && strings.Contains(step.Run, `"$`+name+`"`) {
				read = append(read, of[1])
			}
		}
		for _, one := range passedCase.FindAllStringSubmatch(step.Run, -1) {
			cases = append(cases, one[1])
		}
	}
	inventory, err := ExpectedCases(SuiteHermetic)
	if err != nil {
		t.Fatal(err)
	}
	linux := slices.DeleteFunc(slices.Clone(every), func(name string) bool { return name == mac })
	for _, one := range []struct {
		what      string
		got, want []string
	}{
		{"it waits for", evidence.Needs, every},
		{"it reads the result of", read, every},
		{"it writes the cases", cases, linux},
		{"the inventory has the cases", inventory, linux},
	} {
		if slices.Sort(one.got); !slices.Equal(one.got, one.want) {
			t.Errorf("%s %v, and the jobs are %v", one.what, one.got, one.want)
		}
	}
}
