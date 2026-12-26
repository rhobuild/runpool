package consistency

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// TestASuiteEndsBeforeItsJob: a suite that hangs names its test only when it
// ends by its own limit. When the limit of the job comes first the machine is
// gone, and nothing says what hung.
func TestASuiteEndsBeforeItsJob(t *testing.T) {
	harness := regexp.MustCompile(`\btest/\S+/remote-harness\.sh`)
	starts := regexp.MustCompile(`-test\.v\b.*`)
	own := regexp.MustCompile(`-test\.timeout=(\S+)`)
	suites := 0
	for file, one := range workflows(t) {
		for id, job := range one.Jobs {
			for _, step := range job.Steps {
				for _, script := range harness.FindAllString(step.Run, -1) {
					body, err := os.ReadFile(repoPath(filepath.FromSlash(script)))
					if err != nil {
						t.Fatal(err)
					}
					for _, call := range starts.FindAll(body, -1) {
						suites++
						limit := own.FindSubmatch(call)
						if limit == nil {
							t.Errorf("%s starts a suite with no -test.timeout: %s", script, call)
							continue
						}
						if of, err := time.ParseDuration(string(limit[1])); err != nil || of >= time.Duration(job.Minutes)*time.Minute {
							t.Errorf("%s gives a suite %s, and the job %s of %s has %d minutes: %v", script, limit[1], id, file, job.Minutes, err)
						}
					}
				}
			}
		}
	}
	if suites == 0 {
		t.Fatal("no job starts a suite, so this proves nothing")
	}
}
