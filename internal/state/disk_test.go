// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"bytes"
	"compress/flate"
	"io"
	"os"
	"syscall"
	"testing"
)

// TestAskingADiskForRoomLeavesNothing: a start asks as often as Docker starts it again,
// and may be killed as it writes.
func TestAskingADiskForRoomLeavesNothing(t *testing.T) {
	empty := func(t *testing.T, dir string) {
		t.Helper()
		if files := contents(t, dir); len(files) > 0 {
			t.Errorf("there are %d files", len(files))
		}
	}
	dir := t.TempDir()
	if err := tryRoom(dir); err != nil {
		t.Errorf("a disk with room gives %v", err)
	}
	empty(t, dir)
	wants(t, unnamed(dir, func(*os.File) error { empty(t, dir); return io.ErrShortWrite }), io.ErrShortWrite)
	onEachDisk(t, func(t *testing.T, on disk) {
		on.fill(t)
		if err := tryRoom(on.folder); err == nil {
			t.Error("a full disk took it")
		}
		on.free(t)
		empty(t, on.folder)
	})
}

// lazy is a disk that takes every byte, and finds only then what it says.
type lazy struct {
	bytes.Buffer
	says error
}

func (l *lazy) Sync() error { return l.says }

func TestADiskIsAskedForTheWholeRoomAndUntilItHasIt(t *testing.T) {
	disk := &lazy{says: syscall.ENOSPC}
	wants(t, fill(disk), syscall.ENOSPC)
	var packed bytes.Buffer
	to, err := flate.NewWriter(&packed, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := disk.WriteTo(to); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	if packed.Len() < beside {
		t.Errorf("a disk that packs what it keeps needs %d bytes for it; want %d", packed.Len(), beside)
	}
}
