// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// volume makes a folder with these files in it.
func volume(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// held is all that a folder has: the mode of each file and its bytes.
func held(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		text := entry.Type().String()
		if entry.Type().IsRegular() {
			body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			text += string(body)
		}
		all[entry.Name()] = text
	}
	return all
}

func refused(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("it is not refused as one of 1.x: %v", err)
	}
	return r
}

func TestAVolumeOfVersionOneIsLeftAsItIs(t *testing.T) {
	link := volume(t, nil)
	if err := os.Symlink("gone.db", filepath.Join(link, File)); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{
		"a store":           volume(t, map[string]string{File: "SQLite format 3\x00", File + "-wal": "w", "runpool.lock": "1\n"}),
		"an empty file":     volume(t, map[string]string{File: ""}),
		"a link to nothing": link,
	} {
		t.Run(name, func(t *testing.T) {
			before := held(t, dir)
			if r := refused(t, Volume(dir)); !slices.Equal(r.Steps, Steps(false)) || !strings.Contains(r.Error(), dir) {
				t.Errorf("it says %q", r.Error())
			}
			if after := held(t, dir); !maps.Equal(after, before) {
				t.Errorf("it had %q and now has %q", before, after)
			}
		})
	}
}

// TestWhatVersionOneWritesIsRefused asks the store and the configuration of 1.x
// themselves, which are still in this tree, so that the names by which version 2
// refuses them are theirs. It leaves with them.
func TestWhatVersionOneWritesIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"its volume":        Volume(dir),
		"its configuration": Config(config.APIVersion, dir),
	} {
		if r := (*Refusal)(nil); !errors.As(err, &r) {
			t.Errorf("%s is not refused: %v", name, err)
		}
	}
}

// The lock and the socket hold nothing to lose, and version 2 has the same lock.
func TestAnyOtherVolumeIsAccepted(t *testing.T) {
	for name, dir := range map[string]string{
		"no folder":            filepath.Join(t.TempDir(), "none"),
		"an empty one":         t.TempDir(),
		"a lock and a socket":  volume(t, map[string]string{"runpool.lock": "1\n", "runpool.sock": ""}),
		"a store of version 2": volume(t, map[string]string{current: "SQLite format 3\x00"}),
	} {
		t.Run(name, func(t *testing.T) {
			if err := Volume(dir); err != nil {
				t.Error(err)
			}
		})
	}
}

// The folder is a path through a file. One with no permission stops no root, and
// the tests may run as root.
func TestAFolderThatCannotBeReadIsNoNewOne(t *testing.T) {
	err := Volume(filepath.Join(volume(t, map[string]string{"file": ""}), "file"))
	if r := (*Refusal)(nil); err == nil || errors.As(err, &r) || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it gives %v", err)
	}
}

func TestAFileOfVersionOneIsRefused(t *testing.T) {
	inOrder(t, refused(t, Config("runpool.rhobuild.com/v1", t.TempDir())).Error(), Steps(false)...)
	for _, other := range []string{"runpool.rhobuild.com/v2", "runpool.rhobuild.com/v10", "v1", ""} {
		if err := Config(other, t.TempDir()); err != nil {
			t.Errorf("%q is said to be of 1.x: %v", other, err)
		}
	}
}

// takeOut is what each refusal says first, in this order: each step takes away
// what an earlier one needs.
var takeOut = []string{
	"\n\n1. If RUNPOOL_IMAGE, compose.yaml or config.yaml",
	"docker compose ls --all",
	"docker compose stop controller",
	"docker ps --filter label=io.runpool.role=capsule --format",
	"docker volume ls --quiet --filter name=runpool-state",
	"docker run --rm -v VOLUME:/state:ro busybox tar -czf - -C /state . > runpool-1.x.tgz",
	"tar -tzf runpool-1.x.tgz | grep runpool.db",
	`Go on only when the second command says "uninstall complete"`,
	"docker compose run --rm controller uninstall --delete-scale-sets\n",
	"docker compose run --rm controller uninstall --confirm=ID --delete-scale-sets\n",
}

func TestTheHistoryIsSavedBeforeItIsPurged(t *testing.T) {
	inOrder(t, refused(t, Volume(volume(t, map[string]string{File: ""}))).Error(), append(slices.Clone(takeOut),
		"docker compose down --remove-orphans",
		"docker volume rm VOLUME",
		"userns-remap",
		"docker compose run --rm runpool doctor --config-only",
		"docker compose up -d")...)
}

func TestAStoreOfVersionTwoIsNeverToldToGo(t *testing.T) {
	for name, err := range map[string]error{
		"both stores":              Volume(volume(t, map[string]string{File: "", current: ""})),
		"both stores and the file": Config(APIVersion, volume(t, map[string]string{File: "", current: ""})),
	} {
		t.Run(name, func(t *testing.T) {
			keepsIt(t, refused(t, err), append(slices.Clone(takeOut),
				"rm -f /state/runpool.db /state/runpool.db-wal /state/runpool.db-shm")...)
		})
	}
	t.Run("the file alone", func(t *testing.T) {
		r := refused(t, Config(APIVersion, volume(t, map[string]string{current: ""})))
		if len(r.Steps) != 1 {
			t.Errorf("nothing of 1.x is in the volume, and it gives %d steps", len(r.Steps))
		}
		keepsIt(t, r)
	})
}

// keepsIt asks that a refusal names the store of version 2, has these parts and
// starts it again, and that no step takes it away.
func keepsIt(t *testing.T, r *Refusal, parts ...string) {
	t.Helper()
	inOrder(t, r.Error(), append(append([]string{current + ", the state of version 2"}, parts...),
		"docker compose up -d --remove-orphans")...)
	for _, never := range []string{"docker volume rm", "/state/" + current, "userns-remap"} {
		if strings.Contains(r.Error(), never) {
			t.Errorf("it says %q", never)
		}
	}
}

// inOrder asks that a text has each part, after the one before.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		_, after, found := strings.Cut(text, part)
		if !found {
			t.Fatalf("%q is not there, or is before its turn", part)
		}
		text = after
	}
}
