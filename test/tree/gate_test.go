// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package tree

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

// awaited is the check that a merge waits for in each workflow that a pull
// request starts. Once the rulesets of main are in force they ask for these by
// name and for no other.
var awaited = map[string]string{"ci.yml": "ci-gate", "codeql.yml": "security analysis"}

const (
	// patience is how many minutes the merge queue waits for a check before it
	// takes it for one that failed.
	patience = 30
	// sometimes is the job that has nothing to judge outside a pull request, and
	// condition is what skips it there.
	sometimes = "dependency-review"
	condition = "github.event_name == 'pull_request'"
	// reader is the command that says how the jobs that one needs ended.
	reader = "go run ./internal/ci/gate"
	// own is what follows the name of a workflow in its group, so that nothing
	// but a push to a pull request cancels a run.
	own = "-${{ " + condition + " && github.ref || github.run_id }}"
	// scans is what a job of codeql writes: what it found, and no code.
	scans = "security-events"
)

// always is the condition of a job that is never skipped.
var always = []string{"always()", "${{ always() }}"}

// TestNoChangeLandsUnjudged holds what makes a check that passed mean that each
// job passed. GitHub takes a job that was skipped for one that passed, and
// waits for the checks that the rules name and for no other.
func TestNoChangeLandsUnjudged(t *testing.T) {
	read, err := workflow.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range loopholes(read) {
		t.Error(one)
	}
}

// loopholes names each way in which a change could land with something that
// failed or that nothing judged.
func loopholes(read map[string]workflow.Workflow) (found []string) {
	for file := range awaited {
		if _, ok := read[file]; !ok {
			found = append(found, file+": it is not there, and a merge waits for its check")
		}
	}
	for file, one := range read {
		say := func(format string, args ...any) { found = append(found, file+": "+fmt.Sprintf(format, args...)) }
		for id, job := range one.Jobs {
			if job.Proceeds != nil {
				say("job %s has continue-on-error, so it passes when it fails", id)
			}
			for _, step := range job.Steps {
				if step.Proceeds != nil {
					say("job %s: the step %q has continue-on-error, so it passes when it fails", id, step.Name)
				}
			}
		}
		if _, ok := one.On["pull_request_target"]; ok {
			say("pull_request_target gives the secrets to what a fork wrote")
		}
		if check, ok := awaited[file]; ok {
			judgeEvents(one, say)
			judgeJobs(one, check, say)
		} else if _, ok := one.On["pull_request"]; ok {
			say("a pull request starts it, and a merge waits for no check of it")
		}
	}
	slices.Sort(found)
	return found
}

type sayer func(format string, args ...any)

// judgeEvents holds that the check reports on each change, in its pull request
// and in the queue, and that no other run ends it.
func judgeEvents(one workflow.Workflow, say sayer) {
	for _, name := range []string{"pull_request", "merge_group"} {
		if event, ok := one.On[name]; !ok {
			say("%s does not start it, so there its check never reports", name)
		} else if len(event.Keys) > 0 {
			say("%s starts it by %s, and for the others its check never reports", name, strings.Join(event.Keys, " and "))
		}
	}
	if got, want := one.Concurrency.Group, one.Name+own; got != want {
		say("its group is %q and not %q, so another run may cancel one of main or of the queue", got, want)
	}
	if got, want := one.Concurrency.Cancel, "${{ "+condition+" }}"; got != want {
		say("cancel-in-progress is %q and not %q", got, want)
	}
}

// judgeJobs holds that the check fails when any job of the workflow does not pass.
func judgeJobs(one workflow.Workflow, check string, say sayer) {
	gate := ""
	for id, job := range one.Jobs {
		if cmp.Or(job.Name, id) == check {
			gate = id
		}
	}
	if gate == "" {
		say("no job has the name %q, and a merge waits for it", check)
	}
	if namesSecret(one.Whole["env"]) {
		say("its env names a secret, which a fork does not have")
	}
	jobs, _ := one.Whole["jobs"].(map[string]any)
	for id, job := range one.Jobs {
		if id != gate && !slices.Contains(one.Jobs[gate].Needs, id) {
			say("job %s is not in the needs of %s, so a change lands though it fails", id, check)
		}
		switch {
		case slices.Contains(always, job.If):
			if len(job.Needs) > 0 && !asks(job, id == gate) {
				say("job %s runs always and does not ask how each job that it needs ended", id)
			}
		case id == gate && len(job.Needs) > 0:
			say("job %s has the condition %q and not always(), so it is skipped when a job that it needs fails", id, job.If)
		case job.If != "" && (id != sometimes || job.If != condition):
			say("job %s may be skipped by its condition: %s", id, job.If)
		}
		for _, step := range job.Steps {
			if step.If != "" && !slices.Contains(always, step.If) {
				say("job %s: the step %q may be skipped by its condition, and the job passes: %s", id, step.Name, step.If)
			}
		}
		if job.Concurrency != nil {
			say("job %s has a group, in which another run may cancel it", id)
		}
		if job.Minutes == 0 {
			say("job %s has no limit of time", id)
		} else if whole := longest(one.Jobs, id, nil); whole >= patience {
			say("job %s may take %d minutes with those that it needs, and the queue waits %d", id, whole, patience)
		}
		if namesSecret(jobs[id]) {
			say("job %s names a secret, which a fork does not have", id)
		}
		for _, what := range slices.Concat(one.Permissions.Written(), job.Permissions.Written()) {
			if what != scans {
				say("job %s may write %s, and it runs what a pull request wrote", id, what)
			}
		}
		if label, ok := hosted(job); !ok {
			say("job %s runs on %v, and only a machine that GitHub hosts is gone after what a pull request ran there", id, label)
		}
	}
}

