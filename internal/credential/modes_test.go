// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// closed is a disk that opens nothing.
type closed struct{ regularfile.Machine }

var errClosed = &fs.PathError{Op: "open", Path: "any", Err: fs.ErrPermission}

func (closed) OpenFile(string, int, fs.FileMode) (*os.File, error) { return nil, errClosed }

// TestASystemWithNoModesNeedsAWord: where a mode says nothing, no file passes for one that
// nobody else may read, and nothing is told of modes, owners or commands.
func TestASystemWithNoModesNeedsAWord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("a-made-up-token\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := thisProcess()
	r.Modeless = true
	if got, err := r.read(path, false); err == nil || !got.IsZero() || !strings.Contains(err.Error(), "unsafeFilePermissions") {
		t.Errorf("a file with no word on it: %v; want it refused, and what has it read", err)
	}
	if got, err := r.read(path, true); err != nil || !got.Equal(secret.Hide("a-made-up-token")) {
		t.Errorf("a file that others may read: %v; want its text without its end of line", err)
	}
	r.on = closed{}
	if _, err := r.read(path, true); !errors.Is(err, errClosed) {
		t.Errorf("a file that the system closes: %v; want what the system said", err)
	}
}
