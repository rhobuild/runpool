// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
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
	const controller, helper, tool = host + "starts/runpool", host + "starts/runpool-helper", host + "starts/runpool-tools/iptables"
	for name, test := range map[string]struct {
		but  map[string]string
		want []string
		err  string
		code code
	}{
		"all of them": {code: holds},
		"the controller is of another commit": {but: map[string]string{controller: `0 {"commit": "2222"}`},
			want: []string{`Dockerfile: /runpool of the image ended with 0 and did not say "\"` + thisCommit + `\""`}, code: broken},
		"the helper does not start": {but: map[string]string{helper: "127 exec format error"},
			want: []string{`Dockerfile: /runpool-helper of the image ended with 127 and did not say "usage: runpool-helper capsule"`}, code: broken},
		"the iptables says its version and fails": {but: map[string]string{tool: "1 iptables v1.8.13 (nf_tables)"},
			want: []string{`Dockerfile: /runpool-tools/iptables of the image ended with 1 and did not say "iptables v1.8.13 (nf_tables)"`}, code: broken},
		"the iptables is an older one": {but: map[string]string{tool: "0 iptables v1.8.11 (nf_tables)"},
			want: []string{`Dockerfile: /runpool-tools/iptables of the image ended with 0 and did not say "iptables v1.8.13 (nf_tables)"`}, code: broken},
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
			err: "the index has 0 images for linux/riscv64, and not one", code: stopped},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				controller: `0 {"commit": "` + thisCommit + `"}`, helper: "79 usage: runpool-helper capsule", tool: "0 iptables v1.8.13 (nf_tables)",
				built: "to come",
				"dist/linux/amd64/runpool-tools/iptables": "", "dist/linux/arm64/runpool-tools/iptables": "",
			}
			maps.Copy(files, test.but)
			planted := engined(t, files)
			if files[built] == "to come" {
				one, other := draw(t, planted.path(built), "runs"), draw(t, planted.path("dist/other"), "runs too")
				for n := range test.want {
					test.want[n] = strings.NewReplacer("ONE", one, "OTHER", other).Replace(test.want[n])
				}
			}
			v := judgeImage(t.Context(), planted, asked{})
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || test.code == holds && v.read != 3 || !strings.Contains(fmt.Sprint(v.err), test.err) {
				t.Errorf("it started %d programs and ended with %d, %v; want %d", v.read, v.code(), v.err, test.code)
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
