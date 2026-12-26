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
	drafts      = "softprops/action-gh-release@"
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
	does := func(what string) func(workflow.Job) bool {
		return func(job workflow.Job) bool { return stepOf(job, what).Name != "" }
	}
	calls := func(file string) func(workflow.Job) bool {
		return func(job workflow.Job) bool { return job.Uses == file }
	}
	proves := only("the gate of every change", calls(everyChange))
	qualified := only("the qualification", calls(qualifies))
	states := only("the statement", does("go run ./internal/ci/statement "))
	publishes := only("the publication", does(drafts))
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
	// With always() in its condition a job begins after one that failed.
	for _, id := range []string{qualified, publishes} {
		if got, want := jobs[id].If, "github.event_name == 'push'"; got != want {
			say("the job %s has the condition %q and not %q", id, got, want)
		}
	}
	promotes := stepOf(jobs[publishes], "imagetools create")
	for _, each := range []struct {
		id, name string
		gets     map[string]string
		from     string
	}{
		{proves, "controller", jobs[proves].With, "candidate.outputs.controller_image"},
		{proves, "capsule", jobs[proves].With, "candidate.outputs.capsule_image"},
		{proves, "version", jobs[proves].With, "version.outputs.version"},
		{qualified, "controller_image", jobs[qualified].With, "candidate.outputs.controller_image"},
		{qualified, "capsule_image", jobs[qualified].With, "candidate.outputs.capsule_image"},
		{publishes, "CONTROLLER_CANDIDATE", promotes.Env, "candidate.outputs.controller_image"},
		{publishes, "CAPSULE_CANDIDATE", promotes.Env, "candidate.outputs.capsule_image"},
	} {
		if got, want := each.gets[each.name], "${{ needs."+each.from+" }}"; got != want {
			say("the job %s takes %q as %s and not %q, so what is judged is not what is published", each.id, got, each.name, want)
		}
	}
	if files := stepOf(jobs[publishes], drafts).With["files"]; !slices.Contains(strings.Fields(files), "statement/release.json") {
		say("the job %s leaves the statement out of the release", publishes)
	}
	// Go writes in each program the version of its tree, which it takes from the tags
	// and the history of the clone. The machines compare the supervisor of the capsule
	// with the one that they compile, so both clones have to be the same.
	builds := only("the capsule", does("docker build -f build/capsule/Dockerfile "))
	for id, job := range map[string]workflow.Job{builds: jobs[builds], "docker": read["ci.yml"].Jobs["docker"]} {
		if clone := stepOf(job, "actions/checkout@"); !maps.Equal(clone.With, map[string]string{"persist-credentials": "false"}) {
			say("the job %s takes another clone, with %v, so its supervisor may have another version", id, clone.With)
		}
		if step := stepOf(job, "git "); step.Name != "" {
			say("the job %s changes its clone in the step %q, so its supervisor may have another version", id, step.Name)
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

// stepOf gives the first step of a job that runs a command or an action, and none
// when no step does.
func stepOf(job workflow.Job, what string) (none workflow.Step) {
	for _, step := range job.Steps {
		if strings.Contains(step.Run, what) || strings.HasPrefix(step.Uses, what) {
			return step
		}
	}
	return none
}

// waitsFor says whether a job begins only once another one passed.
func waitsFor(jobs map[string]workflow.Job, id, other string) bool {
	return slices.ContainsFunc(jobs[id].Needs, func(need string) bool { return need == other || waitsFor(jobs, need, other) })
}

func TestAReleaseThatIsNotProvedIsTold(t *testing.T) {
	texts := map[string]string{}
	for _, name := range []string{"release.yml", "qualify-release.yml", "ci.yml"} {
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
			`the job prove takes "" as capsule and not "${{ needs.candidate.outputs.capsule_image }}", so what is judged is not what is published`},
		"another capsule is published": {release, "CAPSULE_CANDIDATE: ${{ needs.candidate.outputs.capsule_image }}", "CAPSULE_CANDIDATE: a",
			`the job publish takes "a" as CAPSULE_CANDIDATE and not "${{ needs.candidate.outputs.capsule_image }}", so what is judged is not what is published`},
		"it is published after an engine refused": {release, "validate, version]\n    if: ", "validate, version]\n    if: always() && ",
			`the job publish has the condition "always() && github.event_name == 'push'" and not "github.event_name == 'push'"`},
		"the statement stays in the run": {release, "            statement/release.json\n", "", "the job publish leaves the statement out of the release"},
		"the capsule has the tag of a rehearsal": {release, "      - name: Build the programs\n", "      - *rehearsal\n\n      - name: Build the programs\n",
			`the job capsule changes its clone in the step "Tag the rehearsal", so its supervisor may have another version`},
		"the capsule has the history": {release, "          persist-credentials: false\n", "          persist-credentials: false\n          fetch-depth: 0\n",
			"the job capsule takes another clone, with map[fetch-depth:0 persist-credentials:false], so its supervisor may have another version"},
		"the machines have each tag": {"ci.yml", `run: go build -o "$RUNNER_TEMP/install"`, `run: git fetch --tags && go build -o "$RUNNER_TEMP/install"`,
			`the job docker changes its clone in the step "Build the program that installs the engine", so its supervisor may have another version`},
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
