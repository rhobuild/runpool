// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

var (
	controller = "example.test/controller@sha256:" + strings.Repeat("c", 64)
	capsule    = "example.test/capsule@sha256:" + strings.Repeat("d", 64)
	release    = cell.Release{Version: "v2.0.0", Commit: "1111", Controller: controller, Capsule: capsule}

	first    = cell.Cell{Engine: "29.10.2", Store: "containerd", Isolation: "none", System: "26.04", Architecture: "amd64"}
	second   = cell.Cell{Engine: "29.10.1", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "arm64"}
	machines = []cell.Cell{first, second}
	// ofGitHub is the engine that the end-to-end workload found there.
	ofGitHub = cell.Cell{Engine: "29.4.3", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "amd64"}
)

// proofs are what a release that was proved whole on some machines left, by the name of
// each artifact. The program of an architecture has its name as its sum.
func proofs(machines []cell.Cell) map[string]cell.Proof {
	all := map[string]cell.Proof{cell.EndToEnd: {Release: release, Engine: cell.Facts{Cell: ofGitHub, Kernel: "6.17"}}}
	for _, machine := range machines {
		all[machine.Artifact()] = cell.Proof{Release: release, Program: machine.Architecture, Engine: cell.Facts{Cell: machine, Kernel: "6.8"}}
	}
	return all
}

// left gives those proofs as a run leaves them.
func left(t *testing.T, all map[string]cell.Proof) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	for name, proof := range all {
		text, err := json.Marshal(proof)
		if err != nil {
			t.Fatal(err)
		}
		files[name+"/"+cell.ProofFile] = &fstest.MapFile{Data: text}
	}
	return files
}

// whole is all that the run of a release left.
func whole(t *testing.T) found {
	t.Helper()
	both := []string{"arm64", "amd64"}
	return found{proofs: left(t, proofs(machines)), platforms: map[string][]string{"controller": both, "capsule": both},
		files:  map[string]string{program + "amd64": "amd64", program + "arm64": "arm64", "checksums.txt": "ee"},
		github: GitHub{"a/suite", &Run{URL: "https://example.test/7", Commit: "2222", Conclusion: "failure", Started: "2026-12-21T06:00:00Z"}}}
}

// TestAStatementHasWhatProvedARelease holds the file as somebody outside reads it.
func TestAStatementHasWhatProvedARelease(t *testing.T) {
	has := whole(t)
	has.proofs = left(t, proofs(machines[:1]))
	has.platforms = map[string][]string{"controller": {"amd64"}, "capsule": {"amd64"}}
	has.files = map[string]string{program + "amd64": "amd64"}
	text, err := stated(release, machines[:1], has)
	var got bytes.Buffer
	if err := errors.Join(err, json.Compact(&got, text)); err != nil {
		t.Fatal(err)
	}
	want := `{"version":"v2.0.0","commit":"1111","controller_image":"` + controller + `","capsule_image":"` + capsule + `",` +
		`"engines":[{"machine":{"engine":"29.10.2","store":"containerd","isolation":"none","system":"26.04","architecture":"amd64"},` +
		`"kernel":"6.8","containerd":"","runc":"","cgroups":""}],` +
		`"end_to_end":{"machine":{"engine":"29.4.3","store":"overlay2","isolation":"none","system":"24.04","architecture":"amd64"},` +
		`"kernel":"6.17","containerd":"","runc":"","cgroups":""},` +
		`"files":{"runpool-linux-amd64":"amd64"},` +
		`"github":{"simulated":"a/suite","real":{"url":"https://example.test/7","commit":"2222","conclusion":"failure","started":"2026-12-21T06:00:00Z"}}}`
	if got.String() != want {
		t.Errorf("it gives\n%s\nwant\n%s", got.String(), want)
	}
}

