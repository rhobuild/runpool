// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestTheCapsulesStartOnTheMachineThatIsNamed: the suite starts the engine again, so on
// another machine it would stop what somebody has at work.
func TestTheCapsulesStartOnTheMachineThatIsNamed(t *testing.T) {
	const suite = capsules + "/a_test.go"
	for name, test := range map[string]struct {
		but    map[string]string
		runner string
		want   []string
		err    string
		code   code
	}{
		"it does their work": {runner: "github-hosted", code: holds},
		"it does not": {but: map[string]string{suite: aSuite + "func TestFails(t *testing.T) { t.Error(\"lost\") }\n"},
			runner: "github-hosted", want: []string{suite + ":10: TestFails: lost"}, code: broken},
		"a machine that stays": {runner: "self-hosted", want: []string{capsules + needsThrownAway}, code: partial},
		"another engine": {but: map[string]string{host + "platform": "linux/amd64"}, runner: "github-hosted",
			err: "this machine is not " + named, code: stopped},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				built: "to come", host + "context": "default", host + "networks/bridge": "",
				capsules + "/Dockerfile": "FROM job:1 AS job\nFROM --platform=linux/amd64 other:1 AS other\nFROM --platform=linux/arm64 other:1 AS third\nFROM job\n",
				// The engine has the image, and the base of each stage that has one of its own.
				suite: aSuite + "func TestRuns(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_IMAGE_CONTRACT\") != \"runpool-check:image\" {\n\t\tt.Error(os.Environ())\n\t}\n" +
					"\tif all, err := os.ReadDir(\"../../../engine/bases\"); len(all) != 3 {\n\t\tt.Error(all, err)\n\t}\n}\n",
			}
			maps.Copy(files, test.but)
			planted := engined(t, files)
			draw(t, planted.path(built), "runs")
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("RUNNER_ENVIRONMENT", test.runner)
			ask, err := read([]string{inCapsules, "-cell", named})
			if err != nil {
				t.Fatal(err)
			}
			v := judgeCapsules(t.Context(), planted, ask)
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || test.code == holds && v.read != 1 || !strings.Contains(fmt.Sprint(v.err), test.err) {
				t.Errorf("it judged %d tests and ended with %d, %v; want %d", v.read, v.code(), v.err, test.code)
			}
		})
	}
}
