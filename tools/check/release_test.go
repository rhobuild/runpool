// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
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

// says is what the controller of that release says of itself.
var says = map[string]string{
	host + "controller.version": ready.Version,
	host + "controller.says":    `{"commit": "` + ready.Commit + `", "capsule_image": "` + ready.Capsule + `", "go": "go1"}`,
	// It is not the one that this tree compiles, since a build without a tag and a
	// capsule has other bytes.
	host + "controller/usr/local/bin/runpool": "\x7fELF of the release",
}

// ofTheRelease is the SHA-256 of that program, as sha256sum gives it.
const ofTheRelease = "4b39ce6074d531fb2b47010d37bba4113569ff6e978e42677fc6a3d20f1aea4b"

// published plants an engine and the images of the release in its registry, but for
// some files.
func published(but map[string]string) map[string]string {
	files := maps.Clone(says)
	maps.Copy(files, but)
	return files
}

// The programs of an image have the version of its tag. A computer that compiled the
// commit before the tag was there has another version of it in its cache.
func TestAProgramHasTheTagOfItsCommit(t *testing.T) {
	t.Setenv("GOMODCACHE", t.TempDir())
	const builder = `// Command build puts one program in dist/.
package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	out, err := exec.Command("go", "build", "-buildvcs=true", "-o", "dist/a", "./a").CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s", out)
		os.Exit(1)
	}
}
`
	planted := plant(t, map[string]string{".gitignore": "dist\n", "go.mod": "module example.test/a\n\ngo 1.27\n",
		"tools/build/main.go": builder, "a/main.go": "package main\n\nfunc main() {}\n"})
	git := func(args ...string) {
		if _, err := planted.run(t.Context(), []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		}, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	version := func() string {
		if _, wrong, err := planted.compile(t.Context()); len(wrong) > 0 || err != nil {
			t.Fatal(wrong, err)
		}
		is, err := buildinfo.ReadFile(planted.path("dist/a"))
		if err != nil {
			t.Fatal(err)
		}
		return is.Main.Version
	}
	git("init", "--quiet")
	git("add", "--all")
	git("commit", "--quiet", "--message", "a release")
	if before := version(); !strings.HasPrefix(before, "v0.0.0-") {
		t.Errorf("with no tag the version is %s", before)
	}
	git("tag", "v1.0.0")
	if after := version(); after != "v1.0.0" {
		t.Errorf("at the tag v1.0.0 the version is %s", after)
	}
}

func TestAnImageOfAReleaseIsOfThisTree(t *testing.T) {
	for _, test := range []struct {
		name string
		but  map[string]string
		want []string
		err  string
		code code
	}{
		{name: "both are of this commit", code: holds},
		{name: "the controller is of another version", but: map[string]string{host + "controller.version": "v2.0.1"}, code: broken,
			want: []string{ready.Controller + ": the image is not the release v2.0.0: this program is v2.0.1"}},
		{name: "a shell is in the one of the controller", but: map[string]string{host + "controller/bin/sh": "\x7fELF a shell"}, code: broken,
			want: []string{ready.Controller + ": the image has a program beside its own: /bin/sh"}},
		{name: "the controller is of another commit", but: map[string]string{host + "controller.says": `{"commit": "2222", "capsule_image": "` + ready.Capsule + `"}`}, code: broken,
			want: []string{ready.Controller + `: the image is of the commit "2222", and this tree is ` + thisCommit}},
		{name: "the controller starts another capsule", but: map[string]string{host + "controller.says": `{"commit": "` + thisCommit + `", "capsule_image": "a"}`}, code: broken,
			want: []string{ready.Controller + `: the image starts the capsule "a", and the release has ` + ready.Capsule}},
		{name: "the controller says nothing", but: map[string]string{host + "controller.says": "-"}, code: stopped,
			err: "read what " + ready.Controller + " says of itself: EOF"},
		{name: "the supervisor is another one", but: map[string]string{host + "capsule/usr/local/bin/capsule-supervisor": "\x7fELF an older one"}, code: broken,
			want: []string{ready.Capsule + ": /usr/local/bin/capsule-supervisor of the image is not the program that this tree compiles"}},
		{name: "there is no supervisor", but: map[string]string{host + "capsule/usr/local/bin/capsule-supervisor": "-"}, code: broken,
			want: []string{ready.Capsule + ": /usr/local/bin/capsule-supervisor of the image is not the program that this tree compiles"}},
		{name: "the programs do not compile", but: map[string]string{host + "go.fails": "cmd/a.go:3:1: undefined: x"}, code: broken,
			want: []string{"cmd/a.go:3: undefined: x"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := engined(t, published(test.but))
			_, v := planted.released(t.Context(), "linux/arm64", ready)
			same(t, shown(v.problems), test.want...)
			if v.err == nil && test.err != "" || v.err != nil && v.err.Error() != test.err {
				t.Errorf("it could not judge: %v", v.err)
			}
			if v.code() != test.code || test.code == holds && v.read != 2 {
				t.Errorf("it judged %d images and ended with %d, want %d", v.read, v.code(), test.code)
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

// The suites start the capsule that a release publishes, and the machine leaves a
// proof of those two images and of no other.
func TestTheSuitesJudgeTheImagesOfARelease(t *testing.T) {
	facts := cell.Facts{Cell: cell.Cell{Engine: "29.10.1", Store: "overlay2", Isolation: "none", System: "24.04", Architecture: "arm64"}, Cgroups: " by "}
	for _, test := range []struct {
		name   string
		flags  []string
		starts string
		proof  cell.Proof
	}{
		{"a change", nil, tagOf("capsule"), cell.Proof{Release: cell.Release{Commit: thisCommit}, Engine: facts}},
		{"a change, as its workflow asks", []string{"-controller", "", "-capsule", "", "-version", ""}, tagOf("capsule"),
			cell.Proof{Release: cell.Release{Commit: thisCommit}, Engine: facts}},
		{"a release", []string{"-controller", ready.Controller, "-capsule", ready.Capsule, "-version", ready.Version}, ready.Capsule,
			cell.Proof{Release: ready, Program: ofTheRelease, Engine: facts}},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := suited(t, published(nil))
			ask, err := read(slices.Concat([]string{docker, "-cell", named}, test.flags))
			if err != nil {
				t.Fatal(err)
			}
			if v := judgeDocker(t.Context(), planted, ask); v.code() != holds || v.read != 2 {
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

// What did not hold on a machine leaves nothing that a release could take for a proof.
func TestNoProofIsLeftOfWhatDidNotHold(t *testing.T) {
	for name, but := range map[string]map[string]string{
		"a test that fails":     {"test/contract/docker/a_test.go": leaves},
		"a test that skips":     {"test/contract/docker/a_test.go": aSuite + "var _ = os.Args\n\nfunc TestSkips(t *testing.T) { t.Skip(\"no reason\") }\n"},
		"a tree with no commit": {host + "git.fails": "not a git repository"},
	} {
		t.Run(name, func(t *testing.T) {
			planted := suited(t, but)
			if v := onDocker(t, planted); v.code() == holds {
				t.Error("it holds")
			}
			if left, there := proofOf(t, planted); there {
				t.Errorf("it left %+v", left)
			}
		})
	}
}

// A release is asked for whole: half of one would judge an image of this tree beside
// one of a registry, and a tag may be of other bytes tomorrow.
func TestACallForAReleaseNamesItWhole(t *testing.T) {
	for name, test := range map[string]struct{ controller, capsule, version, want string }{
		"no version":          {ready.Controller, ready.Capsule, "", "a release has a version"},
		"no controller":       {"", ready.Capsule, "v2.0.0", `"" is no image by its digest`},
		"no capsule":          {ready.Controller, "", "v2.0.0", `"" is no image by its digest`},
		"a capsule by a tag":  {ready.Controller, "example.test/capsule:v2.0.0", "v2.0.0", `"example.test/capsule:v2.0.0" is no image by its digest`},
		"a digest cut short":  {ready.Controller[:80], ready.Capsule, "v2.0.0", `"` + ready.Controller[:80] + `" is no image by its digest`},
		"an image as a flag":  {"-" + ready.Controller, ready.Capsule, "v2.0.0", `"-` + ready.Controller + `" is no image by its digest`},
		"a version by itself": {"", "", "v2.0.0", `"" is no image by its digest`},
	} {
		ask, err := read([]string{docker, "-cell", named, "-controller", test.controller, "-capsule", test.capsule, "-version", test.version})
		if err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%s: it asks for %+v: %v", name, ask.release, err)
		}
	}
}
