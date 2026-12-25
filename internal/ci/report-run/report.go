package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// branch is the one whose runs count.
const branch = "main"

// report opens, extends or closes the issue of the workflow that a finished
// run belongs to, and says what it did.
func report(ctx context.Context, gh github, id int64) (string, error) {
	got, err := gh.run(ctx, id)
	if err != nil {
		return "", err
	}
	if got.Status != "completed" {
		return "", fmt.Errorf("run %d is %s, and only a finished run says how it ended", id, got.Status)
	}
	failed, passed := verdict(got)
	if !failed && !passed {
		return fmt.Sprintf("%s: a run by %s on %s that ended with %s opens and closes nothing",
			got.Workflow, got.Event, got.Branch, got.Conclusion), nil
	}

	title := got.Workflow + " fails on its schedule"
	number, err := gh.openIssue(ctx, title)
	if err != nil {
		return "", err
	}
	if passed {
		if number == 0 {
			return got.Workflow + ": it passes, and no issue is open", nil
		}
		// The comment first: were the issue closed and the comment refused,
		// nothing would say what closed it.
		if err := gh.comment(ctx, number, "It passes again: "+link(got)+"."); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s: closed #%d", got.Workflow, number), gh.close(ctx, number)
	}

	jobs, err := gh.jobs(ctx, id)
	if err != nil {
		return "", err
	}
	if number != 0 {
		return fmt.Sprintf("%s: added to #%d", got.Workflow, number),
			gh.comment(ctx, number, "It failed again. "+describe(got, jobs))
	}
	number, err = gh.open(ctx, title, describe(got, jobs)+fmt.Sprintf(
		"\nEach scheduled run of `%s` that fails adds a comment here, and a run that passes on `%s` closes this issue.\n",
		got.Workflow, branch))
	return fmt.Sprintf("%s: opened #%d", got.Workflow, number), err
}

// verdict says what a finished run tells about its workflow. Only a
// scheduled run can fail here, because whoever started any other one reads
// its result; one that was cancelled or skipped judged nothing, which is a
// failure too. Any run of the branch can pass, because the push that
// repairs a workflow shows it days before the schedule does. A pull request
// never does: its branch may have the same name in a fork.
func verdict(r run) (failed, passed bool) {
	if r.Branch != branch || !slices.Contains([]string{"schedule", "push", "workflow_dispatch"}, r.Event) {
		return false, false
	}
	passed = r.Conclusion == "success"
	return !passed && r.Event == "schedule", passed
}

// describe names the run and each of its jobs that did not pass.
func describe(r run, jobs []job) string {
	var text strings.Builder
	fmt.Fprintf(&text, "The %s ended with `%s`:\n\n", link(r), r.Conclusion)
	bad := 0
	for _, one := range jobs {
		if one.Conclusion == "success" || one.Conclusion == "skipped" {
			continue
		}
		bad++
		fmt.Fprintf(&text, "- `%s`: `%s`\n", one.Name, one.Conclusion)
	}
	if bad == 0 {
		text.WriteString("- No job reports a failure, so the page of the run says why.\n")
	}
	return text.String()
}

func link(r run) string {
	return fmt.Sprintf("[run of %s](%s) on %s", r.Created.UTC().Format("2006-01-02"), r.Address, r.Commit)
}
