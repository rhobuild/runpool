// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// The machine that the stand-in of Docker says to be, and what it says of it.
const named = "29.10.1-overlay2-none-24.04-arm64"

var facts = cell.Facts{Cell: cell.Cell{Engine: "29.10.1", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "arm64"}, Cgroups: " by "}

const (
	aSuite = "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nvar _ = os.Args\n\n"
	// holdsThere passes only with the environment of the suites.
	holdsThere = aSuite + "func TestOne(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_DOCKER_CONTRACT\") != \"1\" || os.Getenv(\"CGO_ENABLED\") != \"0\" || " +
		"os.Getenv(\"DOCKER_HOST\") != \"\" {\n\t\tt.Error(os.Environ())\n\t}\n}\n"
	// leaves fails, skips, and puts a thing of each kind on the engine.
	leaves = aSuite + "func TestFails(t *testing.T) {\n\tfor _, name := range []string{\"containers/c\", \"networks/n\", \"volumes/v\"} {\n" +
		"\t\t_ = os.WriteFile(\"../../../engine/\"+name, nil, 0o600)\n\t}\n\tt.Error(1)\n}\n\nfunc TestSkips(t *testing.T) { t.Skip(\"no reason\") }\n"
)

// suited plants a tree with two suites, and judges it on the machine that is named.
func suited(t *testing.T, but map[string]string, flags ...string) (*tree, verdict) {
	t.Helper()
	files := published(map[string]string{
		"test/contract/capsule/a_test.go": aSuite + "func TestCapsule(t *testing.T) {}\n", "test/contract/docker/a_test.go": holdsThere,
		host + "context": "default", host + "containers/before": "", host + "networks/bridge": "", host + "volumes/before": "",
	})
	maps.Copy(files, but)
	if flags == nil { // the controller of this tree
		files[host+"controller/usr/local/bin/runpool"] = ofTheBuild
	}
	planted := engined(t, files)
	t.Setenv("DOCKER_CONTEXT", "another")
	t.Setenv("DOCKER_HOST", "")
	folders := waiting
	t.Cleanup(func() { waiting = folders })
	waiting = map[string]string{"test/contract/capsule": aDocker, "test/contract/docker": aDocker} // those of the planted tree
	ask, err := read(slices.Concat([]string{docker, "-cell", named}, flags))
	if err != nil {
		t.Fatal(err)
	}
	return planted, ask.checks[0].judge(t.Context(), planted, ask)
}

// The suites start the capsule that a release publishes, and the machine leaves a
// proof of those two images and of no other.
func TestTheSuitesJudgeTheImagesOfARelease(t *testing.T) {
	for _, test := range []struct {
		name   string
		flags  []string
		starts string
		proof  cell.Proof
	}{
		{"a change", nil, tagOf("capsule"), cell.Proof{Release: cell.Release{Commit: thisCommit}, Engine: facts}},
		{"a release", []string{"-controller", ready.Controller, "-capsule", ready.Capsule, "-version", ready.Version}, ready.Capsule,
			cell.Proof{Release: ready, Program: ofTheRelease, Engine: facts}},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted, v := suited(t, nil, test.flags...)
			if v.code() != holds || v.read != 2 {
				t.Errorf("it judged %d and ended with %d: %v %q %q", v.read, v.code(), v.err, shown(v.problems), v.left)
			}
			if starts, _ := here(planted.path(host + "tags/" + developed)); starts != test.starts {
				t.Errorf("the suites start %q, want %q", starts, test.starts)
			}
			if left, _ := proofOf(t, planted); left != test.proof {
				t.Errorf("it left %+v", left)
			}
		})
	}
}

// Nothing of a suite is lost behind the one beside it, and what did not hold leaves nothing
// that a release could take for a proof.
func TestEachThingThatASuiteLeavesIsTold(t *testing.T) {
	planted, v := suited(t, map[string]string{"test/contract/capsule/a_test.go": leaves, "test/contract/docker/a_test.go": "package a\n"})
	same(t, shown(v.problems), "test/contract/capsule/a_test.go:14: TestFails: 1",
		"test/contract/capsule: its tests leave the container c", "test/contract/capsule: its tests leave the network n",
		"test/contract/capsule: its tests leave the volume v")
	same(t, v.left, "test/contract/capsule/a_test.go:17: TestSkips was skipped: no reason", "test/contract/docker: there was nothing to judge")
	if left, there := proofOf(t, planted); there {
		t.Errorf("it left the proof %+v", left)
	}
}

// The suites make containers with every right, so none runs on a machine that nobody
// named, nor with a capsule that does not hold.
func TestNothingIsMadeOnAnotherMachine(t *testing.T) {
	for name, test := range map[string]struct {
		file, text string
		says       string
		code       code
	}{
		"another machine": {host + "platform", "linux/amd64", `this machine is not ` + named + `: the architecture is "amd64", and the name says "arm64"`, stopped},
		"no engine":       {host + "platform", "-", "every suite, since no engine of Docker answers: no daemon", partial},
		"an image that does not hold": {host + "capsule/usr/local/bin/capsule-supervisor", "-",
			"every suite, since the capsule that one of them starts does not hold", broken},
	} {
		t.Run(name, func(t *testing.T) {
			planted, v := suited(t, map[string]string{test.file: test.text, "test/contract/docker/a_test.go": leaves})
			said := strings.Join(v.left, "\n")
			if v.err != nil {
				said = v.err.Error()
			}
			if v.code() != test.code || said != test.says {
				t.Errorf("it ended with %d and says %s", v.code(), said)
			}
			if _, made := here(planted.path(host + "containers/c")); made {
				t.Error("a suite ran")
			}
		})
	}
}
