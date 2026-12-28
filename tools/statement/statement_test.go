// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

var release = cell.Release{
	Version:    "v2.0.0",
	Commit:     "1111111111111111111111111111111111111111",
	Controller: "example.test/controller@sha256:" + strings.Repeat("c", 64),
	Capsule:    "example.test/capsule@sha256:" + strings.Repeat("d", 64),
}

// published are the files of that release, by their SHA-256.
var published = map[string]string{"runpool-linux-amd64": "aa", "runpool-linux-arm64": "bb", "checksums.txt": "ee"}

// ofGitHub is the engine that the end-to-end workload found there.
var ofGitHub = cell.Facts{Cell: cell.Cell{Engine: "29.4.3", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "amd64"}, Kernel: "6.17"}

// left gives the artifacts of a release that was proved whole, after a change of the
// proof with one name.
func left(t *testing.T, of string, change func(proof *cell.Proof)) fstest.MapFS {
	t.Helper()
	proofs := map[string]cell.Proof{cell.EndToEnd: {Release: release, Engine: ofGitHub}}
	for _, machine := range cell.All {
		proofs[machine.Artifact()] = cell.Proof{Release: release, Program: published[program+machine.Architecture],
			Engine: cell.Facts{Cell: machine, Kernel: "6.8", Runc: "1.3.3"}}
	}
	files := fstest.MapFS{}
	for name, proof := range proofs {
		if name == of {
			change(&proof)
		}
		text, err := json.Marshal(proof)
		if err != nil {
			t.Fatal(err)
		}
		files[name+"/"+cell.ProofFile] = &fstest.MapFile{Data: text}
	}
	return files
}

// whole is what the run of that release left.
func whole(t *testing.T) found {
	t.Helper()
	both := []string{"arm64", "amd64"}
	return found{proofs: left(t, "", nil), platforms: map[string][]string{"controller": both, "capsule": both}, files: published}
}

// told reads a statement as somebody outside does, by the names of its JSON.
func told(t *testing.T, text []byte) (all map[string]any) {
	t.Helper()
	if err := json.Unmarshal(text, &all); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return all
}

func TestAStatementHasWhatProvedARelease(t *testing.T) {
	text, err := stated(release, cell.All, whole(t))
	if err != nil {
		t.Fatal(err)
	}
	says := told(t, text)
	for name, want := range map[string]string{"version": release.Version, "commit": release.Commit,
		"controller_image": release.Controller, "capsule_image": release.Capsule} {
		if says[name] != want {
			t.Errorf("its %s is %v, want %s", name, says[name], want)
		}
	}
	engines, _ := says["engines"].([]any)
	if len(engines) != len(cell.All) {
		t.Fatalf("it has %d engines, and there are %d machines", len(engines), len(cell.All))
	}
	first := cell.All[0]
	want := map[string]any{"kernel": "6.8", "containerd": "", "runc": "1.3.3", "cgroups": "", "machine": map[string]any{"engine": first.Engine,
		"store": first.Store, "isolation": first.Isolation, "system": first.System, "architecture": first.Architecture}}
	if !reflect.DeepEqual(engines[0], want) {
		t.Errorf("the first engine is %v, want %v", engines[0], want)
	}
	if machine, _ := says["end_to_end"].(map[string]any); machine["kernel"] != ofGitHub.Kernel {
		t.Errorf("the end-to-end workload ran on %v", says["end_to_end"])
	}
	if want := map[string]any{"runpool-linux-amd64": "aa", "runpool-linux-arm64": "bb", "checksums.txt": "ee"}; !reflect.DeepEqual(says["files"], want) {
		t.Errorf("its files are %v, want %v", says["files"], want)
	}
	if err := verified(text, release, cell.All, published); err != nil {
		t.Errorf("what it says is refused: %v", err)
	}
}

func TestAReleaseWithAProofMissingIsRefused(t *testing.T) {
	first, second := cell.All[0], cell.All[1]
	of := func(change func(*cell.Proof)) fs.FS { return left(t, second.Artifact(), change) }
	job := func(change func(*cell.Proof)) fs.FS { return left(t, cell.EndToEnd, change) }
	without, more, another, noJob := left(t, "", nil), left(t, "", nil), left(t, "", nil), left(t, "", nil)
	delete(without, second.Artifact()+"/"+cell.ProofFile)
	delete(noJob, cell.EndToEnd+"/"+cell.ProofFile)
	more["engine-of-nobody/"+cell.ProofFile] = more[first.Artifact()+"/"+cell.ProofFile]
	another[second.Artifact()+"/"+cell.ProofFile] = &fstest.MapFile{Data: []byte(`{"commit": "a", "judged": true}`)}
	for name, test := range map[string]struct {
		proofs fs.FS
		want   string
	}{
		"an engine is missing":         {without, "a proof is missing: open " + second.Artifact()},
		"one is there twice":           {of(func(p *cell.Proof) { p.Engine.Cell = first }), "the proof of " + second.String() + " was left by " + first.String()},
		"one judged another image":     {of(func(p *cell.Proof) { p.Controller = release.Capsule }), second.Artifact() + " is of "},
		"one judged a change":          {of(func(p *cell.Proof) { p.Release = cell.Release{Commit: release.Commit} }), second.Artifact() + " is of "},
		"one judged another commit":    {of(func(p *cell.Proof) { p.Commit = "2222" }), second.Artifact() + " is of "},
		"one found another program":    {of(func(p *cell.Proof) { p.Program = "ff" }), "runpool-linux-arm64 is not the program that " + second.String()},
		"one looked at no program":     {of(func(p *cell.Proof) { p.Program = "" }), "runpool-linux-arm64 is not the program that " + second.String()},
		"a proof is of no machine":     {more, "engine-of-nobody is the proof of no machine"},
		"a proof is of another form":   {another, "read " + second.Artifact() + "/" + cell.ProofFile + `: json: unknown field "judged"`},
		"no job of GitHub ran":         {noJob, "a proof is missing: open " + cell.EndToEnd},
		"a job ran with another image": {job(func(p *cell.Proof) { p.Capsule = release.Controller }), cell.EndToEnd + " is of "},
		"a job ran for no release":     {job(func(p *cell.Proof) { p.Version = "" }), cell.EndToEnd + " is of "},
		"no machine left anything":     {fstest.MapFS{}, "a proof is missing: open " + first.Artifact()},
		"the folder is not even there": {os.DirFS(filepath.Join(t.TempDir(), "none")), ""},
	} {
		t.Run(name, func(t *testing.T) {
			has := whole(t)
			has.proofs = test.proofs
			text, err := stated(release, cell.All, has)
			if err == nil || text != nil || !strings.HasPrefix(err.Error(), test.want) {
				t.Errorf("it gives %s and %v, want %s", text, err, test.want)
			}
		})
	}
}

