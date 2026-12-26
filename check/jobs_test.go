// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

// gate gives the jobs of the workflow that each change passes.
func gate(t *testing.T) map[string]workflow.Job {
	t.Helper()
	read, err := workflow.Read("..")
	if err != nil {
		t.Fatal(err)
	}
	return read["ci.yml"].Jobs
}

const command = "go tool check "

// judged gives what a step asks the command for, and each is true when every leg
// of the matrix asks for its own.
func judged(step workflow.Step) (name string, each, ok bool) {
	name, ok = strings.CutPrefix(strings.TrimSpace(step.Run)+" ", command)
	name = strings.TrimSpace(name)
	return name, name == `"$JUDGE"` && step.Env["JUDGE"] == "${{ matrix.judge }}", ok
}

// asks gives what each leg of a job judges.
func asks(job workflow.Job) (names []string) {
	for _, one := range job.Strategy.Matrix.Include {
		name, _ := one["judge"].(string)
		names = append(names, name)
	}
	return names
}

// What hung is named only while each limit is under the next: the one of a test
// with its fault, the one of a package, the one of the call and the one of the job.
func TestEachLimitIsUnderTheNext(t *testing.T) {
	limit := func(call string) time.Duration {
		ask, err := read(strings.Fields(call))
		if err != nil {
			t.Error(err)
		}
		return ask.limit()
	}
	if anywhere.each >= anywhere.whole || anywhere.whole >= limit(tests) {
		t.Errorf("a fault has %s, a package %s and the call %s", anywhere.each, anywhere.whole, limit(tests))
	}
	calls := 0
	for id, job := range gate(t) {
		for _, step := range job.Steps {
			name, each, ok := judged(step)
			if !ok {
				continue
			}
			names := []string{name}
			if each {
				names = asks(job)
			}
			for _, name := range names {
				calls++
				if of := time.Duration(job.Minutes) * time.Minute; limit(name) >= of {
					t.Errorf("the call of %q has %s and its job %s has %s", name, limit(name), id, of)
				}
			}
		}
	}
	if calls == 0 {
		t.Error("no job gives this command, so this proves nothing")
	}
}

// A group has a machine of its own, so a new one is judged nowhere until a job
// names it. The checks of macOS are what a contributor runs there.
func TestEachGroupHasAJob(t *testing.T) {
	var linux, macos []string
	for _, job := range gate(t) {
		for _, step := range job.Steps {
			name, each, ok := judged(step)
			switch {
			case !ok:
			case each:
				macos = append(macos, asks(job)...)
			default:
				linux = append(linux, name)
			}
		}
	}
	var groups, alone []string
	for _, c := range checks {
		if c.group == "" {
			alone = append(alone, c.name)
		} else if !slices.Contains(groups, c.group) {
			groups = append(groups, c.group)
		}
	}
	slices.Sort(macos)
	slices.Sort(groups)
	if !slices.Equal(macos, groups) {
		t.Errorf("macOS judges %v, and the groups are %v", macos, groups)
	}
	every := append(alone, groups...)
	slices.Sort(linux)
	slices.Sort(every)
	if !slices.Equal(linux, every) {
		t.Errorf("Linux judges %v, and there are %v", linux, every)
	}
}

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

// keys gives the files that the key of a cache names, for what each job of a
// system judges.
func keys(t *testing.T) (linux, macos map[string][]string) {
	t.Helper()
	linux, macos = map[string][]string{}, map[string][]string{}
	for _, job := range gate(t) {
		key := ""
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "actions/setup-go@") {
				key = step.With["cache-dependency-path"]
			}
			name, each, ok := judged(step)
			if ok && !each {
				linux[name] = strings.Fields(key)
			} else if ok && key == "${{ matrix.key }}" {
				for _, one := range job.Strategy.Matrix.Include {
					judge, _ := one["judge"].(string)
					files, _ := one["key"].(string)
					macos[judge] = strings.Fields(files)
				}
			}
		}
	}
	return linux, macos
}

// A cache is kept once for each key. So the key names the sums of each module
// that the job brings, or a new version is brought again in every run, and no
// two jobs have the same one, or the first to end leaves the other without.
func TestTheKeyOfACacheNamesWhatItsJobBrings(t *testing.T) {
	linux, macos := keys(t)
	for system, jobs := range map[string]map[string][]string{"Linux": linux, "macOS": macos} {
		if len(jobs) == 0 {
			t.Errorf("no job of %s has a key, so this proves nothing", system)
		}
		of := map[string]string{}
		for judged, key := range jobs {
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
				t.Errorf("%s: the key of %s has %v, and it brings %v", system, judged, sums, want)
			}
			if other, taken := of[strings.Join(key, " ")]; taken {
				t.Errorf("%s: %s and %s have one key: %v", system, other, judged, key)
			}
			of[strings.Join(key, " ")] = judged
		}
	}
}
