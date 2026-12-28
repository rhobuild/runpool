// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// The suite skips when it lacks the image or the App, and then no job has run.
func TestTheJobsRunWithTheImageAndTheApp(t *testing.T) {
	const suite = realJobs + "/a_test.go"
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	for name, test := range map[string]struct {
		app, machine string
		want         []string
		code         code
	}{
		"with both":              {app: "an app", machine: "github-hosted", code: holds},
		"with no App":            {machine: "github-hosted", want: []string{suite + ":8: TestJobs was skipped: runpool-check:image"}, code: partial},
		"on a runner of our own": {app: "an app", machine: "self-hosted", want: []string{realJobs + needsThrownAway}, code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{
				built: "to come", "go.mod": "module example.test/a\n\ngo 1.25\n",
				suite: aSuite + "func TestJobs(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_APP_CLIENT_ID\") != \"an app\" || os.Getenv(\"RUNPOOL_CONTRACT_APP_PRIVATE_KEY\") != \"an app\" ||\n" +
					"\t\tos.Getenv(\"RUNPOOL_IMAGE_CONTRACT\") != \"runpool-check:image\" {\n\t\tt.Skip(os.Getenv(\"RUNPOOL_IMAGE_CONTRACT\"))\n\t}\n" +
					"\tif _, err := os.Stat(\"../../../engine/bases/runpool-check:image\"); err != nil {\n\t\tt.Error(err)\n\t}\n}\n",
			})
			draw(t, planted.path(built), "runs")
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("RUNNER_ENVIRONMENT", test.machine)
			t.Setenv("RUNPOOL_CONTRACT_APP_CLIENT_ID", test.app)
			t.Setenv("RUNPOOL_CONTRACT_APP_PRIVATE_KEY", test.app)
			v := judgeJobs(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.err != nil {
				t.Errorf("it ended with %d, %v; want %d", v.code(), v.err, test.code)
			}
		})
	}
}

// The answers of GitHub ask nothing of the machine, and without the App nobody answers.
func TestTheAnswersAreAskedWithTheApp(t *testing.T) {
	const suite = answers + "/a_test.go"
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	for name, test := range map[string]struct {
		app  string
		want []string
		code code
	}{
		"with it":    {app: "an app", code: holds},
		"without it": {want: []string{suite + ":8: TestAnswers was skipped: true"}, code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{
				"go.mod": "module example.test/a\n\ngo 1.25\n",
				suite: aSuite + "func TestAnswers(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_APP_CLIENT_ID\") != \"an app\" || os.Getenv(\"RUNPOOL_CONTRACT_APP_PRIVATE_KEY\") != \"an app\" {\n" +
					"\t\tt.Skip(os.Getenv(\"RUNPOOL_CONTRACT_WHOLE\"))\n\t}\n}\n",
			})
			t.Setenv("RUNPOOL_CONTRACT_APP_CLIENT_ID", test.app)
			t.Setenv("RUNPOOL_CONTRACT_APP_PRIVATE_KEY", test.app)
			t.Setenv("RUNPOOL_CONTRACT_WHOLE", "true")
			v := judgeAnswers(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.err != nil {
				t.Errorf("it ended with %d, %v; want %d", v.code(), v.err, test.code)
			}
		})
	}
}

// The contract of the scale sets takes no skipped test for one that passed, and starts no
// job of a workflow that the repositories of GitHub do not have as this tree has it.
func TestTheContractLacksNothing(t *testing.T) {
	const (
		suite  = contract + "/a_test.go"
		looks  = "func TestEveryContractFixtureIsInstalled(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_REPO_A\") != \"a/b\" {\n\t\tt.Error(\"another workflow\")\n\t}\n}\n\n"
		starts = "func TestStarts(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_RUNNER_CMD\") == \"\" {\n\t\tt.Skip(\"it is not set\")\n\t}\n}\n"
	)
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	for name, test := range map[string]struct {
		tests, repository, runner string
		want                      []string
		read                      int
		code                      code
	}{
		"with each value":           {tests: looks + starts, repository: "a/b", runner: "a program", read: 2, code: holds},
		"with a value less":         {tests: looks + starts, repository: "a/b", want: []string{suite + ":16: TestStarts was skipped: it is not set"}, read: 1, code: partial},
		"with another workflow":     {tests: looks + starts, want: []string{suite + ":12: TestEveryContractFixtureIsInstalled: another workflow"}, read: 1, code: broken},
		"with nobody that looks":    {tests: starts, repository: "a/b", runner: "a program", code: partial},
		"with no test in its place": {repository: "a/b", runner: "a program", code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n", suite: aSuite + "var _ = os.Args\nvar _ testing.TB\n" + test.tests})
			t.Setenv("RUNPOOL_CONTRACT_REPO_A", test.repository)
			t.Setenv("RUNPOOL_CONTRACT_RUNNER_CMD", test.runner)
			v := judgeContract(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.read != test.read || v.err != nil {
				t.Errorf("it judged %d and ended with %d, %v; want %d and %d", v.read, v.code(), v.err, test.read, test.code)
			}
		})
	}
}

