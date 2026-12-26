// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package tree

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

// readTexts reads workflows that a test wrote.
func readTexts(t *testing.T, texts map[string]string) map[string]workflow.Workflow {
	t.Helper()
	read := map[string]workflow.Workflow{}
	for file, text := range texts {
		one, err := workflow.Parse([]byte(text))
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		read[file] = one
	}
	return read
}

func TestSoundWorkflowsHaveNoLoophole(t *testing.T) {
	if found := loopholes(readTexts(t, sound)); len(found) > 0 {
		t.Errorf("it found %q", found)
	}
}

// TestEachLoopholeIsFound plants one fault at a time in what has none.
func TestEachLoopholeIsFound(t *testing.T) {
	const (
		ci, codeql, release = "ci.yml", "codeql.yml", "release.yml"
		gateIf              = "  ci-gate:\n    if: always()\n"
		testJob             = "  test:\n    timeout-minutes: 10\n"
	)
	for _, test := range []struct {
		name, file, old, new, says string
	}{
		{"a job that the gate does not need", ci, "needs: [dependency-review, test, evidence]", "needs: [dependency-review, evidence]",
			"job test is not in the needs of ci-gate"},
		{"a second job beside one that a merge waits for", codeql, "jobs:\n", "jobs:\n  other: {timeout-minutes: 1}\n",
			"job other is not in the needs of security analysis"},
		{"a gate with another name", ci, "  ci-gate:\n", "  gate:\n", `no job has the name "ci-gate"`},
		{"a gate with no condition", ci, gateIf, "  ci-gate:\n", `job ci-gate has the condition "" and not always()`},
		{"a gate that a condition may skip", ci, gateIf, "  ci-gate:\n    if: always() && github.event_name == 'push'\n",
			"job ci-gate has the condition \"always() && github.event_name == 'push'\""},
		{"a gate that a cancelled run skips", ci, gateIf, "  ci-gate:\n    if: ${{ !cancelled() }}\n", `job ci-gate has the condition "${{ !cancelled() }}"`},
		{"a gate that reads nothing", ci, "run: go run ./internal/ci/gate -only", "run: echo -only", "job ci-gate runs always and does not ask"},
		{"a gate that forgives", ci, "-only-in-pull-request dependency-review", "-only-in-pull-request dependency-review || true",
			"job ci-gate runs always and does not ask"},
		{"a gate that lets another job be skipped", ci, "-only-in-pull-request dependency-review", "-only-in-pull-request test",
			"job ci-gate runs always and does not ask"},
		{"a gate whose step may be skipped", ci, "- name: Require every job\n", "- name: Require every job\n        if: github.event_name == 'push'\n",
			"job ci-gate runs always and does not ask"},
		{"a gate that is given something else", ci, "env: {NEEDS: \"${{ toJSON(needs) }}\"}\n        run", "env: {NEEDS: \"{}\"}\n        run",
			"job ci-gate runs always and does not ask"},
		{"another job that runs always and asks nothing", ci, "run: go run ./internal/ci/gate, env", "run: echo, env", "job evidence runs always and does not ask"},
		{"a job that a condition may skip", ci, testJob, testJob + "    if: github.event_name == 'push'\n", "job test may be skipped by its condition"},
		{"a step that a condition may skip", ci, "{name: Test, ", "{name: Test, if: github.event_name != 'merge_group', ",
			`job test: the step "Test" may be skipped by its condition`},
		{"a step of the second check that a condition may skip", codeql, "{name: Analyze, ", "{name: Analyze, if: failure(), ",
			`job analyze: the step "Analyze" may be skipped by its condition`},
		{"the one that may be skipped, by another condition", ci, "    if: github.event_name == 'pull_request'\n", "    if: github.actor == 'a'\n",
			"job dependency-review may be skipped by its condition"},
		{"a job that may fail", ci, testJob, testJob + "    continue-on-error: true\n", "job test has continue-on-error"},
		{"a job that an expression lets fail", ci, testJob, testJob + "    continue-on-error: ${{ true }}\n", "job test has continue-on-error"},
		{"a step that may fail", ci, "{name: Test, ", "{name: Test, continue-on-error: true, ", `job test: the step "Test" has continue-on-error`},
		{"a step that may fail in another workflow", release, "{name: Publish, ", "{name: Publish, continue-on-error: true, ",
			`job publish: the step "Publish" has continue-on-error`},
		{"a job with no limit", ci, testJob, "  test:\n", "job test has no limit of time"},
		{"a job with the limit of the queue", codeql, "timeout-minutes: 29", "timeout-minutes: 30", "job analyze may take 30 minutes"},
		{"a path with the limit of the queue", ci, "timeout-minutes: 9", "timeout-minutes: 10", "job ci-gate may take 30 minutes"},
		{"a gate that the queue does not start", ci, "  merge_group:\n", "", "merge_group does not start it"},
		{"a gate that a pull request does not start", ci, "  pull_request:\n", "", "pull_request does not start it"},
		{"a second check that the queue does not start", codeql, "[pull_request, merge_group]", "[pull_request]", "merge_group does not start it"},
		{"a list of paths", ci, "  pull_request:\n", "  pull_request: {paths: [cmd/**]}\n", "pull_request starts it by paths"},
		{"a list of branches in the queue", ci, "  merge_group:\n", "  merge_group: {branches: [main]}\n", "merge_group starts it by branches"},
		{"a group that the runs of main share", ci, "github.ref || github.run_id", "github.ref || github.ref", "so another run may cancel one of main"},
		{"a group that two workflows share", codeql, "group: codeql-", "group: ci-", "so another run may cancel one of main"},
		{"a run that is always cancelled", ci, "cancel-in-progress: ${{ github.event_name == 'pull_request' }}", "cancel-in-progress: true",
			`cancel-in-progress is "true"`},
		{"a job with a group", ci, testJob, testJob + "    concurrency: {group: one}\n", "job test has a group"},
		{"a secret in a step", ci, "${{ github.token }}", "${{ secrets.TOKEN }}", "job test names a secret"},
		{"a secret by an index", ci, "${{ github.token }}", "${{ secrets['TOKEN'] }}", "job test names a secret"},
		{"every secret", ci, "${{ github.token }}", "${{ toJSON(secrets) }}", "job test names a secret"},
		{"a secret that a job passes on", ci, testJob, testJob + "    secrets: inherit\n", "job test names a secret"},
		{"a secret for every job", ci, "env: {A: a}", `env: {A: "${{ secrets.A }}"}`, "its env names a secret"},
		{"a job that may write", ci, testJob, testJob + "    permissions: {contents: write}\n", "job test may write contents"},
		{"a job that may write everything", ci, testJob, testJob + "    permissions: write-all\n", "job test may write everything"},
		{"a workflow that may write", ci, "env: {A: a}", "permissions: {packages: write}", "job test may write packages"},
		{"a job on a machine of ours", codeql, "runs-on: ubuntu-24.04", "runs-on: runpool-release-qualification",
			"job analyze runs on runpool-release-qualification"},
		{"a machine of ours by each of its labels", codeql, "runs-on: ubuntu-24.04", "runs-on: [self-hosted, linux]", "job analyze runs on [self-hosted linux]"},
		{"a machine of ours by its group", codeql, "runs-on: ubuntu-24.04", "runs-on: {group: qualification}", "job analyze runs on map[group:qualification]"},
		{"a machine of ours in the matrix", ci, "{machine: ubuntu-24.04-arm}", "{machine: runpool-standard}", "job test runs on runpool-standard"},
		{"a machine that an expression gives", ci, "runs-on: ${{ matrix.machine }}", "runs-on: ${{ fromJSON(matrix.machine) }}",
			"job test runs on ${{ fromJSON(matrix.machine) }}"},
		{"another workflow of a pull request", release, "{push: {tags: [v1]}}", "[pull_request]", "a pull request starts it, and a merge waits for no check of it"},
		{"the secrets for a fork", release, "{push: {tags: [v1]}}", "[pull_request_target]", "pull_request_target gives the secrets"},
	} {
		t.Run(test.name, func(t *testing.T) {
			texts := maps.Clone(sound)
			if strings.Count(texts[test.file], test.old) != 1 {
				t.Fatalf("%s has %q %d times, and the fault needs it once", test.file, test.old, strings.Count(texts[test.file], test.old))
			}
			texts[test.file] = strings.Replace(texts[test.file], test.old, test.new, 1)
			found := loopholes(readTexts(t, texts))
			if !slices.ContainsFunc(found, func(one string) bool {
				return strings.HasPrefix(one, test.file+": ") && strings.Contains(one, test.says)
			}) {
				t.Errorf("it found %q and not %q", found, test.says)
			}
		})
	}
}

func TestAWorkflowThatIsGoneIsALoophole(t *testing.T) {
	for file := range awaited {
		texts := maps.Clone(sound)
		delete(texts, file)
		if found := loopholes(readTexts(t, texts)); len(found) != 1 || !strings.HasPrefix(found[0], file+": it is not there") {
			t.Errorf("without %s it found %q", file, found)
		}
	}
}
