// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package regularfile

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWhatIsNoFileIsRefusedAtOnce(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	refusedKind(t, pipe, fs.ModeNamedPipe)
	refusedKind(t, os.DevNull, fs.ModeDevice|fs.ModeCharDevice)

	folder := t.TempDir() // which its user may not open, and still is no file
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	refusedKind(t, folder, fs.ModeDir)

	t.Chdir(t.TempDir()) // the whole path of a socket has a hundred letters at most
	socket, err := net.Listen("unix", "socket")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	refusedKind(t, "socket", fs.ModeSocket)
}
