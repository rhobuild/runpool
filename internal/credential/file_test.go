// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// written makes a file with a secret of the test, and gives its path.
func written(t *testing.T, text string, mode fs.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // the mask of the process does not reach it
		t.Fatal(err)
	}
	return path
}

// TestOthersMayNotRead tries each mode that gives something to the group or to
// the others: it is refused, with what closes it, unless the caller accepts it.
func TestOthersMayNotRead(t *testing.T) {
	path := written(t, "a-made-up-token\n", 0o600)
	for given := fs.FileMode(0); given <= 0o077; given++ {
		mode := 0o600 | given
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if got, err := Read(path, true); err != nil || !got.Equal(secret.Hide("a-made-up-token")) {
			t.Errorf("mode %#o, which is accepted: %v", mode, err)
		}
		got, err := Read(path, false)
		if given == 0 {
			if err != nil || !got.Equal(secret.Hide("a-made-up-token")) {
				t.Errorf("mode %#o: %v; want the text of the file without its end of line", mode, err)
			}
			continue
		}
		refused, ok := errors.AsType[*Unreadable](err)
		if !ok || refused.Why != OpenToOthers || refused.Mode != mode || !got.IsZero() {
			t.Errorf("mode %#o: %v; want it refused, since others may use the file", mode, err)
		} else if !strings.Contains(err.Error(), "sudo chmod 600 "+quoted(path)) {
			t.Errorf("mode %#o: %q does not say what closes it", mode, err)
		}
	}
}

// TestWhatIsNoSecretIsRefused, also where every mode is accepted.
func TestWhatIsNoSecretIsRefused(t *testing.T) {
	for _, test := range []struct {
		name, says string
		make       func(t *testing.T) string
	}{
		{"a file that is not there", "no such file", func(t *testing.T) string { return filepath.Join(t.TempDir(), "token") }},
		{"an empty file", "is empty", func(t *testing.T) string { return written(t, " \n", 0o600) }},
		{"a file over the limit", "exceeds the", func(t *testing.T) string {
			return written(t, strings.Repeat("x", maxSecretFileBytes+1), 0o600)
		}},
		{"a folder", "not a regular file", func(t *testing.T) string { return t.TempDir() }},
		{"a closed folder", "not a regular file", func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "token")
			if err := os.Mkdir(path, 0); err != nil {
				t.Fatal(err)
			}
			return path
		}},
		{"a pipe where nobody writes", "not a regular file", func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "token")
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			path, done := test.make(t), make(chan error, 1)
			go func() {
				_, err := Read(path, true)
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), test.says) || strings.Contains(err.Error(), "sudo") {
					t.Errorf("got %v; want it to say %q, and nothing to type", err, test.says)
				}
			case <-time.After(10 * time.Second): // it is reached only when the read never ends
				t.Error("the read waits for ever")
			}
		})
	}
	most := strings.Repeat("x", maxSecretFileBytes)
	if got, err := Read(written(t, most, 0o600), false); err != nil || !got.Equal(secret.Hide(most)) {
		t.Errorf("a file of the most that is read: %v", err)
	}
}

// TestTheSystemClosesAFile asks the system itself, for each way to read a file. A
// link has a mode of its own, which says nothing of the file.
func TestTheSystemClosesAFile(t *testing.T) {
	for why, close := range map[Reason]func(path string) error{
		ClosedFile:   func(path string) error { return os.Chmod(path, 0) },
		ClosedFolder: func(path string) error { return os.Chmod(filepath.Dir(path), 0) },
	} {
		t.Run(string(why), func(t *testing.T) {
			path := written(t, "a-made-up-token", 0o600)
			link := path + "-by-a-link"
			if err := os.Symlink(path, link); err != nil {
				t.Fatal(err)
			}
			if err := close(path); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Chmod(filepath.Dir(path), 0o700); err != nil { // or nobody removes it
					t.Error(err)
				}
			}()
			if file, err := os.Open(path); err == nil {
				file.Close()
				t.Skip("this user opens a file of any mode")
			}
			_, byItself := Read(path, false)
			_, byLink := Read(link, false)
			_, byToken := Token(nil, config.Credential{ID: "gh", TokenFile: path})
			for way, err := range map[string]error{"Read": byItself, "Read by a link": byLink, "Token": byToken} {
				if closed, ok := errors.AsType[*Unreadable](err); !ok || closed.Why != why || closed.Owner != uint32(os.Geteuid()) {
					t.Errorf("%s: %v; want %s, of this user", way, err, why)
				}
			}
		})
	}
}
