// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package credential

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// written makes a file with a secret of the test, and gives its path.
func written(t *testing.T, text string, mode fs.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := errors.Join(os.WriteFile(path, []byte(text), 0o600), os.Chmod(path, mode)); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestOthersMayNotRead: a mode that gives anything to the group or to the others is refused, with
// what closes it, unless the caller accepts it.
func TestOthersMayNotRead(t *testing.T) {
	want := secret.Hide("a-made-up-token")
	if got, err := Read(written(t, "a-made-up-token\n", 0o600), false); err != nil || !got.Equal(want) {
		t.Errorf("a file of its owner alone: %v; want its text without its end of line", err)
	}
	for _, mode := range []fs.FileMode{0o601, 0o602, 0o604, 0o610, 0o620, 0o640} {
		path := written(t, "a-made-up-token\n", mode)
		if got, err := Read(path, true); err != nil || !got.Equal(want) {
			t.Errorf("mode %#o, which is accepted: %v", mode, err)
		}
		got, err := Read(path, false)
		if refused, is := errors.AsType[*Unreadable](err); !is || refused.Why != OpenToOthers || refused.Mode != mode || !got.IsZero() ||
			!strings.Contains(err.Error(), "sudo chmod 600 "+quoted(path)) {
			t.Errorf("mode %#o: %v; want it refused, with what closes it", mode, err)
		}
	}
}

// changing is a disk where a path leads to another file as soon as it was opened.
type changing struct {
	regularfile.Machine
	to string
}

func (c changing) OpenFile(path string, flag int, mode fs.FileMode) (*os.File, error) {
	file, err := os.OpenFile(path, flag, mode)
	return file, errors.Join(err, os.Remove(path), os.Symlink(c.to, path))
}

// TestTheFileThatWasJudgedIsRead, and nothing of the one that its path leads to by then.
func TestTheFileThatWasJudgedIsRead(t *testing.T) {
	r := thisProcess()
	r.on = changing{to: written(t, "another-token", 0o644)}
	if got, err := r.read(written(t, "a-made-up-token", 0o600), false); err != nil || !got.Equal(secret.Hide("a-made-up-token")) {
		t.Errorf("%v; want the mode and the text of the file that was opened", err)
	}
}

// TestWhatIsNoSecretIsRefused, also where every mode is accepted, and no error repeats what the file has.
func TestWhatIsNoSecretIsRefused(t *testing.T) {
	missing, folder, pipe := filepath.Join(t.TempDir(), "token"), filepath.Join(t.TempDir(), "token"), filepath.Join(t.TempDir(), "token")
	if err := errors.Join(os.Mkdir(folder, 0), syscall.Mkfifo(pipe, 0o600)); err != nil {
		t.Fatal(err)
	}
	most := strings.Repeat("x", maxSecretFileBytes)
	for path, says := range map[string]string{
		missing:                     "no such file",
		written(t, " \n", 0o600):    "is empty",
		written(t, most+"x", 0o600): "exceeds the",
		folder:                      "not a regular file", // and the mode of a file would close it to its owner
		pipe:                        "not a regular file", // a read would wait for whoever writes in it
	} {
		got, err := Read(path, true)
		if err == nil || !got.IsZero() || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "sudo") || strings.Contains(err.Error(), most[:9]) {
			t.Errorf("got %.200v; want it to say %q of %s, with nothing to type and nothing of the file", err, says, path)
		}
	}
	if got, err := Read(written(t, most, 0o600), false); err != nil || !got.Equal(secret.Hide(most)) {
		t.Errorf("a file of the most that is read: %v", err)
	}
}

// TestTheSystemClosesAFile asks the system itself. A link has a mode of its own, which says nothing
// of the file.
func TestTheSystemClosesAFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens a file of any mode")
	}
	for _, why := range []Reason{ClosedFile, ClosedFolder} {
		path := written(t, "a-made-up-token", 0o600)
		link, closes := path+"-by-a-link", path
		if why == ClosedFolder {
			closes = filepath.Dir(path)
		}
		if err := errors.Join(os.Symlink(path, link), os.Chmod(closes, 0)); err != nil {
			t.Fatal(err)
		}
		_, err := Read(link, false)
		if closed, is := errors.AsType[*Unreadable](err); !is || closed.Why != why || closed.Owner != uint32(os.Geteuid()) {
			t.Errorf("%v; want %s, of this user", err, why)
		}
		if err := os.Chmod(closes, 0o700); err != nil { // or nobody removes it
			t.Error(err)
		}
	}
}
