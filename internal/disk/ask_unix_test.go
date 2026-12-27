// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build linux || darwin

package disk

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestTheFiguresOfAFileSystemAreInBytes(t *testing.T) {
	for name, c := range map[string]struct {
		said figures
		want Space
	}{
		"some room": {figures{blockSize: 4096, blocks: 100, freeBlocks: 20, inodes: 10, freeInodes: 3},
			Space{FreeBytes: 20 * 4096, TotalBytes: 100 * 4096, Inodes: &Inodes{Free: 3, Total: 10}}},
		"empty": {figures{blockSize: 4096, blocks: 100, freeBlocks: 100, inodes: 10, freeInodes: 10},
			Space{FreeBytes: 100 * 4096, TotalBytes: 100 * 4096, Inodes: &Inodes{Free: 10, Total: 10}}},
		"full": {figures{blockSize: 4096, blocks: 100, inodes: 10},
			Space{TotalBytes: 100 * 4096, Inodes: &Inodes{Total: 10}}},
		"inodes that are not counted": {figures{blockSize: 4096, blocks: 100, freeBlocks: 20},
			Space{FreeBytes: 20 * 4096, TotalBytes: 100 * 4096}},
		"more inodes free than there are": {figures{blockSize: 4096, blocks: 100, freeBlocks: 20, inodes: 10, freeInodes: math.MaxUint64},
			Space{FreeBytes: 20 * 4096, TotalBytes: 100 * 4096}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := c.said.space(7)
			if err != nil {
				t.Fatal(err)
			}
			c.want.device = 7
			same(t, []Space{got}, c.want)
		})
	}
}

func TestADiskLargerThanANumberIsTheLargest(t *testing.T) {
	for _, blocks := range []uint64{1 << 51, 1 << 52, 1 << 63, math.MaxUint64} {
		got, err := figures{blockSize: 4096, blocks: blocks, freeBlocks: blocks}.space(7)
		if err != nil {
			t.Fatal(err)
		}
		same(t, []Space{got}, on(7, math.MaxInt64, math.MaxInt64))
	}
}

func TestFiguresThatSayNothingAreAnError(t *testing.T) {
	for name, said := range map[string]figures{
		"no size":                {blockSize: 4096, inodes: 10, freeInodes: 3},
		"a block of no size":     {blocks: 100, freeBlocks: 20},
		"less than none is free": {blockSize: 4096, blocks: 100, freeBlocks: math.MaxUint64 - 5},
	} {
		if got, err := said.space(7); err == nil {
			t.Errorf("%s: it gave %+v", name, got)
		}
	}
}

// TestThisMachineIsMeasured, by every way that leads to one folder of it: one of them
// is a link, and another may not be read.
func TestThisMachineIsMeasured(t *testing.T) {
	dir := t.TempDir()
	closed, link, file := filepath.Join(dir, "closed"), filepath.Join(dir, "link"), filepath.Join(dir, "file")
	for _, err := range []error{os.Mkdir(closed, 0), os.Symlink(dir, link), os.WriteFile(file, nil, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := New(dir, closed, link, file).Measure(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("the measure is %+v, %v", got, err)
	}
	if one := got[0]; !slices.Equal(one.Paths, []string{dir, closed, link, file}) || one.TotalBytes <= 0 || one.FreeBytes < 0 || one.FreeBytes > one.TotalBytes {
		t.Errorf("the disk is %+v", one)
	}
}

// TestALinkIsMeasuredWhereItLeads: /dev is a file system of its own on each machine.
func TestALinkIsMeasuredWhereItLeads(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink("/dev", link); err != nil {
		t.Fatal(err)
	}
	got, err := New(dir, link, "/dev").Measure(t.Context())
	if err != nil || len(got) != 2 || !slices.Equal(got[1].Paths, []string{link, "/dev"}) {
		t.Errorf("the measure is %+v, %v", got, err)
	}
}

func TestAPathThatLeadsNowhereIsNamed(t *testing.T) {
	dir := t.TempDir()
	absent, broken, circle := filepath.Join(dir, "absent"), filepath.Join(dir, "broken"), filepath.Join(dir, "circle")
	for _, err := range []error{os.Symlink(absent, broken), os.Symlink(circle, circle)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]error{absent: fs.ErrNotExist, broken: fs.ErrNotExist, circle: syscall.ELOOP} {
		got, err := New(path).Measure(t.Context())
		if len(got) != 0 || !errors.Is(err, want) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: it gave %+v, %v", path, got, err)
		}
	}
}

func TestASignalEndsNoMeasure(t *testing.T) {
	asked := 0
	err := uninterrupted(func() error {
		switch asked++; {
		case asked < 100:
			return syscall.EINTR
		case asked == 100:
			return syscall.ESTALE
		}
		return nil
	})
	if !errors.Is(err, syscall.ESTALE) || asked != 100 {
		t.Errorf("it ended with %v, asked %d times", err, asked)
	}
}
