// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
)

const gib = 1 << 30

// Whatever is not gone holds its place. One that ended and a start that only
// tries have containers too.
func TestWhatIsNotGoneHoldsItsPlace(t *testing.T) {
	whole, reserve := Size{8e9, 16 * gib, 4 * gib}, Size{1e9, 2 * gib, gib}
	one := Size{2e9, 4 * gib, gib}
	left := Size{5e9, 10 * gib, 2 * gib}
	for _, r := range []Runner{
		{Size: one, Purpose: Job, State: Creating},
		{Size: one, Purpose: Job, State: Ready},
		{Size: one, Purpose: Job, State: Ordered},
		{Size: one, Purpose: Job, State: Ordered, Settled: at(0)},
		{Size: one, Purpose: Job, State: Ended, Settled: at(0)},
		{Size: one, Purpose: Proof, State: Ready},
	} {
		if free := Free(whole, reserve, []Runner{r}); free != left {
			t.Errorf("beside a %s that is %s, %+v is free, and %+v was expected", r.Purpose, r.State, free, left)
		}
	}
	gone := []Runner{{Size: one, Purpose: Job, State: Gone}}
	if free, all := Free(whole, reserve, gone), whole.less(reserve); free != all {
		t.Errorf("once it is gone %+v is free, and %+v was expected", free, all)
	}
}

func TestHowManyFit(t *testing.T) {
	for _, c := range []struct {
		name string
		size Size
		free Size
		want int
	}{
		{"the_processors_decide", Size{2e9, gib, 0}, Size{5e9, 64 * gib, 0}, 2},
		{"the_memory_decides", Size{1e9, 4 * gib, 0}, Size{9e9, 12 * gib, 0}, 3},
		{"a_byte_is_missing", Size{1e9, 4 * gib, 0}, Size{9e9, 12*gib - 1, 0}, 2},
		{"the_swap_decides", Size{1e9, gib, 2 * gib}, Size{9e9, 64 * gib, 3 * gib}, 1},
		{"no_swap_is_asked_for", Size{1e9, gib, 0}, Size{2e9, 64 * gib, -gib}, 2},
		{"less_than_none_is_left", Size{1e9, gib, 0}, Size{-4e9, 64 * gib, 0}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.size.Fit(c.free); got != c.want {
				t.Errorf("%d fit, and %d were expected", got, c.want)
			}
		})
	}
}

func TestWhatNeverFitsIsNamed(t *testing.T) {
	whole, reserve := Size{8e9, 16 * gib, 0}, Size{2e9, 2 * gib, 0}
	unread := errors.New("meminfo has no such line")
	for _, c := range []struct {
		name          string
		size, reserve Size
		swap          error
		want          string
	}{
		{"it_fits", Size{6e9, 14 * gib, 0}, reserve, nil, ""},
		{"too_large", Size{6.5e9, 15 * gib, gib}, reserve, nil,
			"it takes 6.5 processors, and jobs may have 6; " +
				"15360 MiB of memory, and jobs may have 14336 MiB; " +
				"1024 MiB of swap, and jobs may have 0 MiB"},
		{"larger_by_a_byte", Size{6e9, 14*gib + 1, 0}, reserve, nil,
			"it takes 14337 MiB of memory, and jobs may have 14336 MiB"},
		{"room_that_is_no_whole_mib", Size{1e9, 14 * gib, 0}, Size{2e9, 2*gib + 1, 0}, nil,
			"it takes 14336 MiB of memory, and jobs may have 14335 MiB"},
		{"the_reserve_is_all", Size{1e9, gib, 0}, Size{9e9, 17 * gib, gib}, nil,
			"it takes 1 processors, and jobs may have 0; 1024 MiB of memory, and jobs may have 0 MiB"},
		{"swap_not_read", Size{1e9, gib, gib}, reserve, unread,
			"it asks for swap, and how much this machine has could not be read: meminfo has no such line"},
		{"swap_of_the_reserve", Size{1e9, gib, 0}, Size{2e9, 2 * gib, gib}, unread,
			"the reserve asks for swap, and how much this machine has could not be read: meminfo has no such line"},
		{"nobody_asks_for_swap", Size{1e9, gib, 0}, reserve, unread, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Never(c.size, whole, c.reserve, c.swap); got != c.want {
				t.Errorf("it says %q, and %q was expected", got, c.want)
			}
		})
	}
}

func TestTheSwapOfTheMachineIsRead(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       int64
		fails      bool
	}{
		{"two_gib", "MemTotal:       16316412 kB\nSwapCached:            0 kB\nSwapTotal:       2097148 kB\nSwapFree:        2097148 kB\n", 2097148 << 10, false},
		{"none", "SwapTotal:             0 kB\n", 0, false},
		{"no_line", "MemTotal:       16316412 kB\n", 0, true},
		{"another_unit", "SwapTotal:       2097148 MB\n", 0, true},
		{"no_number", "SwapTotal:       -1 kB\n", 0, true},
		{"more_than_a_number_holds", "SwapTotal: 9007199254740993 kB\n", 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ReadSwap(fstest.MapFS{"meminfo": {Data: []byte(c.text)}})
			if (err != nil) != c.fails || got != c.want {
				t.Errorf("it read %d and %v, and %d was expected", got, err, c.want)
			}
		})
	}
	if _, err := ReadSwap(fstest.MapFS{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("with no file it says %v", err)
	}
}
