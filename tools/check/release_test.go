// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// thisCommit is the one that the stand-in of git gives.
const thisCommit = "1111111111111111111111111111111111111111"

// ready is a release whose images the planted registry has.
var ready = cell.Release{
	Version:    "v2.0.0",
	Commit:     thisCommit,
	Controller: "example.test/controller@sha256:" + strings.Repeat("c", 64),
	Capsule:    "example.test/capsule@sha256:" + strings.Repeat("d", 64),
}

// ofTheRelease is the SHA-256 of the program that published gives the controller, as
// sha256sum gives it.
const ofTheRelease = "4b39ce6074d531fb2b47010d37bba4113569ff6e978e42677fc6a3d20f1aea4b"

// published gives the images of the release, but for some files. The controller has other
// bytes than the one that this tree compiles, which has no tag and no capsule.
func published(but map[string]string) map[string]string {
	files := map[string]string{
		host + "controller.version":               ready.Version,
		host + "controller.says":                  `{"commit": "` + ready.Commit + `", "capsule_image": "` + ready.Capsule + `", "go": "go1"}`,
		host + "controller/usr/local/bin/runpool": "\x7fELF of the release",
	}
	maps.Copy(files, but)
	return files
}

func TestAnImageOfAReleaseIsOfThisTree(t *testing.T) {
	for name, test := range map[string]struct {
		file, text string // the one that is another
		want       string
	}{
		"the controller is of another version": {host + "controller.version", "v2.0.1",
			ready.Controller + ": the image is not the release v2.0.0: this program is v2.0.1"},
		"a shell is in the one of the controller": {host + "controller/bin/sh", "\x7fELF a shell",
			ready.Controller + ": the image has a program beside its own: /bin/sh"},
		"the controller is of another commit": {host + "controller.says", `{"commit": "2222", "capsule_image": "` + ready.Capsule + `"}`,
			ready.Controller + `: the image is of the commit "2222", and this tree is ` + thisCommit},
		"the controller starts another capsule": {host + "controller.says", `{"commit": "` + thisCommit + `", "capsule_image": "a"}`,
			ready.Controller + `: the image starts the capsule "a", and the release has ` + ready.Capsule},
		"the supervisor is another one": {host + "capsule/usr/local/bin/capsule-supervisor", "\x7fELF an older one",
			ready.Capsule + ": /usr/local/bin/capsule-supervisor of the image is not the program that this tree compiles"},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, published(map[string]string{test.file: test.text}))
			_, v := planted.released(t.Context(), "linux/arm64", ready)
			if got := strings.Join(shown(v.problems), "\n"); got != test.want || v.err != nil {
				t.Errorf("it ended with %v, and says %s", v.err, got)
			}
			if left := containers(t, planted); left != nil {
				t.Errorf("it left %v", left)
			}
		})
	}
}

// proofOf reads what the call left for the release, and gives nothing when it left none.
func proofOf(t *testing.T, planted *tree) (left cell.Proof, there bool) {
	t.Helper()
	text, err := os.ReadFile(planted.path("dist/" + cell.ProofFile))
	if errors.Is(err, fs.ErrNotExist) {
		return left, false
	}
	if err == nil {
		err = json.Unmarshal(text, &left)
	}
	if err != nil {
		t.Fatal(err)
	}
	return left, true
}
