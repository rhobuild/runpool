// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build linux || darwin

package disk

import (
	"errors"
	"fmt"
	"math"
	"syscall"
)

// ask reads what the file system of a path says of itself. A link is followed, and
// nothing is opened, so a folder that may not be read is measured too.
func ask(path string) (Space, error) {
	var said syscall.Statfs_t
	var file syscall.Stat_t
	err := uninterrupted(func() error {
		if err := syscall.Statfs(path, &said); err != nil {
			return err
		}
		return syscall.Stat(path, &file)
	})
	if err != nil {
		return Space{}, err
	}
	return figuresOf(&said).space(uint64(file.Dev))
}

// uninterrupted asks again when a signal ended the question, as may happen with a
// file system that is another program. The package os does the same.
func uninterrupted(ask func() error) error {
	for {
		if err := ask(); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// figures are what a file system says of itself.
type figures struct {
	blockSize, blocks uint64
	freeBlocks        uint64 // without those that some file systems keep for root
	inodes            uint64 // zero when they are not counted
	freeInodes        uint64
}

func (f figures) space(device uint64) (Space, error) {
	switch {
	case f.blocks == 0 || f.blockSize == 0:
		// As /proc, or a tmpfs with no limit. Zero would read as a disk that is full.
		return Space{}, errors.New("the file system does not say how many bytes it has")
	case f.freeBlocks > f.blocks:
		// A number below zero comes as a very large one.
		return Space{}, fmt.Errorf("the file system says that %d of its %d blocks are free", f.freeBlocks, f.blocks)
	}
	s := Space{FreeBytes: times(f.freeBlocks, f.blockSize), TotalBytes: times(f.blocks, f.blockSize), device: device}
	// One that does not count its inodes may also say that more are free than there
	// are, as CephFS. Its bytes are true all the same.
	if f.inodes > 0 && f.freeInodes <= f.inodes {
		s.Inodes = &Inodes{Free: times(f.freeInodes, 1), Total: times(f.inodes, 1)}
	}
	return s, nil
}

// times stops at the largest number, since a file system on a network may claim to
// have more.
func times(count, size uint64) int64 {
	if count > math.MaxInt64/size {
		return math.MaxInt64
	}
	return int64(count * size)
}