// The observations are read as the contract is: one that was skipped has observed nothing,
// and neither has a call that found none.
func TestAnObservationThatDidNotRunIsTold(t *testing.T) {
	const suite = contract + "/a_test.go"
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	tagged := "//go:build " + tags + "\n\n" + aSuite
	const observes = "func TestObservation(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_ORG_TOKEN\") == \"\" {\n\t\tt.Skip(\"it is not set\")\n\t}\n}\n"
	for name, test := range map[string]struct {
		text, value string
		want        []string
		code        code
	}{
		"with its value":     {text: tagged + observes, value: "a token", code: holds},
		"with no value":      {text: tagged + observes, want: []string{suite + ":10: TestObservation was skipped: it is not set"}, code: partial},
		"with none to run":   {text: tagged + "var _ = os.Args\n\nfunc TestContract(t *testing.T) {}\n", value: "a token", code: partial},
		"without their file": {text: "package a\n", value: "a token", code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n", suite: test.text})
			t.Setenv("RUNPOOL_CONTRACT_ORG_TOKEN", test.value)
			v := judgeObservations(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.err != nil {
				t.Errorf("it ended with %d, %v; want %d", v.code(), v.err, test.code)
			}
		})
	}
}

// The controller is driven with the values of the call, and on no machine that stays. A
// release reads the proof that it leaves, so what did not hold leaves none.
func TestTheControllerIsDrivenOnMachinesOfGitHub(t *testing.T) {
	const suite = endToEnd + "/a_test.go"
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	proof := cell.Proof{Release: ready, Engine: cell.Facts{
		Cell: cell.Cell{Engine: "29.10.1", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "arm64"}, Cgroups: " by "}}
	for name, test := range map[string]struct {
		capsule, value, machine string
		want                    []string
		code                    code
	}{
		"with each value":        {capsule: ready.Capsule, value: "a token", machine: "github-hosted", code: holds},
		"with no image":          {value: "a token", machine: "github-hosted", want: []string{suite + ":10: TestDrives: it is required"}, code: broken},
		"with a test that skips": {capsule: ready.Capsule, machine: "github-hosted", want: []string{suite + ":8: TestDrives was skipped: it is not set"}, code: partial},
		"on a runner of our own": {capsule: ready.Capsule, value: "a token", machine: "self-hosted", want: []string{endToEnd + needsThrownAway}, code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n",
				suite: aSuite + "func TestDrives(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTROLLER_E2E\") != \"1\" || os.Getenv(\"RUNPOOL_E2E_CAPSULE_IMAGE\") == \"\" {\n" +
					"\t\tt.Error(\"it is required\")\n\t}\n\tif os.Getenv(\"RUNPOOL_E2E_TOKEN\") == \"\" {\n\t\tt.Skip(\"it is not set\")\n\t}\n}\n"})
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("RUNNER_ENVIRONMENT", test.machine)
			t.Setenv("RUNPOOL_E2E_CONTROLLER_IMAGE", ready.Controller)
			t.Setenv("RUNPOOL_E2E_CAPSULE_IMAGE", test.capsule)
			t.Setenv("RUNPOOL_E2E_VERSION", ready.Version)
			t.Setenv("RUNPOOL_E2E_TOKEN", test.value)
			v := judgeController(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.err != nil {
				t.Errorf("it ended with %d, %v; want %d", v.code(), v.err, test.code)
			}
			if left, there := proofOf(t, planted); there != (test.code == holds) || there && left != proof {
				t.Errorf("it left %+v", left)
			}
		})
	}
}
