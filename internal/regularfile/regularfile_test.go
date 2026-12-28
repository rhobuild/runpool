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

// kept is a disk that remembers what it opened, to ask whether that was closed.
type kept struct {
	Machine
	opened *os.File
}

func (k *kept) OpenFile(name string, flag int, mode fs.FileMode) (file *os.File, err error) {
	k.opened, err = os.OpenFile(name, flag, mode)
	return k.opened, err
}

func (k *kept) isClosed(t *testing.T) {
	t.Helper()
	if k.opened != nil && !errors.Is(k.opened.Close(), os.ErrClosed) {
		t.Error("the file was left open")
	}
}

// refusedKind asks that what stands at a path is refused for what it is, at once.
func refusedKind(t *testing.T, path string, kind fs.FileMode) {
	t.Helper()
	disk, done := new(kept), make(chan error, 1)
	go func() {
		_, _, err := Read(8, disk, path)
		done <- err
	}()
	select {
	case err := <-done:
		if other, ok := errors.AsType[*NotRegular](err); !ok || other.Mode.Type() != kind {
			t.Fatalf("it gives %v; want it refused as %v", err, kind)
		}
		disk.isClosed(t)
	case <-time.After(10 * time.Second): // it is reached only when the read never ends
		t.Fatal("the read waits for ever")
	}
}

func TestAFolderIsNoFile(t *testing.T) { refusedKind(t, t.TempDir(), fs.ModeDir) }

func TestAFileIsReadUpToItsLimit(t *testing.T) {
	for text, want := range map[string]string{"": "", "1234567": "1234567", "12345678": "12345678", "123456789": "123456789", "1234567890": "123456789"} {
		disk, path := new(kept), written(t, text)
		if err := os.Chmod(path, 0o400); err != nil { // to read it is all that Runpool may do
			t.Fatal(err)
		}
		data, info, err := Read(8, disk, path)
		if err != nil || string(data) != want || info.Size() != int64(len(text)) {
			t.Errorf("of %q it gives %q, %v; want %q, which says whether there is more than 8", text, data, err, want)
		}
		disk.isClosed(t)
	}
	if _, _, err := Read(8, Machine{}, filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there gives %v", err)
	}
}

// TestAFileThatChangesIsRefused, once somebody has written it after it was opened.
func TestAFileThatChangesIsRefused(t *testing.T) {
	const text = "a whole text"
	for name, test := range map[string]struct {
		change func(path string, was fs.FileInfo) error
		want   error
	}{
		"nobody writes": {func(string, fs.FileInfo) error { return nil }, nil},
		// The clock of a file has steps, and two texts may be written in one.
		"a longer text at the same time": {func(path string, was fs.FileInfo) error {
			return errors.Join(os.WriteFile(path, []byte(text+" and more"), 0o600), os.Chtimes(path, time.Time{}, was.ModTime()))
		}, ErrChanged},
		"nothing any more":    {func(path string, _ fs.FileInfo) error { return os.Truncate(path, 0) }, ErrChanged},
		"another of its size": {func(path string, _ fs.FileInfo) error { return os.Chtimes(path, time.Time{}, time.Unix(1, 0)) }, ErrChanged},
	} {
		t.Run(name, func(t *testing.T) {
			path := written(t, text)
			file, info, err := Open(Machine{}, path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := test.change(path, info); err != nil {
				t.Fatal(err)
			}
			data, err := still(100, file, info)
			if !errors.Is(err, test.want) || err == nil && string(data) != text || err != nil && data != nil {
				t.Errorf("it gives %q, %v; want %v", data, err, test.want)
			}
		})
	}
}
