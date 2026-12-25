// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package tree judges what only this repository promises of its own files. The
// rules that any Go code can break are in .golangci.yml.
package tree

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	root  = "../.."
	rules = ".golangci.yml"
)

// excused is one rule taken off one place, or off the whole tree when it has
// none. A line that names two rules is two.
type excused struct{ Path, Except, Rule, Text, Source string }

// TestNoChangeAddsAnException holds the list of .golangci.yml against the one
// of the commit that the change starts from. A line whose place is gone is told
// by `go tool check code`, which knows what each line still excuses.
func TestNoChangeAddsAnException(t *testing.T) {
	start, err := startOf(root, os.Getenv("GITHUB_ACTIONS") == "true")
	if err != nil {
		t.Skipf("the commit that the change starts from is not at hand: %v", err)
	}
	before, err := fileAt(root, start, rules)
	if err != nil {
		t.Fatal(err)
	}
	now, err := os.ReadFile(root + "/" + rules)
	if err != nil {
		t.Fatal(err)
	}
	added, err := addedTo(before, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range added {
		t.Errorf("%s:%s; correct the code, since this list only loses lines", rules, one)
	}
}

// addedTo names what the second text excuses and the first does not, each with
// its line. A first text that is empty has no list yet, so nothing is added.
func addedTo(before, now []byte) (added []string, err error) {
	if len(before) == 0 {
		return nil, nil
	}
	had, err := exceptions(before)
	if err != nil {
		return nil, fmt.Errorf("the settings that the change starts from: %w", err)
	}
	has, err := exceptions(now)
	if err != nil {
		return nil, err
	}
	for one, line := range has {
		if _, ok := had[one]; !ok {
			added = append(added, fmt.Sprintf("%d: the change takes %s off %s", line, one.Rule, cmp.Or(one.Path+one.Except, "the whole tree")))
		}
	}
	slices.Sort(added)
	return added, nil
}

// exceptions reads what the settings of golangci-lint leave out, and the line of
// each. One for the whole tree is among them: a planted fault shows that a rule
// is on, and not that a line lets another fault of the same rule pass.
func exceptions(settings []byte) (map[excused]int, error) {
	type exclusions struct {
		Rules, Presets, Paths []yaml.Node
		Except                []yaml.Node `yaml:"paths-except"`
	}
	var read struct {
		Linters, Formatters struct{ Exclusions exclusions }
	}
	if err := yaml.Unmarshal(settings, &read); err != nil {
		return nil, err
	}
	found := map[excused]int{}
	for _, node := range read.Linters.Exclusions.Rules {
		var rule struct {
			Path, Text, Source string
			Except             string `yaml:"path-except"`
			Linters            []string
		}
		if err := node.Decode(&rule); err != nil {
			return nil, err
		}
		if len(rule.Linters) == 0 {
			rule.Linters = []string{"every rule"}
		}
		for _, linter := range rule.Linters {
			found[excused{rule.Path, rule.Except, linter, rule.Text, rule.Source}] = node.Line
		}
	}
	for _, node := range read.Linters.Exclusions.Presets {
		found[excused{Rule: "the preset " + node.Value}] = node.Line
	}
	for _, node := range append(read.Linters.Exclusions.Paths, read.Formatters.Exclusions.Paths...) {
		found[excused{Path: node.Value, Rule: "every rule"}] = node.Line
	}
	for _, node := range append(read.Linters.Exclusions.Except, read.Formatters.Exclusions.Except...) {
		found[excused{Except: node.Value, Rule: "every rule"}] = node.Line
	}
	return found, nil
}

func TestWhatIsAnException(t *testing.T) {
	const general = `
linters:
  exclusions:
    rules:
      - {linters: [errcheck], text: Close}
      - {path: _test\.go$, linters: [noctx]}
`
	const list = general + `      - {path: '^a/[^/]+$', linters: [errcheck]}
      - {path: '^a/[^/]+$', linters: [noctx], text: exec}
`
	for _, test := range []struct {
		name, before, now string
		want              []string
	}{
		{"nothing changes", list, list, nil},
		{"a line leaves", list, general, nil},
		{"there was no list", "", list, nil},
		{"the whole tree", general, general + "      - {linters: [unused], text: x}\n", []string{"7: the change takes unused off the whole tree"}},
		{"every test", general, general + "      - {path: _test\\.go$, linters: [errcheck]}\n", []string{"7: the change takes errcheck off _test\\.go$"}},
		{"a preset", list, list + "    presets: [legacy]\n", []string{"9: the change takes the preset legacy off the whole tree"}},
		{"another folder", list, list + "      - {path: '^b/[^/]+$', linters: [errcheck]}\n", []string{"9: the change takes errcheck off ^b/[^/]+$"}},
		{"another rule in a line that was there", general + "      - {path: a, linters: [errcheck]}\n", general + "      - {path: a, linters: [errcheck, unused]}\n",
			[]string{"7: the change takes unused off a"}},
		{"a line that excused less", list, general + "      - {path: '^a/[^/]+$', linters: [noctx]}\n", []string{"7: the change takes noctx off ^a/[^/]+$"}},
		{"every rule", list, list + "      - {path: b}\n", []string{"9: the change takes every rule off b"}},
		{"all but one folder", list, list + "      - {path-except: b, linters: [unused]}\n", []string{"9: the change takes unused off b"}},
		{"a folder that is not read", list, list + "    paths: [b]\n", []string{"9: the change takes every rule off b"}},
		{"all but the folders that are read", list, list + "    paths-except: [b]\n", []string{"9: the change takes every rule off b"}},
		{"a folder with no form", list, list + "formatters: {exclusions: {paths: [b]}}\n", []string{"9: the change takes every rule off b"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			added, err := addedTo([]byte(test.before), []byte(test.now))
			if err != nil || !slices.Equal(added, test.want) {
				t.Errorf("added %q, %v; want %q", added, err, test.want)
			}
		})
	}
	if _, err := addedTo([]byte(list), []byte("linters: [")); err == nil {
		t.Error("settings that nobody can read pass for settings that add nothing")
	}
}

func TestWhereAChangeStarts(t *testing.T) {
	origin := t.TempDir()
	git(t, origin, "init", "--quiet", "--initial-branch=main")
	first := commit(t, origin, "file", "a list")
	before := commit(t, origin, "file", "another")

	clone := t.TempDir()
	git(t, clone, "clone", "--quiet", "file://"+origin, ".")
	git(t, clone, "switch", "--quiet", "--create", "change")
	commit(t, clone, "new", "one step")
	step := commit(t, clone, "new", "two steps")
	ahead := commit(t, origin, "file", "main goes on")
	git(t, clone, "fetch", "--quiet")
	expect := func(name, dir string, onGitHub bool, want string) {
		t.Helper()
		if got, err := startOf(dir, onGitHub); err != nil || got != want {
			t.Errorf("%s starts from %q, %v; want %q", name, got, err, want)
		}
	}
	expect("a branch", clone, false, before)

	git(t, clone, "switch", "--quiet", "--detach", "origin/main")
	git(t, clone, "merge", "--quiet", "--message", "what GitHub judges", step)
	expect("a pull request", clone, true, ahead)
	expect("a commit of main", origin, true, before)

	shallow := t.TempDir()
	git(t, shallow, "clone", "--quiet", "--depth=1", "file://"+origin, ".")
	if got, err := startOf(shallow, true); err == nil {
		t.Errorf("a clone with one commit starts from %q", got)
	}
	if got, err := startOf(origin, false); err == nil { // it has no remote
		t.Errorf("a repository with no origin/main starts from %q", got)
	}

	for commit, want := range map[string]string{first: "a list", before: "another"} {
		if body, err := fileAt(origin, commit, "file"); err != nil || string(body) != want {
			t.Errorf("the file was %q, %v; want %q", body, err, want)
		}
	}
	if body, err := fileAt(origin, first, "nowhere"); err != nil || len(body) > 0 {
		t.Errorf("a file that was not there is %q, %v", body, err)
	}
	if _, err := fileAt(origin, "nothing", "file"); err == nil {
		t.Error("a commit that does not exist has no file, and nobody is told")
	}
}
