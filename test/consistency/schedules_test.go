package consistency

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

// reporter is the workflow that says in an issue that a run of main failed.
const reporter = "report-failures.yml"

func workflows(t *testing.T) map[string]workflow.Workflow {
	t.Helper()
	read, err := workflow.Read(repoPath())
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// onMain says whether main starts a workflow by itself: on a schedule, or when
// a change lands. A push that names tags and no branch is a release.
func onMain(one workflow.Workflow) bool {
	push, pushed := one.On["push"]
	_, scheduled := one.On["schedule"]
	return scheduled || pushed && (len(push.Tags) == 0 || len(push.Branches) > 0)
}

// TestAFailingRunOfMainIsReported: GitHub names the workflows to follow one by
// one, so a new one that is not named fails on main with nobody told.
func TestAFailingRunOfMainIsReported(t *testing.T) {
	read := workflows(t)
	var alone []string
	for _, one := range read {
		if onMain(one) {
			alone = append(alone, one.Name)
		}
	}
	if len(alone) == 0 {
		t.Fatal("main starts no workflow, so this proves nothing")
	}
	slices.Sort(alone)
	followed := slices.Sorted(slices.Values(read[reporter].On["workflow_run"].Workflows))
	if !slices.Equal(alone, followed) {
		t.Errorf("%s follows %v; main starts %v by itself", reporter, followed, alone)
	}
}

func TestWhatMainStartsByItself(t *testing.T) {
	for on, want := range map[string]bool{
		"{push: {branches: [main]}}":                           true,
		"{schedule: [{cron: 1 1 * * 1}], workflow_dispatch: }": true,
		"push":                                   true,
		"{push: {branches: [main], tags: [v1]}}": true,
		"{push: {tags: [v1]}, workflow_dispatch: }":                     false,
		"[pull_request, merge_group, workflow_call, workflow_dispatch]": false,
	} {
		one, err := workflow.Parse([]byte("on: " + on))
		if err != nil || onMain(one) != want {
			t.Errorf("main starts one that has %s: %v, %v; want %v", on, onMain(one), err, want)
		}
	}
}

// TestNoReportIsDropped: two reports at once open two issues, and GitHub
// cancels the one that waits when another arrives, unless the queue keeps all.
func TestNoReportIsDropped(t *testing.T) {
	got := workflows(t)[reporter].Concurrency
	if want := "report-failures-${{ github.event.workflow_run.name }}"; got.Group != want || got.Queue != "max" {
		t.Errorf("%s waits in the group %q with the queue %q, want %q and max", reporter, got.Group, got.Queue, want)
	}
}

// TestTheReportTakesOnlyTheNumberOfTheRun: a run of a pull request starts this
// workflow too, and its token writes issues. .github/zizmor.yml lets that be,
// because no step takes more of that run than its number.
func TestTheReportTakesOnlyTheNumberOfTheRun(t *testing.T) {
	const report = `go run ./internal/ci/report-run -repository "$GITHUB_REPOSITORY" -run "$RUN"`
	for id, job := range workflows(t)[reporter].Jobs {
		for _, step := range job.Steps {
			action, _, _ := strings.Cut(step.Uses, "@")
			if !slices.Contains([]string{"", "actions/checkout", "actions/setup-go"}, action) || step.Uses == "" && step.Run != report {
				t.Errorf("%s, job %s: the step %q does more than set up Go and report", reporter, id, step.Name)
			}
			for _, value := range slices.Concat(slices.Collect(maps.Values(step.With)), slices.Collect(maps.Values(step.Env))) {
				if strings.Contains(value, "github.event") && value != "${{ github.event.workflow_run.id }}" {
					t.Errorf("%s, job %s: the step %q takes %s from the run that ended", reporter, id, step.Name, value)
				}
			}
		}
	}
}

// TestOnlyTheReportWritesIssues: the jobs that run the code under test read
// the repository and no more, so a test cannot open or close an issue.
func TestOnlyTheReportWritesIssues(t *testing.T) {
	read := workflows(t)
	for _, file := range slices.Sorted(maps.Keys(read)) {
		one := read[file]
		// With none declared, the setting of the repository decides, which
		// no file here holds.
		if !one.Permissions.Declared() {
			t.Errorf("%s declares no permissions", file)
		}
		if one.Permissions.Writes("issues") {
			t.Errorf("%s gives each of its jobs the permission to write issues", file)
		}
		for id, job := range one.Jobs {
			if writes := job.Permissions.Writes("issues"); writes != (file == reporter) {
				t.Errorf("%s, job %s: writes issues = %v, and only that of %s does",
					file, id, writes, reporter)
			}
		}
	}
}
