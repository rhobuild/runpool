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
		"some room":                       {figures{4096, 100, 20, 10, 3}, on(7, 20*4096, 100*4096).inodes(3, 10)},
		"full":                            {figures{4096, 100, 0, 10, 0}, on(7, 0, 100*4096).inodes(0, 10)},
		"inodes that are not counted":     {figures{4096, 100, 20, 0, 0}, on(7, 20*4096, 100*4096)},
		"more inodes free than there are": {figures{4096, 100, 20, 10, math.MaxUint64}, on(7, 20*4096, 100*4096)},
		"more bytes than a number holds":  {figures{4096, 1 << 52, 1 << 51, 0, 0}, on(7, math.MaxInt64, math.MaxInt64)},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := c.said.space(7)
			if err != nil {
				t.Fatal(err)
			}
			same(t, []Space{got}, c.want)
		})
	}
	for name, said := range map[string]figures{
		"no size":                {4096, 0, 0, 10, 3}, // as /proc
		"a block of no size":     {0, 100, 20, 0, 0},
		"less than none is free": {4096, 100, math.MaxUint64 - 5, 0, 0},
	} {
		if got, err := said.space(7); err == nil {
			t.Errorf("%s: it gave %+v", name, got)
		}
	}
}

// TestThisMachineIsMeasured, also by a folder that may not be read, and by a link where it leads: /dev is a
// file system of its own.
func TestThisMachineIsMeasured(t *testing.T) {
	dir := t.TempDir()
	closed, link, absent := filepath.Join(dir, "closed"), filepath.Join(dir, "link"), filepath.Join(dir, "absent")
	if err := errors.Join(os.Mkdir(closed, 0), os.Symlink("/dev", link)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := New(dir, closed, link, absent).Measure(t.Context())
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), absent) || len(got) != 2 || !slices.Equal(got[1].Paths, []string{link}) {
		t.Fatalf("the measure is %+v, %v", got, err)
	}
	if one := got[0]; !slices.Equal(one.Paths, []string{dir, closed}) || one.TotalBytes <= 0 || one.FreeBytes < 0 || one.FreeBytes > one.TotalBytes ||
		one.device != uint64(info.Sys().(*syscall.Stat_t).Dev) {
		t.Errorf("the disk is %+v", one)
	}
}
