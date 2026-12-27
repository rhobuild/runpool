// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package disk

import "syscall"

// figuresOf leaves the inodes out, since the number of them is no limit here: a disk of
// exFAT says that none is free, and takes files all the same.
func figuresOf(said *syscall.Statfs_t) figures {
	return figures{blockSize: uint64(said.Bsize), blocks: said.Blocks, freeBlocks: said.Bavail}
}
