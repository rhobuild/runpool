// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/regularfile"
)

const (
	ofVersionOne   = "apiVersion: runpool.rhobuild.com/v1\nkind: Runpool\nhost: {topology: dedicated-daemon}\n"
	ofVersionThree = "apiVersion: runpool.rhobuild.com/v3\nkind: Runpool\nhost: {topology: dedicated-daemon}\n"
)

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

// refusal is why Runpool does not start: its two parts, and its whole text.
type refusal struct {
	left     *migration.Refusal
	problems document.Problems
	says     string
}

// stops loads a file that has to be refused.
func stops(t *testing.T, path, state string, environ ...string) refusal {
	t.Helper()
	f, err := Load(path, state, machine, environ)
	if f != nil || err == nil {
		t.Fatalf("it is read as %+v, with the error %v", f, err)
	}
	left, _ := errors.AsType[*migration.Refusal](err)
	problems, _ := errors.AsType[document.Problems](err)
	return refusal{left, problems, err.Error()}
}

// TestAFileIsLoadedFromItsPath, by links too, as Kubernetes mounts one, and nothing that is
// set in the environment changes what it says.
func TestAFileIsLoadedFromItsPath(t *testing.T) {
	environ := []string{"PATH=/bin", "RUNPOOL_ANYTHING=else", ""}
	path := configured(t, whole)
	f, err := Load(path, t.TempDir(), machine, environ)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Parse(path, []byte(whole), machine)
	if err != nil {
		t.Fatal(err)
	}
	same(t, f, want)

	folder := t.TempDir()
	writes(t, filepath.Join(folder, "..2026", "config.yaml"), whole)
	link(t, "..2026", filepath.Join(folder, "..data"))
	link(t, filepath.Join("..data", "config.yaml"), filepath.Join(folder, "config.yaml"))
	if _, err := Load(filepath.Join(folder, "config.yaml"), t.TempDir(), machine, environ); err != nil {
		t.Errorf("by links it is refused:\n%v", err)
	}
}

// TestAFileIsLoadedForTheMachine that it is given, with what a person has to know of it: a
// label may be true of one architecture, and be refused on another.
func TestAFileIsLoadedForTheMachine(t *testing.T) {
	path := configured(t, with(t, "    memory: 6GiB\n", "    memory: 6GiB\n    labels: [arm64, self-hosted]\n"))
	f, err := Load(path, t.TempDir(), "arm64", nil)
	if err != nil || len(f.Warnings) != 1 || f.Warnings[0].Field != "profiles[0].labels[1]" {
		t.Errorf("on arm64 it gives %+v, %v; want the warning of its second label", f, err)
	}
	if f, err := Load(path, t.TempDir(), "amd64", nil); f != nil || err == nil || !strings.Contains(err.Error(), "profiles[0].labels[0]") {
		t.Errorf("on amd64 it gives %+v, %v", f, err)
	}
}

func TestAFileOfVersionOneSaysWhatToDo(t *testing.T) {
	r := stops(t, configured(t, ofVersionOne), t.TempDir())
	if r.left == nil || !slices.Equal(r.left.Steps, migration.Steps(false)) || r.problems != nil || r.says != r.left.Error() {
		t.Errorf("it says\n%s", r.says)
	}
	// One of another version is no file of 1.x, and its other fields are not judged either.
	if r = stops(t, configured(t, ofVersionThree), t.TempDir()); r.left != nil || len(r.problems) != 1 {
		t.Errorf("of version 3 it says\n%s", r.says)
	}
}

// TestAllThatStopsTheStartIsToldAtOnce, with what 1.x left first: whoever corrects a
// machine starts Runpool once.
func TestAllThatStopsTheStartIsToldAtOnce(t *testing.T) {
	const environ = "RUNPOOL_GITHUB_TOKEN=a-made-up-token"
	old := t.TempDir()
	writes(t, filepath.Join(old, migration.File), "")
	wrong := with(t, "memory: 6GiB", "memory: a-secret")
	for name, test := range map[string]struct {
		path, state string
		environ     []string
		found       []string // of what 1.x left
		problems    int
	}{
		"a variable":                       {configured(t, smallest), t.TempDir(), []string{environ}, []string{"1 of the variables"}, 0},
		"a volume":                         {configured(t, smallest), old, nil, []string{migration.File}, 0},
		"a field":                          {configured(t, wrong), t.TempDir(), nil, nil, 1},
		"a variable and a field":           {configured(t, wrong), t.TempDir(), []string{environ}, []string{"1 of the variables"}, 1},
		"a volume, a variable and a field": {configured(t, wrong), old, []string{environ}, []string{migration.File, "1 of the variables"}, 1},
		"a volume, a variable and no file": {filepath.Join(old, "none"), old, []string{environ}, []string{migration.File, "1 of the variables"}, 1},
		"a volume, a variable and a file of version 1": {configured(t, ofVersionOne), old, []string{environ}, []string{migration.File, "its apiVersion is", "1 of the variables"}, 0},
		"a volume, a variable and a file of version 3": {configured(t, ofVersionThree), old, []string{environ}, []string{migration.File, "1 of the variables"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := stops(t, test.path, test.state, test.environ...)
			if len(r.problems) != test.problems || (r.left != nil) != (test.found != nil) {
				t.Fatalf("it says\n%s", r.says)
			}
			var parts []string
			if r.left != nil {
				parts = append(parts, r.left.Error())
				for _, found := range test.found {
					if !strings.Contains(r.left.Found, found) {
						t.Errorf("it does not say %q, and says\n%s", found, r.says)
					}
				}
			}
			if r.problems != nil {
				parts = append(parts, r.problems.Error())
			}
			if r.says != strings.Join(parts, "\n\n") || strings.Contains(r.says, "a-made-up-token") || strings.Contains(r.says, "a-secret") {
				t.Errorf("it says\n%s", r.says)
			}
		})
	}
}

