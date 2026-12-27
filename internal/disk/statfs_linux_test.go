// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import (
	"syscall"
	"testing"
)

func TestFreeIsWhatAProgramMayTake(t *testing.T) {
	said := syscall.Statfs_t{Bsize: 1 << 20, Frsize: 4096, Blocks: 100, Bfree: 40, Bavail: 20, Files: 10, Ffree: 3}
	want := figures{blockSize: 4096, blocks: 100, freeBlocks: 20, inodes: 10, freeInodes: 3}
	if got := figuresOf(&said); got != want {
		t.Errorf("the figures are %+v; want %+v", got, want)
	}
}

// TestAFileSystemOfNoDiskIsNoMeasure: the kernel gives zero for each figure of /proc.
func TestAFileSystemOfNoDiskIsNoMeasure(t *testing.T) {
	if got, err := New("/proc").Measure(t.Context()); len(got) != 0 || err == nil {
		t.Errorf("it gave %+v, %v", got, err)
	}
}
