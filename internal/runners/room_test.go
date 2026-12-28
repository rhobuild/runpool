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

// Whatever is not removed holds its place. One that finished and a probe have
// containers too.
func TestWhatIsNotRemovedHoldsItsPlace(t *testing.T) {
	whole, reserve := Resources{8e9, 16 * gib, 4 * gib}, Resources{1e9, 2 * gib, gib}
	one := Resources{2e9, 4 * gib, gib}
	left := Resources{5e9, 10 * gib, 2 * gib}
	for _, r := range []Runner{
		{Size: one, Purpose: Job, State: Creating},
		{Size: one, Purpose: Job, State: Provisioned},
		{Size: one, Purpose: Job, State: Registered},
		{Size: one, Purpose: Job, State: Registered, AbsentFromAssignedJobsSince: at(0)},
		{Size: one, Purpose: Job, State: Finished, AbsentFromAssignedJobsSince: at(0)},
		{Size: one, Purpose: Probe, State: Provisioned},
	} {
		if free := Free(whole, reserve, []Runner{r}); free != left {
			t.Errorf("beside a %s that is %s, %+v is free, and %+v was expected", r.Purpose, r.State, free, left)
		}
	}
	removed := []Runner{{Size: one, Purpose: Job, State: Removed}}
	if free, all := Free(whole, reserve, removed), whole.less(reserve); free != all {
		t.Errorf("once it is removed %+v is free, and %+v was expected", free, all)
	}
}

func TestHowManyFit(t *testing.T) {
	for _, c := range []struct {
		name string
		size Resources
		free Resources
		want int
	}{
		{"the_processors_decide", Resources{2e9, gib, 0}, Resources{5e9, 64 * gib, 0}, 2},
		{"the_memory_decides", Resources{1e9, 4 * gib, 0}, Resources{9e9, 12 * gib, 0}, 3},
		{"a_byte_is_missing", Resources{1e9, 4 * gib, 0}, Resources{9e9, 12*gib - 1, 0}, 2},
		{"the_swap_decides", Resources{1e9, gib, 2 * gib}, Resources{9e9, 64 * gib, 3 * gib}, 1},
		{"no_swap_is_asked_for", Resources{1e9, gib, 0}, Resources{2e9, 64 * gib, -gib}, 2},
		{"less_than_none_is_left", Resources{1e9, gib, 0}, Resources{-4e9, 64 * gib, 0}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.size.Fit(c.free); got != c.want {
				t.Errorf("%d fit, and %d were expected", got, c.want)
			}
		})
	}
}

func TestWhatNeverFitsIsNamed(t *testing.T) {
	whole, reserve := Resources{8e9, 16 * gib, 0}, Resources{2e9, 2 * gib, 0}
	unread := errors.New("meminfo has no such line")
	for _, c := range []struct {
		name          string
		size, reserve Resources
		swap          error
		want          string
	}{
		{"it_fits", Resources{6e9, 14 * gib, 0}, reserve, nil, ""},
		{"too_large", Resources{6.5e9, 15 * gib, gib}, reserve, nil,
			"it takes 6.5 processors, and jobs may have 6; " +
				"15360 MiB of memory, and jobs may have 14336 MiB; " +
				"1024 MiB of swap, and jobs may have 0 MiB"},
		{"larger_by_a_byte", Resources{6e9, 14*gib + 1, 0}, reserve, nil,
			"it takes 14337 MiB of memory, and jobs may have 14336 MiB"},
		{"room_that_is_no_whole_mib", Resources{1e9, 14 * gib, 0}, Resources{2e9, 2*gib + 1, 0}, nil,
			"it takes 14336 MiB of memory, and jobs may have 14335 MiB"},
		{"the_reserve_is_all", Resources{1e9, gib, 0}, Resources{9e9, 17 * gib, gib}, nil,
			"it takes 1 processors, and jobs may have 0; 1024 MiB of memory, and jobs may have 0 MiB"},
		{"swap_not_read", Resources{1e9, gib, gib}, reserve, unread,
			"it asks for swap, and how much this machine has could not be read: meminfo has no such line"},
		{"swap_of_the_reserve", Resources{1e9, gib, 0}, Resources{2e9, 2 * gib, gib}, unread,
			"the reserve asks for swap, and how much this machine has could not be read: meminfo has no such line"},
		{"nobody_asks_for_swap", Resources{1e9, gib, 0}, reserve, unread, ""},
		{"no_memory", Resources{1e9, 0, 0}, reserve, nil,
			"with the size {NanoCPUs:1000000000 MemoryBytes:0 SwapBytes:0} it takes no place, so nothing would hold it to the room"},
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
