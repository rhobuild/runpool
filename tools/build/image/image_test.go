// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/tools/oci"
)

// engine stands for docker. It ends a command that has some words with an error, may stop
// whoever builds, and gives an image with nothing of ours where one is asked for.
type engine struct {
	refuses string
	stop    func()
	last    string // the last command that it did
}

func (e *engine) run(ctx context.Context, arguments ...string) (string, error) {
	if e.stop != nil && arguments[1] == "build" {
		e.stop()
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	e.last = strings.Join(arguments, " ")
	if e.refuses != "" && strings.Contains(e.last, e.refuses) {
		return "", errors.New("refused")
	}
	if _, to, found := strings.Cut(e.last, "dest="); found {
		to, _, _ = strings.Cut(to, " ")
		_, err := oci.Scratch(to, map[string]oci.Drawn{"amd64": {}, "arm64": {}}, nil)
		return "", err
	}
	return "", nil
}

// TestABuildThatFailsLeavesNothing: neither its builder, which holds gigabytes on the
// machine of a person, nor an image that somebody could take for a good one.
func TestABuildThatFailsLeavesNothing(t *testing.T) {
	const base = "FROM example.test/base:one@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"
	for _, test := range []struct{ name, refuses, says string }{
		{"no builder", "--bootstrap", "start the builder"},
		{"no base", "dest=", "bring the base"},
		{"the rules of Docker", "--call check", "the rules of Docker"},
		{"the build", "rewrite-timestamp", "refused"},
		{"the judge", "", "the image is not what it has to be"},
		{"who stops it", "", "context canceled"},
	} {
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte(base), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, architecture := range Architectures() {
				drawn(t, root, architecture)
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			e := &engine{refuses: test.refuses}
			if test.name == "who stops it" {
				e.stop = stop
			}
			_, err := origin{version: "v2.0.0", commit: "aa", time: time.Unix(1, 0)}.build(ctx, e.run, root, filepath.Join(root, "image.tar"), Architectures())
			if err == nil || !strings.Contains(err.Error(), test.says) {
				t.Errorf("%s: it ended with %v", test.name, err)
			}
			if !strings.HasPrefix(e.last, "buildx rm --force runpool-image-") {
				t.Errorf("%s: the last command is %q", test.name, e.last)
			}
			if left, err := os.ReadDir(root); err != nil || len(left) != 2 { // the Dockerfile and dist
				t.Errorf("%s: it left %v, %v", test.name, left, err)
			}
		})
	}
}

// TestABaseIsTakenByItsDigest: by its name alone each build would lie on what the registry
// has that day.
func TestABaseIsTakenByItsDigest(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Dockerfile")
	if err := os.WriteFile(file, []byte("FROM example.test/base:one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := baseOf(file); err == nil {
		t.Errorf("a base with no digest is taken as %+v", got)
	}
}

// TestTheProgramsOfAnImageAreOfOneCommit: the image says of itself the commit that Go
// wrote into them.
func TestTheProgramsOfAnImageAreOfOneCommit(t *testing.T) {
	last := filepath.Join(Folder("", "arm64"), "runpool-helper")
	want := origin{"v2.0.0", "aa", time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)}
	for _, test := range []struct {
		name, commit, ofLast string
		more                 []debug.BuildSetting
		taken                bool
	}{
		{"all of one", "aa", "aa", nil, true},
		{"one of another", "aa", "bb", nil, false},
		{"none that says it", "", "", nil, false},
		{"all with what a person set", "aa", "aa", []debug.BuildSetting{{Key: "GOEXPERIMENT", Value: "nojsonv2"}}, false},
	} {
		got, err := originOf("", Architectures(), func(program string) (*debug.BuildInfo, error) {
			commit := test.commit
			if program == last {
				commit = test.ofLast
			}
			one := &debug.BuildInfo{Settings: append([]debug.BuildSetting{{Key: "vcs.revision", Value: commit}, {Key: "vcs.time", Value: "2027-01-04T12:00:00Z"}}, test.more...)}
			one.Main.Version = "v2.0.0"
			return one, nil
		})
		if (err == nil) != test.taken || test.taken && got != want {
			t.Errorf("%s: %+v, %v", test.name, got, err)
		}
	}
}
