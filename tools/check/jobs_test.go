// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os/exec"
	"slices"
	"testing"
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
		"on a runner of our own": {app: "an app", machine: "self-hosted", want: []string{realJobs + ", which starts containers with every right and needs a machine that GitHub throws away"}, code: partial},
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
