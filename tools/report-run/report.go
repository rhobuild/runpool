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

	newer, err := overtaken(ctx, gh, got)
	if err != nil {
		return "", err
	}
	if newer != 0 {
		return fmt.Sprintf("%s: run %d ended after a newer one, %d, which says how %s stands",
			got.Workflow, id, newer, branch), nil
	}

	title := got.Workflow + " fails on " + branch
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
		"\nEach later failure of `%s` on `%s`, on its schedule or after a change, adds a comment here, and a run that passes there closes this issue.\n",
		got.Workflow, branch))
	return fmt.Sprintf("%s: opened #%d", got.Workflow, number), err
}

// verdict says what a finished run tells about its workflow. A run by hand
// cannot fail here, because whoever started it reads its result; one that was
// cancelled or skipped judged nothing, which is a failure too. Any run of the
// branch can pass. A pull request says nothing: its branch may have the same
// name in a fork.
func verdict(r run) (failed, passed bool) {
	if r.Branch != branch || !slices.Contains([]string{"schedule", "push", "workflow_dispatch"}, r.Event) {
		return false, false
	}
	passed = r.Conclusion == "success"
	return !passed && r.Event != "workflow_dispatch", passed
}

// overtaken is a newer run that ended before this one and says how the branch
// stands, or 0. The runs of a branch do not wait for each other, so an older
// one may end last, and what it says is then no longer true.
func overtaken(ctx context.Context, gh github, r run) (int64, error) {
	runs, err := gh.finishedSince(ctx, r)
	if err != nil {
		return 0, err
	}
	for _, one := range runs {
		if failed, passed := verdict(one); one.Number > r.Number && (failed || passed) {
			return one.ID, nil
		}
	}
	return 0, nil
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
