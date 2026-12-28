// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/oci"
)

// TestTheImageStartsEachOfItsPrograms: one that was linked to a library, or compiled
// for another machine, has the right bytes in the image and starts nowhere.
func TestTheImageStartsEachOfItsPrograms(t *testing.T) {
	const controller, helper = host + "starts/runpool", host + "starts/runpool-helper"
	const suite = capsules + "/a_test.go"
	const unheld = capsules + ", since the programs of the image do not hold"
	for name, test := range map[string]struct {
		but    map[string]string
		want   []string
		code   code
		person bool // the machine is one that stays
	}{
		"all of them": {code: holds},
		"its capsules start on no machine of a person": {person: true, code: holds,
			want: []string{capsules + needsThrownAway}},
		"its programs do not do their work": {but: map[string]string{suite: aSuite + "func TestFails(t *testing.T) { t.Error(\"lost\") }\n"},
			want: []string{suite + ":10: TestFails: lost"}, code: broken},
		"the suite of its capsules leaves what it made": {but: map[string]string{suite: aSuite +
			"func TestLeaves(t *testing.T) { _ = os.WriteFile(\"../../../engine/networks/n\", nil, 0o600) }\n"},
			want: []string{capsules + ": its tests leave the network n"}, code: broken},
		"the controller is of another commit": {but: map[string]string{controller: `0 {"commit": "2222"}`},
			want: []string{`Dockerfile: /runpool of the image ended with 0 and did not say "\"` + thisCommit + `\""`, unheld}, code: broken},
		"a clean checkout gives another one": {but: map[string]string{"dist/other": "to come"},
			want: []string{"Dockerfile: the image is ONE, and a clean checkout of its commit gives OTHER"}, code: broken},
		"a clean checkout gives none":       {but: map[string]string{host + "go.fails": "it is full"}, code: stopped},
		"a clean checkout gets no iptables": {but: map[string]string{"dist/linux/arm64/runpool-tools/iptables": "-"}, code: stopped},
		"nobody made the image": {but: map[string]string{built: "-"},
			want: []string{"the image, since there is none: go run ./tools/build image makes it"}, code: partial},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				controller: `0 {"commit": "` + thisCommit + `"}`, helper: "79 usage: runpool-helper capsule",
				host + "starts/runpool-tools/iptables": "0 iptables v1.8.13 (nf_tables)", built: "to come",
				"dist/linux/amd64/runpool-tools/iptables": "", "dist/linux/arm64/runpool-tools/iptables": "",
				host + "networks/bridge": "", capsules + "/Dockerfile": "FROM example.test/job:1@sha256:cc\n",
				suite: aSuite + "func TestRules(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_IMAGE_CONTRACT\") != \"runpool-check:image\" {\n\t\tt.Error(os.Environ())\n\t}\n}\n",
			}
			maps.Copy(files, test.but)
			planted := engined(t, files)
			digests := map[string]string{}
			for file, program := range map[string]string{built: "runs", "dist/other": "runs too"} {
				if files[file] == "to come" {
					digests[file] = draw(t, planted.path(file), program)
				}
			}
			for n := range test.want {
				test.want[n] = strings.NewReplacer("ONE", digests[built], "OTHER", digests["dist/other"]).Replace(test.want[n])
			}
			read := 4
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("RUNNER_ENVIRONMENT", "github-hosted")
			if test.person {
				t.Setenv("GITHUB_ACTIONS", "")
				read = 3
			}
			v := judged(t, planted, "image")
			same(t, slices.Concat(shown(v.problems), v.left, v.waits), test.want...)
			if v.code() != test.code || test.code == holds && v.read != read || (v.err != nil) != (test.code == stopped) {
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
