// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package cell

import (
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/test/workflow"
)

func TestAMachineThatIsAnotherIsTold(t *testing.T) {
	named := Cell{"29.10.2", "overlay2", "none", "24.04", "amd64"}
	if different := named.Differences(named); len(different) > 0 {
		t.Errorf("a machine differs from itself: %q", different)
	}
	for _, test := range []struct {
		is   Cell
		want string
	}{
		{Cell{"29.10.1", "overlay2", "none", "24.04", "amd64"}, `the engine is "29.10.1", and the name says "29.10.2"`},
		{Cell{"29.10.2", "containerd", "none", "24.04", "amd64"}, `the image store is "containerd", and the name says "overlay2"`},
		{Cell{"29.10.2", "overlay2", "userns", "24.04", "amd64"}, `the isolation is "userns", and the name says "none"`},
		{Cell{"29.10.2", "overlay2", "none", "26.04", "amd64"}, `the system is "26.04", and the name says "24.04"`},
		{Cell{"29.10.2", "overlay2", "none", "24.04", "arm64"}, `the architecture is "arm64", and the name says "amd64"`},
	} {
		if different := named.Differences(test.is); !slices.Equal(different, []string{test.want}) {
			t.Errorf("of %s it told %q; want %q", test.is, different, test.want)
		}
	}
	if different := named.Differences(Cell{}); len(different) != 5 {
		t.Errorf("of a machine that says nothing it told %q", different)
	}
}

func TestANameIsOfOneMachine(t *testing.T) {
	for _, c := range All {
		if got, err := Parse(c.String()); err != nil || got != c {
			t.Errorf("%s is read as %s, %v", c, got, err)
		}
	}
	for _, name := range []string{"", "29.10.2", "29.10.2-overlay2-none-24.04", "29.10.2-overlay2-none-24.04-amd64-", "28.5.1-overlay2-none-24.04-amd64"} {
		if got, err := Parse(name); err == nil || !strings.Contains(err.Error(), All[0].String()) {
			t.Errorf("%q is read as %s, %v", name, got, err)
		}
	}
}

// TestTheOldestEngineIsTheFloor: what is supported begins at a version that a check
// has, and no check has an engine that is not supported.
func TestTheOldestEngineIsTheFloor(t *testing.T) {
	if !slices.ContainsFunc(All, func(c Cell) bool { return c.Engine == docker.Floor }) {
		t.Errorf("no machine has %s, the oldest engine that is supported", docker.Floor)
	}
	for _, c := range All {
		if !docker.Supports(c.Engine) {
			t.Errorf("%s has an engine older than %s, the oldest one that is supported", c, docker.Floor)
		}
	}
}

// TestEachMachineHasAJob: a name that no job has is proved by nobody, and a job
// with the name of one machine on another could not pass.
func TestEachMachineHasAJob(t *testing.T) {
	read, err := workflow.Read("../..")
	if err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, id := range []string{"engine", "docker"} { // the second one runs the suites too
		job := read["ci.yml"].Jobs[id]
		if !strings.Contains(job.Name, "${{ matrix.cell }}") || job.Machine != "${{ matrix.machine }}" {
			t.Errorf("the job %s is %q on %v, so its check does not say what it proves", id, job.Name, job.Machine)
		}
		if !slices.ContainsFunc(job.Steps, func(s workflow.Step) bool {
			return strings.HasSuffix(strings.TrimSpace(s.Run), `/install" "$CELL"`) && s.Env["CELL"] == "${{ matrix.cell }}"
		}) {
			t.Errorf("no step of the job %s installs the engine of its name", id)
		}
		for _, leg := range job.Strategy.Matrix.Include {
			name, _ := leg["cell"].(string)
			on, _ := leg["machine"].(string)
			got = append(got, name+" on "+on)
		}
	}
	for _, c := range All {
		on := "ubuntu-" + c.System
		if c.Architecture == "arm64" {
			on += "-arm"
		}
		want = append(want, c.String()+" on "+on)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the jobs have\n\t%s\nand the machines are\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}
