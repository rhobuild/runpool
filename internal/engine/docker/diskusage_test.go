// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"strings"
	"testing"
)

// TestTheRoomOfADiskIsReadAsItIs: a full disk is one with no room and no answer that
// cannot be read, or whoever watches would take no notice of it. A file system that counts
// no inodes, as btrfs, is not one that has none left.
func TestTheRoomOfADiskIsReadAsItIs(t *testing.T) {
	const blocks, inodes = "Filesystem 1024-blocks Used Available Capacity Mounted on\n", "Filesystem Inodes Used Available Use% Mounted on\n"
	for text, want := range map[string]struct{ bytes, inodes int64 }{
		blocks + "overlay 959786032 121456760 789495672 13% /\n" + inodes + "overlay 61054976 1610243 59444733 3% /\n": {789495672 * 1024, 59444733},
		blocks + "overlay 10230000 10230000 0 100% /\n" + inodes + "overlay 655360 655360 0 100% /\n":                  {0, 0},
		blocks + "overlay 10485760 1048576 9437184 10% /\n" + inodes + "overlay 0 0 0 0% /\n":                          {9437184 * 1024, -1},
	} {
		if free, err := parseDFProbe(text); err != nil || free.FreeBytes != want.bytes || free.FreeInodes != want.inodes {
			t.Errorf("got %+v, %v; want %+v, of\n%s", free, err, want, text)
		}
	}
	if free, err := parseDFProbe("no tables here\n"); err == nil {
		t.Errorf("a text with no table gave %+v", free)
	}
}

// TestTheSwapOfTheMachineIsReadInBytes, since a profile that asks for more is refused.
func TestTheSwapOfTheMachineIsReadInBytes(t *testing.T) {
	if got, err := parseSwapTotal(strings.NewReader("MemTotal: 16384 kB\nSwapTotal: 4096 kB\n")); err != nil || got != 4<<20 {
		t.Errorf("it is %d, %v", got, err)
	}
	if got, err := parseSwapTotal(strings.NewReader("MemTotal: 16384 kB\n")); err == nil {
		t.Errorf("a machine that does not say it has %d", got)
	}
}
