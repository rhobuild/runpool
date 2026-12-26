// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/check/cell"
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

var (
	// ofTheLeg is what a call takes from the environment of its step.
	ofTheLeg = regexp.MustCompile(`"\$([A-Z]+)"`)
	// ofTheCaller is a flag that takes what the workflow is called with.
	ofTheCaller = regexp.MustCompile(` -([a-z]+) "\$([A-Z]+)"`)
)

// calls gives what a step asks the command for in the run of a change: once, or once
// for each leg of the matrix when it takes a word from there.
func calls(job workflow.Job, step workflow.Step) []string { return callsWith(job, step, nil) }

// callsWith gives the same for a run that another workflow called with some inputs.
// The flag of one that is empty is left out, which says the same.
func callsWith(job workflow.Job, step workflow.Step, inputs map[string]string) (all []string) {
	call, ok := strings.CutPrefix(strings.TrimSpace(step.Run)+" ", command)
	if !ok {
		return nil
	}
	call = ofTheCaller.ReplaceAllStringFunc(strings.TrimSpace(call), func(flag string) string {
		word := ofTheCaller.FindStringSubmatch(flag)
		input, called := strings.CutPrefix(step.Env[word[2]], "${{ inputs.")
		if value := inputs[strings.TrimSuffix(input, " }}")]; called && value != "" {
			return " -" + word[1] + " " + value
		} else if called {
			return ""
		}
		return flag
	})
	word := ofTheLeg.FindStringSubmatch(call)
	if word == nil {
		return []string{call}
	}
	for _, leg := range job.Strategy.Matrix.Include {
		for column, value := range leg {
			if step.Env[word[1]] == "${{ matrix."+column+" }}" {
				all = append(all, strings.Replace(call, word[0], fmt.Sprint(value), 1))
			}
		}
	}
	return all
}

// What hung is named only while each limit is under the next: the one of a test
// with its fault, the one of a package, the one of the call and the one of the job,
// which has the installation of an engine in it too.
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
	if each, whole := besideDocker.each, besideDocker.whole; each >= whole || whole >= dockerLimit {
		t.Errorf("beside Docker a fault has %s, a suite %s and the call %s", each, whole, dockerLimit)
	}
	made := 0
	for id, job := range gate(t) {
		before := time.Duration(0) // what a step before the call may take
		for _, step := range job.Steps {
			if strings.HasSuffix(strings.TrimSpace(step.Run), `/install" "$CELL"`) {
				before = cell.InstallLimit
			}
			for _, call := range calls(job, step) {
				made++
				if of := time.Duration(job.Minutes) * time.Minute; before+limit(call) >= of {
					t.Errorf("the call of %q may end after %s and its job %s has %s", call, before+limit(call), id, of)
				}
			}
		}
	}
	if made == 0 {
		t.Error("no job gives this command, so this proves nothing")
	}
}

// A group has a machine of its own, so a new one is judged nowhere until a job
// names it. The checks of macOS are what a contributor runs there, and GitHub has
// no Docker on it.
func TestEachGroupHasAJob(t *testing.T) {
	var linux, macos []string
	for _, job := range gate(t) {
		for _, step := range job.Steps {
			for _, call := range calls(job, step) {
				name, _, _ := strings.Cut(call, " ")
				if on, _ := job.Machine.(string); strings.HasPrefix(on, "macos-") {
					macos = append(macos, name)
				} else if name != docker || !slices.Contains(linux, name) { // each machine with Docker has its own
					linux = append(linux, name)
				}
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
	if want := slices.DeleteFunc(slices.Clone(groups), func(name string) bool { return name == docker }); !slices.Equal(macos, want) {
		t.Errorf("macOS judges %v, and the groups that it can judge are %v", macos, want)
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
// system judges. The legs of one job have one key, or each one its own.
func keys(t *testing.T) (linux, macos map[string][]string) {
	t.Helper()
	linux, macos = map[string][]string{}, map[string][]string{}
	for _, job := range gate(t) {
		key := ""
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "actions/setup-go@") {
				key = step.With["cache-dependency-path"]
			}
			made := calls(job, step)
			if len(made) > 0 && key != "${{ matrix.key }}" {
				linux[made[0]] = strings.Fields(key)
				continue
			}
			for i, call := range made {
				files, _ := job.Strategy.Matrix.Include[i]["key"].(string)
				macos[call] = strings.Fields(files)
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
			a, err := read(strings.Fields(judged))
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

// TestEachMachineJudgesTheImagesOfARelease: a flag that takes another input, or an
// input that no flag takes, would prove other images than the ones that are published.
func TestEachMachineJudgesTheImagesOfARelease(t *testing.T) {
	job, of, machines := gate(t)["docker"], ready, []cell.Cell{}
	of.Commit = "" // the tree says it
	for _, step := range job.Steps {
		for _, call := range callsWith(job, step, map[string]string{"controller": of.Controller, "capsule": of.Capsule, "version": of.Version}) {
			ask, err := read(strings.Fields(call))
			if err != nil || ask.release != of {
				t.Errorf("%s judges %+v: %v", call, ask.release, err)
			}
			machines = append(machines, ask.machine)
		}
	}
	if !slices.Equal(machines, cell.All) {
		t.Errorf("a release is judged on %v, and the machines are %v", machines, cell.All)
	}
	if !slices.ContainsFunc(job.Steps, func(step workflow.Step) bool {
		return step.With["path"] == "dist/"+cell.ProofFile && step.With["name"] == strings.Replace(cell.All[0].Artifact(), cell.All[0].String(), "${{ matrix.cell }}", 1)
	}) {
		t.Error("no step keeps the proof of a machine by the name that the statement of a release looks for")
	}
}
