// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A suite that waits for GitHub says what it waits for while it does. This one goes on
// only once somebody heard it.
func TestWhatASuiteSaysIsToldWhileItRuns(t *testing.T) {
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	planted := engined(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n",
		answers + "/a_test.go": "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWaits(t *testing.T) {\n\tt.Log(\"it waits\")\n" +
			"\tfor start := time.Now(); time.Since(start) < time.Minute; time.Sleep(time.Millisecond) {\n" +
			"\t\tif _, err := os.Stat(\"heard\"); err == nil {\n\t\t\treturn\n\t\t}\n\t}\n\tt.Error(\"nobody heard it\")\n}\n"})
	var out strings.Builder
	r := newReport(&out, true, callLimit)
	planted.tells = func(line string) {
		r.tell(line)
		if strings.Contains(line, "it waits") {
			if err := os.WriteFile(planted.path(answers+"/heard"), nil, 0o600); err != nil {
				t.Error(err)
			}
		}
	}
	if v := judgeAnswers(t.Context(), planted, asked{}); v.code() != holds {
		t.Errorf("it ended with %d: %v %q", v.code(), v.err, shown(v.problems))
	}
	for line := range strings.Lines(out.String()) {
		if !strings.HasPrefix(line, "      | ") {
			t.Errorf("GitHub could read an order in %q", line)
		}
	}
}

// What go test writes comes in pieces that end anywhere.
func TestALineIsToldOnceItIsWhole(t *testing.T) {
	var heard []string
	l := &live{tells: func(line string) { heard = append(heard, line) }}
	for _, piece := range []string{
		`{"Action":"run","Test":"TestA"}` + "\n" + `{"Action":"out`, `put","Output":"one\n"}`, "\n" + `{"Action":"output","Output":"two\n"}` + "\n",
		"no event\n", `{"Action":"output","Output":"three\n"}`,
	} {
		if n, err := l.Write([]byte(piece)); n != len(piece) || err != nil {
			t.Fatal(n, err)
		}
	}
	same(t, heard, "one", "two")
}

// The call tells what a suite says that waits for somebody outside. What any other one says
// would bury the verdicts, so of that it tells what failed alone.
func TestACallTellsWhatWaitsForSomebodyOutside(t *testing.T) {
	planted := plant(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n",
		answers + "/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestSays(t *testing.T) { t.Log(\"it waits\") }\n"})
	if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Chdir(planted.root)
	for call, tells := range map[string]bool{"answers": true, "test ./...": false} {
		var out strings.Builder
		if got := run(t.Context(), strings.Fields(call), &out); got != holds || strings.Contains(out.String(), "it waits\n") != tells {
			t.Errorf("%s ends with %d and says\n%s", call, got, out.String())
		}
	}
}
