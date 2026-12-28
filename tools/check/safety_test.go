// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// standIns are the programs that this one stands for when it is started by
// their name. Each gives the code to end with.
var standIns = map[string]func(args []string) int{"zizmor": standForZizmor, "go": standForGo, "git": standForGit, "docker": standForDocker}

// standForZizmor tells each of the planted faults but the one of the rule in LETS, and of
// any other file it says SAYS and ends with ENDS.
func standForZizmor(args []string) int {
	if slices.Equal(args, []string{"--version"}) {
		fmt.Println("zizmor 1.2.3")
		return 0
	}
	at := slices.Index(args, "--")
	if at < 0 || !slices.Equal(args[:at], strings.Fields("--offline --persona=pedantic --strict-collection --config="+os.Getenv("SETTINGS")+
		" --format=json-v1 --no-progress --quiet")) {
		fmt.Fprintln(os.Stderr, "other orders:", args)
		return 2
	}
	names := args[at+1:]
	if !slices.Contains(names, "closed/ci.yml") {
		fmt.Println(os.Getenv("SAYS"))
		code, err := strconv.Atoi(os.Getenv("ENDS"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return code
	}
	var told []string
	for i, f := range exposed {
		if name := fmt.Sprintf("%d/%s", i, f.file); slices.Contains(names, name) && f.rule != os.Getenv("LETS") {
			told = append(told, said(name, f.rule))
		}
	}
	fmt.Println("[" + strings.Join(told, ",") + "]")
	return 14
}

// standAs puts this program at a path.
func standAs(file string) error {
	self, err := os.Executable()
	return errors.Join(err, os.MkdirAll(filepath.Dir(file), 0o755), os.Symlink(self, file))
}

// said is a weakness as zizmor writes it, whose first place is not its own.
func said(name, rule string) string {
	const place = `{"symbolic":{"kind":%q,"annotation":%q,"key":{"Local":{"verbatim_path":%q}}},"concrete":{"location":{"start_point":{"row":%d,"column":2}}}}`
	return fmt.Sprintf(`{"ident":%q,"desc":"wrong","url":"https://example.test/%s","locations":[%s,%s]}`, rule, rule,
		fmt.Sprintf(place, "Related", "this job", name, 1), fmt.Sprintf(place, "Primary", "here", name, 6))
}

func TestAWorkflowIsJudgedByWhatItGives(t *testing.T) {
	const refused = "zizmor ended with "
	for _, test := range []struct {
		name, says, ends, lets string
		want                   []string // the problems
		err                    string
	}{
		{name: "nothing is wrong", says: "[]", ends: "0"},
		{name: "a weakness is told at its own place, once", ends: "14",
			says: "[" + said(".github/workflows/a.yml", "artipacked") + "," + said(".github/workflows/a.yml", "artipacked") + "]",
			want: []string{".github/workflows/a.yml:7: wrong: here (artipacked)"}},
		{name: "a rule that is off lets its fault pass", says: "[]", ends: "0", lets: "artipacked",
			want: []string{safety + ": artipacked lets this pass: a credential that the checkout leaves on the disk"}},
		{name: "it was given no file", says: "[]", ends: "3", err: refused + "3: []"},
		{name: "it fails and says nothing of why", says: "[]", ends: "13", err: refused + "13 and named nothing"},
		{name: "it says something else", says: "INFO", ends: "0", err: "read what zizmor says: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := plant(t, map[string]string{pins: "zizmor==1.2.3 \\\n    --hash=sha256:aa\n", safety: "",
				".github/workflows/a.yml": "", ".github/workflows/b.yaml": "", ".github/dependabot.yml": "", "tools/act/action.yml": "", "tools/act/reaction.yml": ""})
			if err := standAs(planted.path(home + "/bin/zizmor")); err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{"SETTINGS": planted.path(safety), "SAYS": test.says, "ENDS": test.ends, "LETS": test.lets,
				"GORACE": "atexit_sleep_ms=0"} {
				t.Setenv(name, text)
			}
			v := judged(t, planted, "workflow-safety")
			same(t, shown(v.problems), test.want...)
			if (v.err == nil) != (test.err == "") || !strings.Contains(fmt.Sprint(v.err), test.err) {
				t.Errorf("it could not judge: %v", v.err)
			}
			if v.err == nil && v.read != 6 { // the four, and the two that workflows always names
				t.Errorf("it judged %d files", v.read)
			}
		})
	}
}
