// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/disk"
)

// scarce is what a disk may have too little of, with so much of it free.
type scarce func(free int64, path string) disk.Space

func bytesOf(free int64, path string) disk.Space {
	one := space(free, path)
	one.TotalBytes = 1 << 40
	return one
}

func inodesOf(free int64, path string) disk.Space {
	one := space(90*gib, path)
	one.Inodes.Free = free
	return one
}

// floors are those that are tried: under stop no job starts, and they start again with start.
var floors = map[string]struct {
	reserve     scalar.Size
	of          scarce
	stop, start int64
	enough      string // start, for a person
}{
	"small":      {2 * gib, bytesOf, 2 * gib, 2*gib + gib/10, "2.1GiB"},
	"large":      {20 * gib, bytesOf, 20 * gib, 21 * gib, "21GiB"},
	"very large": {500 * gib, bytesOf, 500 * gib, 501 * gib, "501GiB"},
	"inodes":     {20 * gib, inodesOf, 100_000, 105_000, "105000"},
}

// TestADiskAboutItsLimit neither opens and closes the machine at each look, nor keeps it closed
// when it has some more. What was never under its limit does not wait for that.
func TestADiskAboutItsLimit(t *testing.T) {
	t.Parallel()
	for name, tc := range floors {
		t.Run(name, func(t *testing.T) {
			other := tc.of(tc.stop, inDir)
			watch(t, tc.reserve, gives(nil, tc.of(tc.stop, root), other), func(l *looked) {
				l.is("at its limit from the start", "")
				for i := range int64(30) {
					l.then(gives(nil, tc.of(tc.stop-1-i, root), other))
					l.is("under it", diskLow)
					if text := l.row().Admission.Message; strings.Contains(text, inDir) {
						l.Errorf("it says %q, and the disk of the state is at its limit", text)
					}
					l.then(gives(nil, tc.of(tc.start-1, root), other))
					l.is("over it again", diskLow)
					text := l.row().Admission.Message
					if !strings.Contains(text, "jobs start again with "+tc.enough+", ") || strings.Contains(text, "has "+tc.enough+" ") {
						l.Errorf("with a little less than %s it says %q", tc.enough, text)
					}
				}
				if _, turns := l.told(); turns != 2 || l.logged(diskLow) != 1 {
					l.Errorf("the pool was told something %d times; want it opened and closed: %s", turns, l.said.String())
				}
				l.then(gives(nil, tc.of(tc.start, root), other))
				l.is("with enough", "")
				l.then(gives(nil, tc.of(tc.stop, root), other))
				l.is("at its limit, after enough", "")
			})
		})
	}
}

// TestADiskThatNeverHasMuchMoreServesAgain once it was over its limit for long enough. It may have
// no more in all, and a machine that stayed closed would wait for ever.
func TestADiskThatNeverHasMuchMoreServesAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range floors {
		t.Run(name, func(t *testing.T) {
			under, over := gives(nil, tc.of(tc.stop-1, root)), gives(nil, tc.of(tc.stop, root))
			watch(t, tc.reserve, under, func(l *looked) {
				for range 3 { // Each time that it is under its limit the time begins anew.
					l.then(over)
					passes(settles - 2*looks)
					l.is("a look before its time", diskLow)
					l.then(under)
				}
				l.then(over)
				passes(settles - 2*looks)
				l.is("a look before its time", diskLow)
				passes(looks)
				l.is("after it", "")
				passes(time.Hour)
				l.is("from then on", "")
				l.then(under)
				l.is("under it", diskLow)
			})
		})
	}
}

// TestTheFloorOfInodesIsOfTheDisk: a small one never has as many as a large one keeps free, and
// some count none.
func TestTheFloorOfInodesIsOfTheDisk(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		inodes *disk.Inodes
		code   string
	}{
		"small":                  {&disk.Inodes{Free: 6_553, Total: 65_536}, ""},
		"small and low":          {&disk.Inodes{Free: 6_552, Total: 65_536}, diskLow},
		"large":                  {&disk.Inodes{Free: 100_000, Total: 1 << 40}, ""},
		"with none free":         {&disk.Inodes{Free: 0, Total: 1 << 40}, diskLow},
		"one that has no number": {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			one := space(90*gib, root)
			one.Inodes = tc.inodes
			watch(t, 20*gib, gives(nil, one), func(l *looked) { l.is("at the first look", tc.code) })
		})
	}
}
