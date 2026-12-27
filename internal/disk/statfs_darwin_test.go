// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import (
	"syscall"
	"testing"
)

func TestFreeIsWhatAProgramMayTake(t *testing.T) {
	said := syscall.Statfs_t{Bsize: 4096, Iosize: 1 << 20, Blocks: 100, Bfree: 40, Bavail: 20, Files: 1}
	want := figures{blockSize: 4096, blocks: 100, freeBlocks: 20}
	if got := figuresOf(&said); got != want {
		t.Errorf("the figures are %+v; want %+v", got, want)
	}
}
