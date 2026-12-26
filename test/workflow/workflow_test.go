// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEachFormOfAValueReadsTheSame(t *testing.T) {
	for name, on := range map[string]string{
		"keys":    "on:\n  push:\n  merge_group:\n",
		"a list":  "on: [push, merge_group]\n",
		"aliases": "x: &nothing\non:\n  push: *nothing\n  merge_group: # none\n",
	} {
		one, err := Parse([]byte(on + "jobs:\n  a: {needs: b}\n  b: {needs: [a]}\n"))
		if got := slices.Sorted(maps.Keys(one.On)); err != nil || !slices.Equal(got, []string{"merge_group", "push"}) {
			t.Errorf("%s: it starts on %v, %v", name, got, err)
		}
		if a, b := one.Jobs["a"].Needs, one.Jobs["b"].Needs; !slices.Equal(a, Names{"b"}) || !slices.Equal(b, Names{"a"}) {
			t.Errorf("%s: the needs are %v and %v", name, a, b)
		}
	}
	if one, err := Parse([]byte("on: push\npermissions: write-all\n")); err != nil || len(one.On) != 1 || !one.Permissions.Writes("issues") {
		t.Errorf("one word reads as %+v, %v", one, err)
	}
}

func TestWhatIsRead(t *testing.T) {
	one, err := Parse([]byte(`
on:
  push: {branches: main, paths: [a]}
  schedule: [{cron: 1 1 * * 1}]
permissions: {contents: read}
jobs:
  a:
    timeout-minutes: 5
    continue-on-error: false
    steps: &steps
      - {name: one, run: echo a, continue-on-error: true, with: {depth: 2, keep: false}}
  b:
    steps: *steps
`))
	if err != nil {
		t.Fatal(err)
	}
	push := one.On["push"]
	if !slices.Equal(push.Keys, []string{"branches", "paths"}) || !slices.Equal(push.Branches, Names{"main"}) || len(one.On["schedule"].Keys) != 0 {
		t.Errorf("the events are %+v", one.On)
	}
	if p := one.Permissions; !p.Declared() || p.Writes("contents") || one.Jobs["a"].Permissions.Declared() {
		t.Errorf("the permissions are %+v", p)
	}
	if a := one.Jobs["a"]; a.Minutes != 5 || a.Proceeds != false || one.Jobs["b"].Proceeds != nil {
		t.Errorf("the job is %+v", a)
	}
	for id, job := range one.Jobs {
		if s := job.Steps[0]; s.Run != "echo a" || s.Proceeds != true || s.With["depth"] != "2" || s.With["keep"] != "false" {
			t.Errorf("the step of %s is %+v", id, s)
		}
	}
	if _, ok := one.Whole["jobs"].(map[string]any); !ok {
		t.Errorf("the whole is %v", one.Whole)
	}
}

func TestARepositoryIsReadWhole(t *testing.T) {
	root := t.TempDir()
	if _, err := Read(root); err == nil {
		t.Error("a repository with no folder of workflows was read")
	}
	folder := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "no workflow")
	if _, err := Read(root); err == nil {
		t.Error("a repository with no workflow was read")
	}
	write("a.yml", "name: a\n")
	write("b.yaml", "name: b\n")
	if read, err := Read(root); err != nil || len(read) != 2 || read["a.yml"].Name != "a" || read["b.yaml"].Name != "b" {
		t.Errorf("read %+v, %v", read, err)
	}
	write("c.yml", "jobs: [\n")
	if _, err := Read(root); err == nil || !strings.HasPrefix(err.Error(), "c.yml: ") {
		t.Errorf("a file that nobody can read gives %v", err)
	}
}
