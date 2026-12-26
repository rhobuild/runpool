// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/oci"
)

// TestTheImageStartsEachOfItsPrograms: one that was linked to a library, or compiled
// for another machine, has the right bytes in the image and starts nowhere.
func TestTheImageStartsEachOfItsPrograms(t *testing.T) {
	const controller, helper, tool = host + "starts/runpool", host + "starts/runpool-helper", host + "starts/runpool-tools/iptables"
	const suite = capsules + "/a_test.go"
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGo, command)
	for name, test := range map[string]struct {
		but  map[string]string
		want []string
		err  string
		code code
		own  []string // GITHUB_ACTIONS and RUNNER_ENVIRONMENT of a machine that stays
	}{
		"all of them": {code: holds},
		"its capsules start on no machine of a person": {own: []string{"", "github-hosted"}, code: holds,
			want: []string{capsules + ", which starts containers with every right and needs a machine that GitHub throws away"}},
		"its capsules start on no runner of our own": {own: []string{"true", "self-hosted"}, code: holds,
			want: []string{capsules + ", which starts containers with every right and needs a machine that GitHub throws away"}},
		"another program makes a network on the computer of a person": {own: []string{"", ""}, but: map[string]string{host + "beside": "another"}, code: holds,
			want: []string{capsules + ", which starts containers with every right and needs a machine that GitHub throws away"}},
		"its programs do not do their work": {but: map[string]string{suite: aSuite + "func TestFails(t *testing.T) { t.Error(\"lost\", os.Getenv(\"NOTHING\")) }\n"},
			want: []string{capsules + "/a_test.go:8: TestFails: lost"}, code: broken},
		"the suite of its capsules leaves what it made": {but: map[string]string{suite: aSuite +
			"func TestLeaves(t *testing.T) { _ = os.WriteFile(\"../../../engine/networks/n\", nil, 0o600) }\n"},
			want: []string{capsules + ": its tests leave the network n"}, code: broken},
		"the suite of its capsules has no base": {but: map[string]string{capsules + "/Dockerfile": "USER root\n"},
			err: capsules + "/Dockerfile names no base", code: stopped},
		"the controller is of another commit": {but: map[string]string{controller: `0 {"commit": "2222"}`},
			want: []string{`Dockerfile: /runpool of the image ended with 0 and did not say "\"` + thisCommit + `\""`, capsules + ", since the programs of the image do not hold"}, code: broken},
		"the helper does not start": {but: map[string]string{helper: "127 exec format error"},
			want: []string{`Dockerfile: /runpool-helper of the image ended with 127 and did not say "usage: runpool-helper capsule"`, capsules + ", since the programs of the image do not hold"}, code: broken},
		"the iptables says its version and fails": {but: map[string]string{tool: "1 iptables v1.8.13 (nf_tables)"},
			want: []string{`Dockerfile: /runpool-tools/iptables of the image ended with 1 and did not say "iptables v1.8.13 (nf_tables)"`, capsules + ", since the programs of the image do not hold"}, code: broken},
		"the iptables is an older one": {but: map[string]string{tool: "0 iptables v1.8.11 (nf_tables)"},
			want: []string{`Dockerfile: /runpool-tools/iptables of the image ended with 0 and did not say "iptables v1.8.13 (nf_tables)"`, capsules + ", since the programs of the image do not hold"}, code: broken},
		"a clean checkout gives another one": {but: map[string]string{host + "remade.other": "dist/other"},
			want: []string{"Dockerfile: the image is ONE, and a clean checkout of its commit gives OTHER"}, code: broken},
		"a clean checkout gives none": {but: map[string]string{host + "remade.fails": "the network is down"},
			err: "go run ./tools/build image ended with 1: the network is down", code: stopped},
		"nobody made the image": {but: map[string]string{built: "-"},
			want: []string{"the image, since there is none: go run ./tools/build image makes it"}, code: partial},
		"what is there is no image": {but: map[string]string{built: "text"}, err: "the image at ", code: stopped},
		"no engine answers": {but: map[string]string{host + "platform": "-"},
			want: []string{"the image, since no engine of Docker answers: no daemon"}, code: partial},
		"the engine is of a third architecture": {but: map[string]string{host + "platform": "linux/riscv64"},
			want: []string{capsules + ", since the programs of the image do not hold"}, err: "the index has 0 images for linux/riscv64, and not one", code: stopped},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				controller: `0 {"commit": "` + thisCommit + `"}`, helper: "79 usage: runpool-helper capsule", tool: "0 iptables v1.8.13 (nf_tables)",
				built: "to come",
				"dist/linux/amd64/runpool-tools/iptables": "", "dist/linux/arm64/runpool-tools/iptables": "",
				"go.mod": "module example.test/a\n\ngo 1.25\n", host + "networks/bridge": "", capsules + "/Dockerfile": "FROM example.test/job:1@sha256:cc\n",
				suite: aSuite + "func TestRules(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_IMAGE_CONTRACT\") != \"runpool-check:image\" {\n\t\tt.Error(os.Environ())\n\t}\n" +
					"\tif _, err := os.Stat(\"../../../engine/bases/example.test/job:1@sha256:cc\"); err != nil {\n\t\tt.Error(err)\n\t}\n}\n",
			}
			maps.Copy(files, test.but)
			planted := engined(t, files)
			if files[built] == "to come" {
				one, other := draw(t, planted.path(built), "runs"), draw(t, planted.path("dist/other"), "runs too")
				for n := range test.want {
					test.want[n] = strings.NewReplacer("ONE", one, "OTHER", other).Replace(test.want[n])
				}
			}
			machine, read := []string{"true", "github-hosted"}, 4
			if test.own != nil {
				machine, read = test.own, 3
			}
			t.Setenv("GITHUB_ACTIONS", machine[0])
			t.Setenv("RUNNER_ENVIRONMENT", machine[1])
			v := judgeImage(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left, v.waits), test.want...)
			if v.code() != test.code || test.code == holds && v.read != read || !strings.Contains(fmt.Sprint(v.err), test.err) {
				t.Errorf("it judged %d programs and tests and ended with %d, %v; want %d", v.read, v.code(), v.err, test.code)
			}
			if left := containers(t, planted); left != nil {
				t.Errorf("it left %v", left)
			}
		})
	}
}

// draw puts an image of two architectures at a path, and gives its digest.
func draw(t *testing.T, at, program string) string {
	t.Helper()
	if err := os.RemoveAll(at); err != nil {
		t.Fatal(err)
	}
	one := oci.Drawn{Layers: []map[string][]byte{{"/runpool": []byte(program)}}}
	l, err := oci.Scratch(at, map[string]oci.Drawn{"amd64": one, "arm64": one}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return l.Digest()
}
