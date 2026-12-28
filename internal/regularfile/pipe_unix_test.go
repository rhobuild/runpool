// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package regularfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestWhatIsNoFileIsRefusedAtOnce, also a folder that its user may not open.
func TestWhatIsNoFileIsRefusedAtOnce(t *testing.T) {
	pipe, folder := filepath.Join(t.TempDir(), "pipe"), filepath.Join(t.TempDir(), "folder")
	if err := errors.Join(syscall.Mkfifo(pipe, 0o600), os.Mkdir(folder, 0)); err != nil {
		t.Fatal(err)
	}
	refusedKind(t, pipe, fs.ModeNamedPipe)
	refusedKind(t, os.DevNull, fs.ModeDevice|fs.ModeCharDevice)
	refusedKind(t, folder, fs.ModeDir)
}
