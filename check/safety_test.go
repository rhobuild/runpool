// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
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
var standIns = map[string]func(args []string) int{"zizmor": standForZizmor, "python3": standForPip, "go": standForGo, "git": standForGit, "docker": standForDocker}

// standForZizmor says that it is of the version in the file beside it. Of the
// planted faults it tells all but the one of the rule in LETS, and of any other
// file it says SAYS and ends with ENDS.
func standForZizmor(args []string) int {
	if slices.Equal(args, []string{"--version"}) {
		version, err := os.ReadFile(filepath.Join(filepath.Dir(os.Args[0]), "version"))
		fmt.Printf("zizmor %s\n", version)
		return map[bool]int{true: 0, false: 1}[err == nil]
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
	if rule := os.Getenv("REFUSES"); rule != "" {
		told = append(told, said("closed/release.yml", rule))
	}
	fmt.Println("[" + strings.Join(told, ",") + "]")
	return 14
}

// standForPip puts the stand-in of zizmor in its place, in the version of
// BRINGS, or in none when it is told anything else than to take a compiled file,
// alone, whatever Python this is, and to compare its checksum with pins.
func standForPip(args []string) int {
	version := os.Getenv("BRINGS")
	if !slices.Equal(args, strings.Fields("-I -m pip install --quiet --no-input --disable-pip-version-check --upgrade --target "+home+
		" --no-deps --only-binary=:all: --ignore-requires-python --require-hashes --requirement "+pins)) {
		version = "of other orders"
	}
	if err := standAs(filepath.Join(home, "bin", "zizmor"), version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// standAs puts this program at a path, with a version beside it.
func standAs(file, version string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(file); err != nil {
		if err := os.Symlink(self, file); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(filepath.Dir(file), "version"), []byte(version), 0o644)
}

// said is a weakness as zizmor writes it, whose first place is not its own.
func said(name, rule string) string {
	const place = `{"symbolic":{"kind":%q,"annotation":%q,"key":{"Local":{"verbatim_path":%q}}},"concrete":{"location":{"start_point":{"row":%d,"column":2}}}}`
	return fmt.Sprintf(`{"ident":%q,"desc":"wrong","url":"https://example.test/%s","locations":[%s,%s]}`, rule, rule,
		fmt.Sprintf(place, "Related", "this job", name, 1), fmt.Sprintf(place, "Primary", "here", name, 6))
}

// guarded plants a tree with three files to judge, and with zizmor when it has a
// version.
func guarded(t *testing.T, version string) *tree {
	t.Helper()
	planted := plant(t, map[string]string{pins: "# zizmor\nzizmor==1.2.3 \\\n    --hash=sha256:aa\n", safety: "",
		".github/workflows/a.yml": "", ".github/dependabot.yml": "", "tools/act/action.yml": "", "tools/act/reaction.yml": ""})
	if version != "" {
		if err := standAs(planted.path(home+"/bin/zizmor"), version); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SETTINGS", planted.path(safety))
	t.Setenv("PATH", t.TempDir())
	return planted
}

func TestAWorkflowIsJudgedByWhatItGives(t *testing.T) {
	const refused = "zizmor ended with "
	for _, test := range []struct {
		name, says, ends, lets, refuses string
		want                            []string // the problems
		err                             string
	}{
		{name: "nothing is wrong", says: "[]", ends: "0"},
		{name: "a weakness is told at its own place, once", ends: "14",
			says: "[" + said(".github/workflows/a.yml", "artipacked") + "," + said(".github/workflows/a.yml", "artipacked") + "]",
			want: []string{".github/workflows/a.yml:7: wrong: here (artipacked)"}},
		{name: "a weakness with no place of its own", says: `[{"ident":"new-rule","desc":"wrong"}]`, ends: "11",
			want: []string{safety + ": wrong (new-rule)"}},
		{name: "a rule that is off lets its fault pass", says: "[]", ends: "0", lets: "artipacked",
			want: []string{safety + ": artipacked lets this pass: a credential that the checkout leaves on the disk"}},
		{name: "a rule that refuses all proves nothing", says: "[]", ends: "0", refuses: "unpinned-uses",
			want: []string{safety + ": unpinned-uses refuses a workflow that has no fault: wrong"}},
		{name: "it fails", says: "a.yml is no workflow", ends: "1", err: refused + "1: a.yml is no workflow"},
		{name: "it was given no file", says: "[]", ends: "3", err: refused + "3: []"},
		{name: "it fails and says nothing of why", says: "[]", ends: "13", err: refused + "13 and named nothing"},
		{name: "it says something else", says: "INFO", ends: "0", err: "read what zizmor says: invalid character 'I' looking for beginning of value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := guarded(t, "1.2.3")
			t.Setenv("SAYS", test.says)
			t.Setenv("ENDS", test.ends)
			t.Setenv("LETS", test.lets)
			t.Setenv("REFUSES", test.refuses)
			v := judgeSafety(t.Context(), planted, asked{})
			same(t, shown(v.problems), test.want...)
			if got := fmt.Sprint(v.err); got != test.err && (v.err != nil || test.err != "") {
				t.Errorf("it could not judge: %v", v.err)
			}
			if v.err == nil && v.read != 4 { // the three, and the one that workflows always names
				t.Errorf("it judged %d files", v.read)
			}
		})
	}
}

// A program of another version finds other things, so nobody could tell what a
// call on GitHub will find.
func TestZizmorIsTheOneOfItsPins(t *testing.T) {
	for _, test := range []struct {
		name, here, brings string // the versions; with none to bring there is no python3
		err                string
	}{
		{name: "it is here", here: "1.2.3"},
		{name: "it is not here", brings: "1.2.3"},
		{name: "an older one is here", here: "1.2.2", brings: "1.2.3"},
		{name: "another one comes", brings: "1.2.4", err: "pip ended well, and dist/zizmor is not zizmor 1.2.3"},
		{name: "nothing can bring it", here: "1.2.2",
			err: `install python3 with its pip, which brings zizmor 1.2.3: exec: "python3": executable file not found in $PATH`},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := guarded(t, test.here)
			if test.brings != "" {
				t.Setenv("BRINGS", test.brings)
				if err := standAs(filepath.Join(os.Getenv("PATH"), "python3"), ""); err != nil {
					t.Fatal(err)
				}
			}
			program, err := planted.zizmor(t.Context())
			if test.err != "" {
				if err == nil || err.Error() != test.err {
					t.Errorf("it gave %q and %v", program, err)
				}
				return
			}
			if err != nil || program != planted.path(home+"/bin/zizmor") {
				t.Fatalf("it gave %q and %v", program, err)
			}
			if o, err := planted.run(t.Context(), nil, program, "--version"); err != nil || o.stdout != "zizmor 1.2.3\n" {
				t.Errorf("it gave the one that says %q, and %v", o.stdout, err)
			}
		})
	}
	planted := guarded(t, "1.2.3")
	if err := planted.write(pins, "zizmor>=1.2.3\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := planted.zizmor(t.Context()); err == nil || err.Error() != pins+" has no version of zizmor" {
		t.Errorf("a list with no version gave %v", err)
	}
}