// TestAVolumeThatNobodyCanLookAtHidesNothing: the steps from 1.x rest on what is in it, and
// all the rest is told beside it.
func TestAVolumeThatNobodyCanLookAtHidesNothing(t *testing.T) {
	const closed, variable = "no name has\x00this", "RUNPOOL_TIER=a"
	wrong := with(t, "memory: 6GiB", "memory: much")
	for name, test := range map[string]struct {
		text    string
		environ []string
		says    []string
		never   string
	}{
		"a file of version 1 and a variable": {ofVersionOne, []string{variable}, []string{"the configuration is of Runpool 1.x", "RUNPOOL_TIER\n"}, "it has to be"},
		"a file of version 1":                {ofVersionOne, nil, []string{"the configuration is of Runpool 1.x"}, "it has to be"},
		"a wrong file and a variable":        {wrong, []string{variable}, []string{"RUNPOOL_TIER\n", "profiles[0].memory: "}, "the configuration is of"},
		"a wrong file":                       {wrong, nil, []string{"profiles[0].memory: "}, "variables"},
		"a variable":                         {smallest, []string{variable}, []string{"RUNPOOL_TIER\n"}, "the configuration is of"},
		"nothing else":                       {smallest, nil, nil, "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			says := stops(t, configured(t, test.text), closed, test.environ...).says
			rest, first := strings.CutPrefix(says, "look for the state of Runpool 1.x: ")
			if !first || strings.Contains(says, test.never) || strings.Contains(says, "uninstall") {
				t.Errorf("it says\n%s", says)
			}
			for _, part := range test.says {
				var found bool
				if _, rest, found = strings.Cut(rest, part); !found {
					t.Errorf("it does not say %q in its turn, and says\n%s", part, says)
				}
			}
		})
	}
}

// TestTheConfigurationIsAFile, and each thing that may stand in its place says what to do.
func TestTheConfigurationIsAFile(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		path func(t *testing.T) string
		says string
	}{
		"nothing": {func(t *testing.T) string { return filepath.Join(t.TempDir(), "config.yaml") },
			"there is no such file: put the configuration there, or name its file with --config"},
		"a folder": {func(*testing.T) string { return folder },
			"it is a folder. Docker makes one when the file that it has to mount is not on the machine: remove the folder there, " +
				"put the file in its place, and make the container again with docker compose up -d --force-recreate"},
		"a link to nothing": {func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "config.yaml")
			link(t, "none", path)
			return path
		}, "it is a link to a file that is not here: put the file itself in its place, or mount the one that the link names too"},
		"an empty file":        {func(t *testing.T) string { return configured(t, "") }, nothing},
		"a file over 1 MiB":    {func(t *testing.T) string { return configured(t, smallest+"#"+strings.Repeat("a", 1<<20)) }, "it has more than 1048576 bytes"},
		"a file with no field": {func(t *testing.T) string { return configured(t, "a-secret") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			path := test.path(t)
			says := stops(t, path, t.TempDir()).says
			if test.says != "" && says != path+": "+test.says || strings.Contains(says, "a-secret") {
				t.Errorf("it says\n%s\nand has to say\n%s", says, path+": "+test.says)
			}
		})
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

// TestWhatTakesThePlaceOfAVariableIsThere: whoever comes from 1.x types the names that
// the refusal gives him.
func TestWhatTakesThePlaceOfAVariableIsThere(t *testing.T) {
	var environ []string
	for _, name := range []string{
		"CONFIG_FILE", "GITHUB_URL", "GITHUB_TOKEN", "GITHUB_TOKEN_FILE", "CREDENTIAL_FILE_PERMISSIONS", "GITHUB_RUNNER_GROUP", "HOST_RESERVE_CPU",
		"HOST_RESERVE_MEMORY", "HOST_RESERVE_SWAP", "HOST_RESERVE_FREE_DISK", "TIER", "LOG_LEVEL", "NETWORK_PROFILE", "CAPSULE_IMAGE",
	} {
		environ = append(environ, "RUNPOOL_"+name+"=a")
	}
	steps := stops(t, configured(t, smallest), t.TempDir(), environ...).left.Steps
	says := steps[slices.IndexFunc(steps, func(step string) bool { return strings.Contains(step, "RUNPOOL_TIER\n") })]
	named := regexp.MustCompile(`\b[a-z]+(\[\])?(\.[A-Za-z]+)+`).FindAllString(strings.ReplaceAll(says, Path, ""), -1)
	named = slices.DeleteFunc(named, func(name string) bool { return strings.HasSuffix(name, ".yaml") })
	if len(named) < 13 || !strings.Contains(says, Path) {
		t.Errorf("it names %q, and %s", named, says)
	}
	for _, name := range named {
		if !slices.Contains(everyField(), name) {
			t.Errorf("%s is no field of the configuration", name)
		}
	}
}
