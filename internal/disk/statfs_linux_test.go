// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import (
	"syscall"
	"testing"
)

// TestFreeIsWhatAProgramMayTake: what is kept for root is not free, and a block has not the size of a
// transfer.
func TestFreeIsWhatAProgramMayTake(t *testing.T) {
	said := syscall.Statfs_t{Bsize: 1 << 20, Frsize: 4096, Blocks: 100, Bfree: 40, Bavail: 20, Files: 10, Ffree: 3}
	if got, want := figuresOf(&said), (figures{blockSize: 4096, blocks: 100, freeBlocks: 20, inodes: 10, freeInodes: 3}); got != want {
		t.Errorf("the figures are %+v; want %+v", got, want)
	}
}