// What a release publishes for an architecture has a machine that judged it, or nothing
// would say that nobody did.
func TestNothingIsPublishedForAnArchitectureThatNoMachineHas(t *testing.T) {
	three, both := []string{"amd64", "arm64", "riscv64"}, []string{"amd64", "arm64"}
	for name, test := range map[string]struct {
		change func(*found)
		want   string
	}{
		"the controller has one more": {func(f *found) { f.platforms = map[string][]string{"controller": three, "capsule": both} }, "the image of the controller is for [amd64 arm64 riscv64]"},
		"the capsule has one less":    {func(f *found) { f.platforms = map[string][]string{"controller": both, "capsule": {"amd64"}} }, "the image of the capsule is for [amd64], and"},
		"nobody read those of one":    {func(f *found) { f.platforms = map[string][]string{"controller": both, "capsule": nil} }, "the image of the capsule is for [], and"},
		"a program is of another one": {func(f *found) {
			f.files = map[string]string{program + "amd64": "aa", program + "arm64": "bb", program + "riscv64": "cc"}
		}, "runpool-linux-riscv64 is for no machine"},
		"a machine has no program": {func(f *found) { f.files = map[string]string{program + "amd64": "aa"} }, "runpool-linux-arm64 is not the program that"},
		"nobody has any program": {func(f *found) {
			f.files, f.proofs = nil, left(t, cell.All[0].Artifact(), func(p *cell.Proof) { p.Program = "" })
		}, "runpool-linux-amd64 is not the program that " + cell.All[0].String()},
	} {
		has := whole(t)
		test.change(&has)
		if text, err := stated(release, cell.All, has); err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%s: it gives %s and %v, want %s", name, text, err, test.want)
		}
	}
}

// A statement of a release that names no image would hold for a change.
func TestAStatementIsOfTwoImagesByTheirDigest(t *testing.T) {
	if text, err := stated(cell.Release{Commit: release.Commit}, nil, whole(t)); err == nil || !strings.HasPrefix(err.Error(), "a release has a version") {
		t.Errorf("it gives %s and %v", text, err)
	}
}

func TestTheStatementNamesTheGitHubItHad(t *testing.T) {
	last := &Run{URL: "https://example.test/runs/1", Commit: "2222", Conclusion: "failure", Started: "2026-12-21T06:00:00Z"}
	run := map[string]any{"url": last.URL, "commit": last.Commit, "conclusion": last.Conclusion, "started": last.Started}
	for name, test := range map[string]struct {
		had  GitHub
		want map[string]any
	}{
		"both":                {GitHub{"test/suite/github", last}, map[string]any{"simulated": "test/suite/github", "real": run}},
		"the simulated alone": {GitHub{"test/suite/github", nil}, map[string]any{"simulated": "test/suite/github", "real": nil}},
		"the real alone":      {GitHub{"", last}, map[string]any{"simulated": "", "real": run}},
		"none":                {GitHub{}, map[string]any{"simulated": "", "real": nil}},
	} {
		has := whole(t)
		has.github = test.had
		text, err := stated(release, cell.All, has)
		if err != nil {
			t.Fatal(err)
		}
		if got := told(t, text)["github"]; !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: it says %v, want %v", name, got, test.want)
		}
	}
}

// TestTheSuiteAgainstTheSimulatedGitHubIsNamed: a statement that says that there is
// none is true only until a suite outside the simulator starts it. The tests of what
// asks the real GitHub start it too. They try that instrument and nothing of Runpool, so
// they are no evidence for a release.
func TestTheSuiteAgainstTheSimulatedGitHubIsNamed(t *testing.T) {
	const simulator = "internal/githubactions/simulator"
	instrument := []string{"test/contract/githubactions/place/live", "test/contract/githubactions/questions"}
	var suites []string
	reached := false // the simulator itself, or the walk saw another tree
	err := filepath.WalkDir("../..", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			return err
		}
		text, err := os.ReadFile(name)
		folder := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(name)), "../../")
		reached = reached || folder == simulator
		if strings.Contains(string(text), `"github.com/rhobuild/runpool/v2/`+simulator+`"`) && folder != simulator && !slices.Contains(instrument, folder) {
			suites = append(suites, folder)
		}
		return err
	})
	if err != nil || !reached {
		t.Fatalf("the tests of %s were not read: %v", simulator, err)
	}
	if named := slices.Contains(suites, simulated); !named && (simulated != "" || len(suites) > 0) {
		t.Errorf("the statement names %q, and what starts the simulator is in %q", simulated, suites)
	}
}
