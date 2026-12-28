// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package regularfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func written(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// refusedKind asks that what stands at a path is refused for what it is. A read of it may never end.
func refusedKind(t *testing.T, path string, kind fs.FileMode) {
	t.Helper()
	_, _, err := Read(8, Machine{}, path)
	if other, is := errors.AsType[*NotRegular](err); !is || other.Mode.Type() != kind {
		t.Errorf("it gives %v; want it refused as %v", err, kind)
	}
}

func TestAFileIsReadUpToItsLimit(t *testing.T) {
	refusedKind(t, t.TempDir(), fs.ModeDir)
	if _, _, err := Read(8, Machine{}, filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("of none it gives %v", err)
	}
	for text, want := range map[string]string{"": "", "12345678": "12345678", "1234567890": "123456789"} {
		data, info, err := Read(8, Machine{}, written(t, text))
		if err != nil || string(data) != want || info.Size() != int64(len(text)) {
			t.Errorf("of %q it gives %q, %v; want %q, which says whether there is more than 8", text, data, err, want)
		}
	}
}

// TestAFileThatChangesIsRefused, once somebody has written it after it was opened: half of a file may
// pass for a whole one.
func TestAFileThatChangesIsRefused(t *testing.T) {
	for name, change := range map[string]func(path string, was fs.FileInfo) error{
		// The clock of a file has steps, and two texts may be written in one.
		"a longer text at the same time": func(path string, was fs.FileInfo) error {
			return errors.Join(os.WriteFile(path, []byte("a whole text and more"), 0o600), os.Chtimes(path, time.Time{}, was.ModTime()))
		},
		"another of its size": func(path string, _ fs.FileInfo) error { return os.Chtimes(path, time.Time{}, time.Unix(1, 0)) },
	} {
		path := written(t, "a whole text")
		file, info, err := Open(Machine{}, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := change(path, info); err != nil {
			t.Fatal(err)
		}
		if data, err := still(100, file, info); !errors.Is(err, ErrChanged) || data != nil {
			t.Errorf("%s: it gives %q, %v", name, data, err)
		}
		file.Close()
	}
}
