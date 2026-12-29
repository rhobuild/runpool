// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/regularfile"
)

const ofVersionOne = "apiVersion: runpool.rhobuild.com/v1\nkind: Runpool\nhost: {topology: dedicated-daemon}\n"

func writes(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// link makes one, which on Windows not every user may do.
func link(t *testing.T, to, path string) {
	t.Helper()
	err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.Symlink(to, path))
	if err != nil && runtime.GOOS == "windows" {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// configured puts a configuration in a new folder and gives its path.
func configured(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	writes(t, path, text)
	return path
}

// stops loads a file that has to be refused, and gives the whole text of why.
func stops(t *testing.T, path, state string, environ ...string) string {
	t.Helper()
	f, err := Load(path, state, machine, environ)
	if f != nil || err == nil {
		t.Fatalf("it is read as %+v, with the error %v", f, err)
	}
	return err.Error()
}

// TestAFileIsLoadedFromItsPath, by links too, as Kubernetes mounts one, and nothing that is
// set in the environment changes what it says.
func TestAFileIsLoadedFromItsPath(t *testing.T) {
	folder := t.TempDir()
	writes(t, filepath.Join(folder, "..2026", "config.yaml"), whole)
	link(t, "..2026", filepath.Join(folder, "..data"))
	link(t, filepath.Join("..data", "config.yaml"), filepath.Join(folder, "config.yaml"))
	path := filepath.Join(folder, "config.yaml")
	f, err := Load(path, t.TempDir(), machine, []string{"PATH=/bin", "RUNPOOL_ANYTHING=else", ""})
	if err != nil {
		t.Fatal(err)
	}
	want, err := Parse(path, []byte(whole), machine)
	if err != nil {
		t.Fatal(err)
	}
	same(t, f, want)
}

// TestAFileIsLoadedForTheMachine that it is given, with what a person has to know of it: a
// label may be true of one architecture, and be refused on another.
func TestAFileIsLoadedForTheMachine(t *testing.T) {
	path := configured(t, with(t, "    memory: 6GiB\n", "    memory: 6GiB\n    labels: [arm64, self-hosted]\n"))
	f, err := Load(path, t.TempDir(), "arm64", nil)
	if err != nil || len(f.Warnings) != 1 || f.Warnings[0].Field != "profiles[0].labels[1]" {
		t.Errorf("on arm64 it gives %+v, %v; want the warning of its second label", f, err)
	}
	if says := stops(t, path, t.TempDir()); !strings.Contains(says, "profiles[0].labels[0]") {
		t.Errorf("on amd64 it says %s", says)
	}
}

// TestAllThatStopsTheStartIsToldAtOnce, with what 1.x left first: whoever corrects a machine
// starts Runpool once. A file of 1.x has other fields, and none of them is judged.
func TestAllThatStopsTheStartIsToldAtOnce(t *testing.T) {
	const variable, byIt, ofFile = "RUNPOOL_GITHUB_TOKEN=a-made-up-token", "1 of the variables", "its apiVersion is"
	old, wrong := t.TempDir(), with(t, "memory: 6GiB", "memory: a-secret")
	writes(t, filepath.Join(old, migration.StateFileV1), "")
	for name, test := range map[string]struct {
		path, state string
		environ     []string
		says        []string // in this order
		never       string
	}{
		"a volume":               {configured(t, smallest), old, nil, []string{migration.StateFileV1}, "\n\n" + "config.yaml"},
		"a variable and a field": {configured(t, wrong), t.TempDir(), []string{variable}, []string{byIt, "\n\n", "profiles[0].memory: "}, ofFile},
		"a volume and no file":   {filepath.Join(old, "none"), old, nil, []string{migration.StateFileV1, "there is no such file"}, ofFile},
		"all of version 1":       {configured(t, ofVersionOne), old, []string{variable}, []string{migration.StateFileV1, ofFile, byIt}, "it has to be runpool"},
		"a volume that nobody can look at": {
			configured(t, wrong), "no name has\x00this", []string{variable}, []string{"look for the state of Runpool 1.x: ", "RUNPOOL_GITHUB_TOKEN\n", "profiles[0].memory: "}, ofFile,
		},
	} {
		t.Run(name, func(t *testing.T) {
			says := stops(t, test.path, test.state, test.environ...)
			rest, found := says, false
			for _, part := range test.says {
				if _, rest, found = strings.Cut(rest, part); !found {
					t.Errorf("it does not say %q in its turn, and says\n%s", part, says)
				}
			}
			for _, never := range []string{test.never, "a-made-up-token", "a-secret"} {
				if strings.Contains(says, never) {
					t.Errorf("it says %q in\n%s", never, says)
				}
			}
		})
	}
}

// TestTheConfigurationIsAFile, and each thing that may stand in its place says what to do.
func TestTheConfigurationIsAFile(t *testing.T) {
	folder, linked := t.TempDir(), filepath.Join(t.TempDir(), "config.yaml")
	link(t, "none", linked)
	for path, want := range map[string]string{
		filepath.Join(folder, "config.yaml"): "there is no such file: put the configuration there, or name its file with --config",
		folder: "it is a folder. Docker makes one when the file that it has to mount is not on the machine: remove the folder there, " +
			"put the file in its place, and make the container again with docker compose up -d --force-recreate",
		linked: "it is a link to a file that is not here: put the file itself in its place, or mount the one that the link names too",
		configured(t, smallest+"#"+strings.Repeat("a", 1<<20)): "it has more than 1048576 bytes",
	} {
		if says := stops(t, path, t.TempDir()); says != path+": "+want {
			t.Errorf("it says\n%s\nand has to say\n%s", says, want)
		}
	}
	for err, want := range map[error]string{
		regularfile.ErrChanged: "it changed while it was read: start Runpool again once the file is written",
		&fs.PathError{Op: "read", Path: "a-path", Err: errors.New("input/output error")}: "it cannot be read: input/output error",
	} {
		if got := whyNotRead(err, "a-path"); got != want {
			t.Errorf("of %v it says %q; want %q", err, got, want)
		}
	}
}
