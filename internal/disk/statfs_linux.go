// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import "syscall"

// figuresOf counts in Frsize. Bsize is the best size of a transfer, which is larger on
// some file systems, as those that another program serves.
func figuresOf(said *syscall.Statfs_t) figures {
	return figures{
		blockSize:  uint64(said.Frsize),
		blocks:     said.Blocks,
		freeBlocks: said.Bavail,
		inodes:     said.Files,
		freeInodes: said.Ffree,
	}
}
