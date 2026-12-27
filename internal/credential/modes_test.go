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

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// TestASystemWithNoModesNeedsAWord: where a mode says nothing, no file passes for one that
// nobody else may read, and nothing is told of modes, owners or commands.
func TestASystemWithNoModesNeedsAWord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("a-made-up-token\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := thisProcess()
	r.modeless = true
	if got, err := r.read(path, false); err == nil || !got.IsZero() || !strings.Contains(err.Error(), "unsafeFilePermissions") {
		t.Errorf("a file with no word on it: %v; want it refused, and what has it read", err)
	}
	if got, err := r.read(path, true); err != nil || !got.Equal(secret.Hide("a-made-up-token")) {
		t.Errorf("a file that others may read: %v; want its text without its end of line", err)
	}
	closed := &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
	r.open = func(string) (*os.File, error) { return nil, closed }
	if _, err := r.read(path, true); !errors.Is(err, closed) {
		t.Errorf("a file that the system closes: %v; want what the system said", err)
	}
}
