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

// left gives the artifacts of a release that every machine proved, after a change.
func left(t *testing.T, change func(machine cell.Cell, proof *cell.Proof)) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	for _, machine := range cell.All {
		proof := cell.Proof{Release: release, Engine: cell.Facts{Cell: machine, Kernel: "6.8", Runc: "1.3.3"}}
		if change != nil {
			change(machine, &proof)
		}
		text, err := json.Marshal(proof)
		if err != nil {
			t.Fatal(err)
		}
		files[machine.Artifact()+"/"+cell.ProofFile] = &fstest.MapFile{Data: text}
	}
	return files
}

// told reads a statement as somebody outside does, by the names of its JSON.
func told(t *testing.T, text []byte) (all map[string]any) {
	t.Helper()
	if err := json.Unmarshal(text, &all); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return all
}

func TestAStatementHasEachEngineAndBothImages(t *testing.T) {
	text, err := stated(release, cell.All, left(t, nil), GitHub{})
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
}

func TestAReleaseWithAnEngineMissingIsRefused(t *testing.T) {
	first, second := cell.All[0], cell.All[1]
	of := func(change func(*cell.Proof)) fs.FS {
		return left(t, func(machine cell.Cell, proof *cell.Proof) {
			if machine == second {
				change(proof)
			}
		})
	}
	without, more, another := left(t, nil), left(t, nil), left(t, nil)
	delete(without, second.Artifact()+"/"+cell.ProofFile)
	more["engine-of-nobody/"+cell.ProofFile] = more[first.Artifact()+"/"+cell.ProofFile]
	another[second.Artifact()+"/"+cell.ProofFile] = &fstest.MapFile{Data: []byte(`{"commit": "a", "judged": true}`)}
	for name, test := range map[string]struct {
		proofs fs.FS
		want   string
	}{
		"an engine is missing":         {without, "a machine left no proof: open " + second.Artifact()},
		"one is there twice":           {of(func(p *cell.Proof) { p.Engine.Cell = first }), "the proof of " + second.String() + " was left by " + first.String()},
		"one judged another image":     {of(func(p *cell.Proof) { p.Controller = release.Capsule }), second.String() + " judged "},
		"one judged a change":          {of(func(p *cell.Proof) { p.Release = cell.Release{Commit: release.Commit} }), second.String() + " judged "},
		"one judged another commit":    {of(func(p *cell.Proof) { p.Commit = "2222" }), second.String() + " judged "},
		"a proof is of no machine":     {more, "engine-of-nobody is the proof of no machine"},
		"a proof is of another form":   {another, "read " + second.Artifact() + "/" + cell.ProofFile + `: json: unknown field "judged"`},
		"no machine left anything":     {fstest.MapFS{}, "a machine left no proof: open " + first.Artifact()},
		"the folder is not even there": {os.DirFS(filepath.Join(t.TempDir(), "none")), ""},
	} {
		t.Run(name, func(t *testing.T) {
			text, err := stated(release, cell.All, test.proofs, GitHub{})
			if err == nil || text != nil || !strings.HasPrefix(err.Error(), test.want) {
				t.Errorf("it gives %s and %v, want %s", text, err, test.want)
			}
		})
	}
}

// A statement of a release that names no image would hold for a change.
func TestAStatementIsOfTwoImagesByTheirDigest(t *testing.T) {
	change := cell.Release{Commit: release.Commit}
	proofs := left(t, func(_ cell.Cell, proof *cell.Proof) { proof.Release = change })
	if text, err := stated(change, cell.All, proofs, GitHub{}); err == nil {
		t.Errorf("it gives %s", text)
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
		text, err := stated(release, cell.All, left(t, nil), test.had)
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
