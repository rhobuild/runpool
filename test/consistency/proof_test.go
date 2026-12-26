// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/workflow"
)

const (
	everyChange = "./.github/workflows/ci.yml"
	qualifies   = "./.github/workflows/qualify-release.yml"
)

// TestARunOfAReleaseProvesWhatItPublishes holds the order of the jobs of a release,
// which no change runs and only a tag would show wrong.
func TestARunOfAReleaseProvesWhatItPublishes(t *testing.T) {
	for _, one := range unproved(workflows(t)) {
		t.Error(one)
	}
}

// unproved names each way in which a release could be published without what each
// engine and the reference host say of its images.
func unproved(read map[string]workflow.Workflow) (found []string) {
	say := func(format string, args ...any) { found = append(found, fmt.Sprintf(format, args...)) }
	jobs := read["release.yml"].Jobs
	only := func(what string, is func(workflow.Job) bool) string {
		ids := slices.DeleteFunc(slices.Sorted(maps.Keys(jobs)), func(id string) bool { return !is(jobs[id]) })
		if len(ids) != 1 {
			say("%s is in the jobs %q, and it has to be in one", what, ids)
			return ""
		}
		return ids[0]
	}
	runs := func(what string) func(workflow.Job) bool {
		return func(job workflow.Job) bool {
			return slices.ContainsFunc(job.Steps, func(step workflow.Step) bool {
				return strings.Contains(step.Run, what) || strings.HasPrefix(step.Uses, what)
			})
		}
	}
	calls := func(file string) func(workflow.Job) bool {
		return func(job workflow.Job) bool { return job.Uses == file }
	}
	proves := only("the gate of every change", calls(everyChange))
	qualified := only("the qualification", calls(qualifies))
	states := only("the statement", runs("go run ./internal/ci/statement "))
	publishes := only("the publication", runs("softprops/action-gh-release@"))
	if len(found) > 0 {
		return found
	}
	for _, order := range []struct{ after, before, why string }{
		{publishes, proves, "an engine may refuse what is published"},
		{publishes, qualified, "the reference host may refuse what is published"},
		{publishes, states, "the release would have no statement"},
		{states, proves, "no engine has judged anything yet"},
		{qualified, proves, "its record reads what that gate leaves"},
	} {
		if !waitsFor(jobs, order.after, order.before) {
			say("the job %s does not wait for %s: %s", order.after, order.before, order.why)
		}
	}
	// A rehearsal is the only run that shows these two before a tag needs them.
	for _, id := range []string{proves, states} {
		if jobs[id].If != "" {
			say("the job %s has the condition %q, so a rehearsal may not show it", id, jobs[id].If)
		}
	}
	for input, from := range map[string]string{"controller": "candidate.outputs.controller_image",
		"capsule": "candidate.outputs.capsule_image", "version": "version.outputs.version"} {
		if got, want := jobs[proves].With[input], "${{ needs."+from+" }}"; got != want {
			say("the job %s gives %q as %s and not %q, so the engines judge something else", proves, got, input, want)
		}
	}
	// The group of the gate has the number of the run, so a second call of it in one
	// run waits for the first, and their evidence has one name.
	for file, one := range read {
		for id, job := range one.Jobs {
			if job.Uses == everyChange && file != "release.yml" {
				say("%s calls the gate of every change in its job %s, and a release already does", file, id)
			}
		}
	}
	return found
}

// waitsFor says whether a job begins only once another one passed.
func waitsFor(jobs map[string]workflow.Job, id, other string) bool {
	return slices.ContainsFunc(jobs[id].Needs, func(need string) bool { return need == other || waitsFor(jobs, need, other) })
}

func TestAReleaseThatIsNotProvedIsTold(t *testing.T) {
	texts := map[string]string{}
	for _, name := range []string{"release.yml", "qualify-release.yml"} {
		text, err := os.ReadFile(filepath.Join(repoPath(".github", "workflows"), name))
		if err != nil {
			t.Fatal(err)
		}
		texts[name] = string(text)
	}
	const release = "release.yml"
	for name, test := range map[string]struct{ file, old, new, want string }{
		"nothing judges the candidates": {release, "uses: " + everyChange, "uses: ./.github/workflows/codeql.yml",
			"the gate of every change is in the jobs [], and it has to be in one"},
		"it is published before the reference host answers": {release, "needs: [candidate, qualify, statement, validate, version]",
			"needs: [candidate, statement, validate, version]", "the job publish does not wait for qualify: the reference host may refuse what is published"},
		"it is published with no statement": {release, "needs: [candidate, qualify, statement, validate, version]",
			"needs: [candidate, qualify, validate, version]", "the job publish does not wait for statement: the release would have no statement"},
		"the statement is written before the engines answer": {release, "needs: [candidate, prove, version]", "needs: [candidate, version]",
			"the job statement does not wait for prove: no engine has judged anything yet"},
		"the record is written before its evidence": {release, "needs: [candidate, prove]\n", "needs: candidate\n",
			"the job qualify does not wait for prove: its record reads what that gate leaves"},
		"a rehearsal proves nothing": {release, "    uses: " + everyChange, "    if: github.event_name == 'push'\n    uses: " + everyChange,
			`the job prove has the condition "github.event_name == 'push'", so a rehearsal may not show it`},
		"the engines get no capsule": {release, "      capsule: ${{ needs.candidate.outputs.capsule_image }}\n", "",
			`the job prove gives "" as capsule and not "${{ needs.candidate.outputs.capsule_image }}", so the engines judge something else`},
		"the gate runs twice": {"qualify-release.yml", "  live:\n", "  gate:\n    uses: " + everyChange + "\n  live:\n",
			"qualify-release.yml calls the gate of every change in its job gate, and a release already does"},
	} {
		t.Run(name, func(t *testing.T) {
			read := map[string]workflow.Workflow{}
			for file, text := range texts {
				if file == test.file {
					if strings.Count(text, test.old) != 1 {
						t.Fatalf("%s has %q %d times", file, test.old, strings.Count(text, test.old))
					}
					text = strings.Replace(text, test.old, test.new, 1)
				}
				one, err := workflow.Parse([]byte(text))
				if err != nil {
					t.Fatal(err)
				}
				read[file] = one
			}
			if found := unproved(read); !slices.Equal(found, []string{test.want}) {
				t.Errorf("it tells %q, want %q", found, test.want)
			}
		})
	}
}
