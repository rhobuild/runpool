package consistency

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// reporter is the workflow that says in an issue that a schedule failed.
const reporter = "scheduled-runs.yml"

type workflow struct {
	Name string
	On   struct {
		Schedule    []struct{ Cron string }
		WorkflowRun struct {
			Workflows []string
		} `yaml:"workflow_run"`
	}
	Concurrency struct{ Group, Queue string }
	Permissions permissions
	Jobs        map[string]struct {
		Permissions permissions
		Steps       []struct {
			Uses, Run string
			With      map[string]string
		}
	}
}

// permissions is a mapping, or one word for all of them.
type permissions struct {
	all string
	of  map[string]string
}

func (p *permissions) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&p.all)
	}
	return node.Decode(&p.of)
}

func (p permissions) writeIssues() bool {
	return p.all == "write-all" || p.of["issues"] == "write"
}

func workflows(t *testing.T) map[string]workflow {
	t.Helper()
	files, err := filepath.Glob(repoPath(".github", "workflows", "*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]workflow{}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var one workflow
		if err := yaml.Unmarshal(body, &one); err != nil {
			t.Fatalf("parse %s: %v", rel(file), err)
		}
		read[filepath.Base(file)] = one
	}
	return read
}

// TestAFailingScheduleIsReported: GitHub names the workflows to follow one
// by one, so a new schedule that is not named fails with nobody told.
func TestAFailingScheduleIsReported(t *testing.T) {
	read := workflows(t)
	var scheduled []string
	for _, one := range read {
		if len(one.On.Schedule) > 0 {
			scheduled = append(scheduled, one.Name)
		}
	}
	if len(scheduled) == 0 {
		t.Fatal("no workflow has a schedule, so this proves nothing")
	}
	slices.Sort(scheduled)
	followed := slices.Sorted(slices.Values(read[reporter].On.WorkflowRun.Workflows))
	if !slices.Equal(scheduled, followed) {
		t.Errorf("%s follows %v; the workflows with a schedule are %v", reporter, followed, scheduled)
	}
}

// TestNoReportIsDropped: two reports at once open two issues, and GitHub
// cancels the one that waits when another arrives, unless the queue keeps all.
func TestNoReportIsDropped(t *testing.T) {
	got := workflows(t)[reporter].Concurrency
	if want := "scheduled-runs-${{ github.event.workflow_run.name }}"; got.Group != want || got.Queue != "max" {
		t.Errorf("%s waits in the group %q with the queue %q, want %q and max", reporter, got.Group, got.Queue, want)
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
		if one.Permissions.all == "" && one.Permissions.of == nil {
			t.Errorf("%s declares no permissions", file)
		}
		if one.Permissions.writeIssues() {
			t.Errorf("%s gives each of its jobs the permission to write issues", file)
		}
		for id, job := range one.Jobs {
			if job.Permissions.writeIssues() != (file == reporter) {
				t.Errorf("%s, job %s: writes issues = %v, and only that of %s does",
					file, id, job.Permissions.writeIssues(), reporter)
			}
		}
	}
}