// TestAReleaseThatIsNotProvedWholeIsRefused: the image or the program of somebody would
// be one that no machine judged.
func TestAReleaseThatIsNotProvedWholeIsRefused(t *testing.T) {
	proof := func(of string, change func(*cell.Proof)) func(map[string]cell.Proof, *found) {
		return func(all map[string]cell.Proof, _ *found) {
			one := all[of]
			change(&one)
			all[of] = one
		}
	}
	for name, test := range map[string]struct {
		change func(map[string]cell.Proof, *found)
		want   string
	}{
		"a machine is missing":     {func(all map[string]cell.Proof, _ *found) { delete(all, second.Artifact()) }, "a proof is missing: open " + second.Artifact()},
		"a machine is there twice": {proof(second.Artifact(), func(p *cell.Proof) { p.Engine.Cell = first }), "was left by " + first.String()},
		"it judged another image":  {proof(second.Artifact(), func(p *cell.Proof) { p.Controller = capsule }), second.Artifact() + " is of "},
		"it found another program": {proof(second.Artifact(), func(p *cell.Proof) { p.Program = "ff" }), "runpool-linux-arm64 is not the program"},
		"nobody has the program": {func(all map[string]cell.Proof, has *found) {
			proof(second.Artifact(), func(p *cell.Proof) { p.Program = "" })(all, has)
			delete(has.files, program+"arm64")
		}, "runpool-linux-arm64 is not the program"},
		"a proof is of no machine": {func(all map[string]cell.Proof, _ *found) { all["engine-of-nobody"] = all[first.Artifact()] }, "engine-of-nobody is the proof of no machine"},
		"no job of GitHub ran":     {func(all map[string]cell.Proof, _ *found) { delete(all, cell.EndToEnd) }, "a proof is missing: open " + cell.EndToEnd},
		"an image is for one more": {func(_ map[string]cell.Proof, has *found) {
			has.platforms["controller"] = []string{"amd64", "arm64", "riscv64"}
		}, "the image of the controller is for "},
		"a program is for one more": {func(_ map[string]cell.Proof, has *found) { has.files[program+"riscv64"] = "cc" }, "runpool-linux-riscv64 is for no machine"},
	} {
		all, has := proofs(machines), whole(t)
		test.change(all, &has)
		has.proofs = left(t, all)
		if text, err := stated(release, machines, has); err == nil || text != nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: it gives %s and %v, want %s", name, text, err, test.want)
		}
	}
}

// TestOnlyWhatTheStatementNamesIsPublished: the job that publishes takes the images, the
// files and the statement from others.
func TestOnlyWhatTheStatementNamesIsPublished(t *testing.T) {
	for name, test := range map[string]struct {
		change func(says *Statement, of *cell.Release, files map[string]string)
		want   string
	}{
		"all of it":       {func(*Statement, *cell.Release, map[string]string) {}, ""},
		"another capsule": {func(_ *Statement, of *cell.Release, _ map[string]string) { of.Capsule = controller }, "the statement is of "},
		"no tag":          {func(says *Statement, of *cell.Release, _ map[string]string) { says.Version, of.Version = "", "" }, "a release has a version"},
		"a capsule by its tag": {func(says *Statement, of *cell.Release, _ map[string]string) {
			says.Capsule, of.Capsule = "a/b:v2", "a/b:v2"
		}, "is no image by its digest"},
		"no proof of a machine":  {func(says *Statement, _ *cell.Release, _ map[string]string) { says.Engines = says.Engines[1:] }, "the statement has the machines "},
		"no job of GitHub":       {func(says *Statement, _ *cell.Release, _ map[string]string) { says.EndToEnd = cell.Facts{} }, "no end-to-end workload"},
		"a program that changed": {func(_ *Statement, _ *cell.Release, files map[string]string) { files[program+"amd64"] = "ff" }, "the statement has the files "},
	} {
		has := whole(t)
		text, err := stated(release, machines, has)
		if err != nil {
			t.Fatal(err)
		}
		var says Statement
		if err := decode(text, &says); err != nil {
			t.Fatal(err)
		}
		of, files := release, maps.Clone(has.files)
		test.change(&says, &of, files)
		if text, err = json.Marshal(says); err != nil {
			t.Fatal(err)
		}
		err = verified(text, of, machines, files)
		if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: it says %v, want %s", name, err, test.want)
		}
	}
}