var (
	ofGitHub = regexp.MustCompile(`^(ubuntu|macos)-[0-9.]+(-arm)?$`)
	column   = regexp.MustCompile(`^\$\{\{ matrix\.([a-z-]+) \}\}$`)
)

// hosted says whether each machine of a job is one that GitHub hosts, and gives
// the label that is of no such machine.
func hosted(job workflow.Job) (label any, ok bool) {
	labels := []any{job.Machine}
	text, _ := job.Machine.(string)
	if named := column.FindStringSubmatch(text); named != nil && len(job.Strategy.Matrix.Include) > 0 {
		labels = nil
		for _, leg := range job.Strategy.Matrix.Include {
			labels = append(labels, leg[named[1]])
		}
	}
	for _, label := range labels {
		if text, _ := label.(string); !ofGitHub.MatchString(text) {
			return label, false
		}
	}
	return nil, true
}

// asks says whether a step that nothing skips gives the command of the gate the
// result of each job. The gate alone lets one job be skipped.
func asks(job workflow.Job, gate bool) bool {
	command := reader
	if gate {
		command += " -only-in-pull-request " + sometimes
	}
	return slices.ContainsFunc(job.Steps, func(step workflow.Step) bool {
		return step.If == "" && strings.TrimSpace(step.Run) == command && step.Env["NEEDS"] == "${{ toJSON(needs) }}"
	})
}

// longest is how many minutes a job may take with those that it needs, by their
// limits. Of jobs that need each other it counts each one once.
func longest(jobs map[string]workflow.Job, id string, after []string) int {
	before := 0
	for _, need := range jobs[id].Needs {
		if !slices.Contains(after, need) && need != id {
			before = max(before, longest(jobs, need, append(slices.Clone(after), id)))
		}
	}
	return before + jobs[id].Minutes
}

var (
	expression = regexp.MustCompile(`(?s)\$\{\{.*?\}\}`)
	secret     = regexp.MustCompile(`\bsecrets\b`)
)

// namesSecret says whether a value has a secret in an expression, or passes the
// secrets on to a workflow that it calls.
func namesSecret(value any) bool {
	switch value := value.(type) {
	case string:
		return slices.ContainsFunc(expression.FindAllString(value, -1), secret.MatchString)
	case []any:
		return slices.ContainsFunc(value, namesSecret)
	case map[string]any:
		_, passed := value["secrets"]
		return passed || slices.ContainsFunc(slices.Collect(maps.Values(value)), namesSecret)
	}
	return false
}

// sound is three workflows with no fault, for a test to plant one in.
var sound = map[string]string{
	"ci.yml": `name: ci
on:
  pull_request:
  merge_group:
  push: {branches: [main]}
concurrency:
  group: ci-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
env: {A: a}
jobs:
  dependency-review:
    if: github.event_name == 'pull_request'
    runs-on: ubuntu-24.04
    timeout-minutes: 10
    steps: [{name: Review, uses: review}]
  test:
    timeout-minutes: 10
    runs-on: ${{ matrix.machine }}
    strategy: {matrix: {include: [{machine: macos-26}, {machine: ubuntu-24.04-arm}]}}
    steps: [{name: Test, run: echo secrets, env: {TOKEN: "${{ github.token }}"}}]
  evidence:
    if: always()
    needs: test
    runs-on: ubuntu-24.04
    timeout-minutes: 9
    steps: [{name: Require, run: go run ./internal/ci/gate, env: {NEEDS: "${{ toJSON(needs) }}"}}]
  ci-gate:
    if: always()
    needs: [dependency-review, test, evidence]
    runs-on: ubuntu-24.04
    timeout-minutes: 10
    steps:
      - {name: Check out, uses: checkout}
      - name: Require every job
        env: {NEEDS: "${{ toJSON(needs) }}"}
        run: go run ./internal/ci/gate -only-in-pull-request dependency-review
`,
	"codeql.yml": `name: codeql
on: [pull_request, merge_group]
concurrency:
  group: codeql-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
  analyze:
    name: security analysis
    permissions: {contents: read, security-events: write}
    runs-on: ubuntu-24.04
    timeout-minutes: 29
    steps: [{name: Analyze, uses: analyze}]
`,
	"release.yml": `name: release
on: {push: {tags: [v1]}}
jobs:
  publish:
    steps: [{name: Publish, run: publish, env: {TOKEN: "${{ secrets.TOKEN }}"}}]
`,
}
