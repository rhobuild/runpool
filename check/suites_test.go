// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/check/cell"
	"github.com/rhobuild/runpool/v2/check/faults"
)

// The machine that the stand-in of Docker says to be.
const named = "29.10.1-overlay2-none-24.04-arm64"

const (
	builds = "package main\n\nimport \"os\"\n\nfunc main() {\n\tfor _, name := range []string{\"runpool\", \"capsule-supervisor\"} {\n" +
		"\t\t_ = os.MkdirAll(\"dist/linux/arm64\", 0o700)\n\t\t_ = os.WriteFile(\"dist/linux/arm64/\"+name, []byte(\"\\x7fELF \"+name), 0o600)\n\t}\n" +
		"\tprintln(\"dist/linux/arm64\")\n}\n"
	aSuite = "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\ta \"example.test/a\"\n)\n\n"
	// holdsThere passes only with the environment of the suites.
	holdsThere = aSuite + "func TestOne(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_DOCKER_CONTRACT\") != \"1\" || os.Getenv(\"CGO_ENABLED\") != \"0\" || " +
		"os.Getenv(\"DOCKER_HOST\") != \"\" {\n\t\tt.Error(os.Environ())\n\t}\n\tif a.One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n"
	// startsTheCapsule passes only when its image has the name that a program gives it.
	startsTheCapsule = aSuite + "func TestCapsule(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CAPSULE_CONTRACT\") != \"1\" {\n\t\tt.Error(os.Environ())\n\t}\n" +
		"\tif _, err := os.Stat(\"../../../engine/tags/runpool-capsule:dev\"); err != nil {\n\t\tt.Error(err)\n\t}\n\t_ = a.One()\n}\n"
	leaves = aSuite + "func TestFails(t *testing.T) {\n\tfor _, name := range []string{\"containers/c\", \"networks/n\", \"volumes/v\"} {\n" +
		"\t\t_ = os.WriteFile(\"../../../engine/\"+name, nil, 0o600)\n\t}\n\tt.Error(a.One())\n}\n\nfunc TestSkips(t *testing.T) { t.Skip(\"no reason\") }\n"
	// breaks puts a file where the stand-in has its volumes, so it cannot list them.
	breaks = aSuite + "func TestOne(t *testing.T) {\n\t_ = os.RemoveAll(\"../../../engine/volumes\")\n" +
		"\tif err := os.WriteFile(\"../../../engine/volumes\", nil, 0o600); err != nil || a.One() != 1 {\n\t\tt.Error(err)\n\t}\n}\n"
)

