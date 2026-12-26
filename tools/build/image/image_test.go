// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/tools/oci"
)

const pinned = "FROM example.test/base:one@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"

func TestABaseHasADigest(t *testing.T) {
	for text, ok := range map[string]bool{
		pinned:                                   true,
		"# FROM nothing\n" + pinned + "USER 0\n": true,
		"FROM example.test/base:one\n":           false,
		pinned + pinned:                          false,
		"":                                       false,
	} {
		file := filepath.Join(t.TempDir(), "Dockerfile")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := baseOf(file)
		if (err == nil) != ok || ok && got.name != "example.test/base:one" {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
}

// engine stands for docker. It ends each command of a kind with an error.
type engine struct {
	refuses string
	asked   []string
}

func (e *engine) run(_ context.Context, arguments ...string) (string, error) {
	command := strings.Join(arguments, " ")
	e.asked = append(e.asked, command)
	if strings.Contains(command, e.refuses) {
		return "", errors.New("refused")
	}
	return "", nil
}

func (e *engine) times(part string) (n int) {
	for _, command := range e.asked {
		if strings.Contains(command, part) {
			n++
		}
	}
	return n
}

// TestABuildThatFailsLeavesNothing: neither its builder, which holds gigabytes on the
// machine of a person, nor an image that somebody could take for a good one. What only
// brings the base is asked for again, and what judges the tree is not.
func TestABuildThatFailsLeavesNothing(t *testing.T) {
	for refuses, tries := range map[string]int{"dest=": 3, "--call check": 1, "rewrite-timestamp": 1, "--bootstrap": 1} {
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte(pinned), 0o600); err != nil {
				t.Fatal(err)
			}
			e := &engine{refuses: refuses}
			_, err := origin{version: "v2.0.0", commit: "aa", time: time.Unix(1, 0)}.build(t.Context(), e.run, root, filepath.Join(root, "image.tar"))
			if err == nil || e.times(refuses) != tries {
				t.Errorf("it ended with %v, and asked %d times, not %d: %q", err, e.times(refuses), tries, e.asked)
			}
			if last := e.asked[len(e.asked)-1]; !strings.HasPrefix(last, "buildx rm --force runpool-image-") {
				t.Errorf("the last command is %q", last)
			}
			left, err := os.ReadDir(root)
			if err != nil || len(left) != 1 {
				t.Errorf("it left %v, %v", left, err)
			}
		})
	}
}

// TestABuildThatIsStoppedTakesItsBuilderAway: whoever stops it stops each command of docker
// too, and the one that removes the builder comes after that.
func TestABuildThatIsStoppedTakesItsBuilderAway(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte(pinned), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	removed := false
	docker := func(ctx context.Context, arguments ...string) (string, error) {
		if arguments[1] == "build" {
			stop()
		}
		removed = removed || arguments[1] == "rm" && ctx.Err() == nil
		return "", ctx.Err()
	}
	if _, err := (origin{version: "v2.0.0", commit: "aa", time: time.Unix(1, 0)}).build(ctx, docker, root, filepath.Join(root, "image.tar")); err == nil || !removed {
		t.Errorf("it ended with %v, and the builder is removed: %t", err, removed)
	}
}

// TestAnImageThatTheJudgeRefusesIsNotLeft: a build that ends well gives an image, and it
// is taken only when it is the right one.
func TestAnImageThatTheJudgeRefusesIsNotLeft(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte(pinned), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, architecture := range Architectures() {
		drawn(t, root, architecture)
	}
	var asked []string
	docker := func(_ context.Context, arguments ...string) (string, error) {
		asked = append(asked, arguments...)
		for _, one := range arguments {
			if _, to, found := strings.Cut(one, "dest="); found { // an image with nothing of ours
				_, err := oci.Scratch(to, map[string]oci.Drawn{"amd64": {}, "arm64": {}}, nil)
				return "", err
			}
		}
		return "", nil
	}
	_, err := origin{version: "v2.0.0", commit: "aa", time: time.Unix(1, 0)}.build(t.Context(), docker, root, filepath.Join(root, "image.tar"))
	if err == nil || !strings.Contains(err.Error(), "the image is not what it has to be") {
		t.Errorf("it ended with %v", err)
	}
	if left, err := filepath.Glob(filepath.Join(root, "*image*")); err != nil || left != nil {
		t.Errorf("it left %v, %v", left, err)
	}
	for _, needed := range []string{"image=" + buildkit, "--provenance=false", "--sbom=false", "SOURCE_DATE_EPOCH=1", "linux/amd64,linux/arm64"} {
		if !slices.Contains(asked, needed) {
			t.Errorf("docker was not asked for %s", needed)
		}
	}
}

func TestAProgramSaysItsCommit(t *testing.T) {
	info := func(changes ...debug.BuildSetting) *debug.BuildInfo {
		one := &debug.BuildInfo{Settings: append([]debug.BuildSetting{
			{Key: "vcs.revision", Value: "aa"}, {Key: "vcs.time", Value: "2027-01-04T12:00:00Z"},
		}, changes...)}
		one.Main.Version = "v2.0.0"
		return one
	}
	got, err := stamp(info())
	if want := (origin{"v2.0.0", "aa", time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)}); err != nil || got != want {
		t.Errorf("it is %+v, %v; want %+v", got, err, want)
	}
	for _, wrong := range []*debug.BuildInfo{{}, info(debug.BuildSetting{Key: "vcs.revision"}),
		info(debug.BuildSetting{Key: "vcs.time", Value: "today"}), info(debug.BuildSetting{Key: "GOEXPERIMENT", Value: "nojsonv2"})} {
		if got, err := stamp(wrong); err == nil {
			t.Errorf("%v is taken as %+v", wrong, got)
		}
	}
}

func TestTheProgramsOfAnImageAreOfOneCommit(t *testing.T) {
	last := filepath.Join(Folder("", "arm64"), "runpool-helper")
	for name, commit := range map[string]string{"of one": "aa", "of two": "bb"} {
		read := func(program string) (*debug.BuildInfo, error) {
			one := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "aa"}, {Key: "vcs.time", Value: "2027-01-04T12:00:00Z"}}}
			one.Main.Version = "v2.0.0"
			if program == last {
				one.Settings[0].Value = commit
			}
			return one, nil
		}
		if got, err := originOf("", read); (err == nil) != (commit == "aa") || err == nil && got.commit != "aa" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// TestTheImageSaysTheLicencesOfAllThatItHas: iptables is under the GPL, and whoever
// gives the image to others has to know it.
func TestTheImageSaysTheLicencesOfAllThatItHas(t *testing.T) {
	const want = "Apache-2.0 AND BSD-3-Clause AND GPL-2.0-only AND GPL-2.0-or-later AND " +
		"GPL-3.0-or-later WITH GCC-exception-3.1 AND LGPL-2.1-or-later AND MIT AND MPL-2.0"
	if got := licences(); got != want {
		t.Errorf("it says %q; want %q", got, want)
	}
}

func TestTheWordsGoOnTheImagesAndOnTheirIndex(t *testing.T) {
	got := words{"b": "2", "a": "1"}.flags()
	if want := []string{"--annotation=index:a=1", "--annotation=index:b=2", "--label=a=1", "--label=b=2"}; !slices.Equal(got, want) {
		t.Errorf("the flags are %q; want %q", got, want)
	}
}