// suited plants a tree with the two suites, on the machine that is named. The go
// command is the real one, and the docker command never is.
func suited(t *testing.T, but map[string]string) *tree {
	t.Helper()
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n", "a.go": "package a\n\nfunc One() int { return 1 }\n", "build/main.go": builds,
		"test/contract/capsule/a_test.go": startsTheCapsule, "test/contract/docker/a_test.go": holdsThere,
		host + "context": "default", host + "containers/before": "", host + "networks/bridge": "", host + "volumes/before": "",
	}
	maps.Copy(files, but)
	planted := engined(t, files)
	bin := os.Getenv("PATH")
	if err := os.Remove(filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(command, filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_CONTEXT", "another")
	t.Setenv("DOCKER_HOST", "")
	list, folders := faults.Engine, waiting
	t.Cleanup(func() { faults.Engine, waiting = list, folders })
	waiting = map[string]string{"test/contract/capsule": aDocker, "test/contract/docker": aDocker} // those of the planted tree
	faults.Engine = []faults.Fault{{Name: "two", File: "a.go", Old: "return 1", New: "return 2", Test: "TestOne", In: "test/contract/docker"}}
	return planted
}

func onDocker(t *testing.T, planted *tree) verdict {
	t.Helper()
	ask, err := read([]string{docker, "-cell", named})
	if err != nil {
		t.Fatal(err)
	}
	return judgeDocker(t.Context(), planted, ask)
}

func TestTheSuitesRunOnTheMachineThatIsNamed(t *testing.T) {
	v := onDocker(t, suited(t, nil))
	if v.code() != holds || v.read != 3 { // a test of each suite, and the fault
		t.Errorf("it judged %d and ended with %d: %v %q %q", v.read, v.code(), v.err, shown(v.problems), v.left)
	}
}

// Nothing of a suite is lost behind the one beside it: neither a test that skips, nor
// a suite with no test, nor what one leaves, nor a fault that no test refuses.
func TestEachThingThatASuiteLeavesIsTold(t *testing.T) {
	planted := suited(t, map[string]string{
		"test/contract/capsule/a_test.go": leaves,
		"test/contract/docker/a_test.go":  strings.Replace(holdsThere, "a.One() != 1", "a.One() == 0", 1),
		"test/other/a_test.go":            "package a\n",
	})
	waiting["test/other"] = aDocker
	v := onDocker(t, planted)
	same(t, shown(v.problems), "test/contract/capsule/a_test.go:14: TestFails: 1",
		"test/contract/capsule: its tests leave the container c", "test/contract/capsule: its tests leave the network n",
		"test/contract/capsule: its tests leave the volume v", "a.go:3: the fault “two”: TestOne passes with it")
	same(t, v.left, "test/contract/capsule/a_test.go:17: TestSkips was skipped: no reason", "test/other: there was nothing to judge")
	if v.code() != broken || v.err != nil {
		t.Errorf("it ended with %d: %v", v.code(), v.err)
	}
}

// What the last suite left is not known when the engine does not list it, and then the
// call does not say that all holds.
func TestWhatNobodyCouldListIsNotHeld(t *testing.T) {
	v := onDocker(t, suited(t, map[string]string{"test/contract/docker/a_test.go": breaks}))
	if v.code() != stopped || v.err == nil || !strings.HasPrefix(v.err.Error(), "docker volume ls --format {{.Name}} ended with 1") {
		t.Errorf("it ended with %d: %v %q", v.code(), v.err, shown(v.problems))
	}
}

// What no suite may touch is a machine that nobody named.
func TestNothingIsMadeOnAnotherMachine(t *testing.T) {
	for _, test := range []struct {
		name  string
		but   map[string]string
		left  []string
		err   string
		code  code
		calls string // of the docker command, and each only reads but for the last two cases
	}{
		{name: "another machine", but: map[string]string{host + "platform": "linux/amd64"}, code: stopped, calls: "version version info",
			err: "this machine is not " + named + `: the architecture is "amd64", and the name says "arm64"`},
		{name: "an engine with no word for its store", but: map[string]string{host + "info": `{"Driver": "vfs"}`}, code: stopped, calls: "version version info",
			err: `the engine keeps its images by "vfs", and no name has a word for that`},
		{name: "no engine", but: map[string]string{host + "platform": "-"}, code: partial, calls: "version",
			left: []string{"every suite, since no engine of Docker answers: no daemon"}},
		{name: "an image that does not hold", but: map[string]string{host + "capsule/usr/local/bin/capsule-supervisor": "-"}, code: broken,
			calls: "version version info version pull build build run", left: []string{"every suite, since the capsule that one of them starts does not hold"}},
		{name: "a capsule that gets no name", but: map[string]string{host + "tag.fails": "it is full"}, code: stopped,
			calls: "version version info version pull build build run tag", err: "docker tag runpool-check:capsule " + developed + " ended with 1: it is full"},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := suited(t, test.but)
			v := onDocker(t, planted)
			same(t, v.left, test.left...)
			if v.code() != test.code || v.err != nil && v.err.Error() != test.err || v.err == nil && test.err != "" {
				t.Errorf("it ended with %d: %v", v.code(), v.err)
			}
			calls, _ := here(planted.path(host + "calls"))
			if got := strings.Join(strings.Fields(calls), " "); got != test.calls {
				t.Errorf("it asked Docker for %s", got)
			}
		})
	}
}

// A suite that looks at a switch of the command is run by it. One that the list gives
// to another call skips in every call, and none of them fails.
func TestEachSuiteThatAsksForAnEngineIsRun(t *testing.T) {
	var ask, run []string
	err := filepath.WalkDir("../test", func(name string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(name, "_test.go") {
			return err
		}
		text, err := os.ReadFile(name)
		for _, one := range besideDocker.environment {
			variable, _, _ := strings.Cut(one, "=")
			if strings.Contains(string(text), "os.Getenv(\""+variable+"\")") {
				ask = append(ask, strings.TrimPrefix(filepath.ToSlash(filepath.Dir(name)), "../"))
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for folder, needs := range waiting {
		if needs == aDocker {
			run = append(run, folder)
		}
	}
	slices.Sort(ask)
	slices.Sort(run)
	same(t, run, slices.Compact(ask)...)
}

func TestACallOfDockerNamesItsMachine(t *testing.T) {
	a, err := read([]string{docker, "-cell", named})
	if err != nil || len(a.checks) != 1 || a.checks[0].name != docker || a.machine.String() != named {
		t.Errorf("it asks for %v on %s: %v", a.checks, a.machine, err)
	}
	for args, want := range map[string]string{
		"docker":              "docker needs -cell NAME, the machine that it runs on: it makes containers with every right there. The names are [" + cell.All[0].String(),
		"docker -cell":        "flag needs an argument: -cell",
		"docker -cell mine":   `no machine has the name "mine", and these are the names: [` + cell.All[0].String(),
		"docker images":       `docker takes nothing but -cell NAME, and this is "images"`,
		"images docker":       "docker is asked for alone",
		"docker -run TestOne": "flag provided but not defined: -run",
	} {
		if a, err := read(strings.Fields(args)); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s asks for %v: %v", args, a.checks, err)
		}
	}
	if a, err := read([]string{docker, "-h"}); err != nil || !a.help {
		t.Errorf("it gives no help: %v", err)
	}
}
