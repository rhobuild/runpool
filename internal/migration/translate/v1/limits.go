// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"cmp"
	"errors"
	"math"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

const written = ", and that is written in its place"

func (t *translation) size(field string, absent scalar.Size) scalar.Size {
	return says(t.old, field, absent, func(text string) (scalar.Size, error) {
		one, err := scalar.ParseSize(zeros.ReplaceAllString(text, "$1"))
		if errors.Is(err, scalar.ErrMostSize) {
			t.tell(t.given[field], "the largest size is %v now"+written, scalar.MostSize)
			return scalar.MostSize, nil
		}
		return one, err
	})
}

func (t *translation) atMost(field string, absent, most time.Duration, read func(string) (time.Duration, error)) time.Duration {
	d := says(t.old, field, absent, read)
	if d > most {
		t.tell(t.given[field], "the longest time is %s now"+written, spell(most))
	}
	return min(d, most)
}

// timeOfJob reads the longest life of a job, where a zero is wrong for 1.x and not a silence.
func timeOfJob(text string) (time.Duration, error) {
	d, err := span(text)
	if err == nil && d < time.Minute {
		return 0, errors.New("1.x takes a minute or more here")
	}
	return d, err
}

// orForever reads the time for which a record is kept. A zero kept all of them, and in version 2 it
// keeps none.
func orForever(text string) (time.Duration, error) {
	d, err := span(text)
	if err == nil && d == 0 {
		return math.MaxInt64, nil
	}
	return d, err
}

// reserve is what jobs never get. A dedicated machine has one by itself, and a shared one has to say its
// own. No job began under the larger of two numbers of the disk, and version 2 has one.
func (t *translation) reserve() config.Reserve {
	var least config.Reserve
	if t.word("host.topology", "shared-daemon", "dedicated-daemon") == "dedicated-daemon" {
		least = config.Reserve{CPU: 1_000_000_000, Memory: 2 << 30, FreeDisk: 20 << 30}
	}
	r := config.Reserve{
		CPU:      says(t.old, "host.reserve.cpu", least.CPU, processors),
		Memory:   t.size("host.reserve.memory", least.Memory),
		Swap:     t.size("host.reserve.swap", 0),
		FreeDisk: t.size("host.reserve.freeDisk", least.FreeDisk),
	}
	if r.CPU == 0 || r.Memory == 0 || r.FreeDisk == 0 {
		t.lacks(cmp.Or(t.given["host.reserve"], t.given["host"], t.given[""]), "1.x asks a shared daemon for cpu, memory and freeDisk, each over zero")
	}
	const soft = "cache.global.softEmergencyFreeBytes"
	at, is := t.given[soft]
	switch floor := t.size(soft, 20<<30); {
	case floor > r.FreeDisk:
		r.FreeDisk = floor
		t.tell(cmp.Or(at, t.given["host.reserve.freeDisk"]), "no job began with less than %v free, whatever the reserve said, so reserve.freeDisk has that", floor)
	case is:
		t.tell(at, "it has no place: reserve.freeDisk is as large or larger, and is the one limit now")
	}
	return r
}

// tiers gives what a job of each tier had, by the id of the tier. Beside is the room of its gateway, when it
// had none.
func (t *translation) tiers(beside engine.Limits) map[string]config.Profile {
	least, all, ids := capsule.Least(), map[string]config.Profile{}, t.ids("tiers")
	for i, of := range t.items("tiers") {
		if says(t.old, of+".capsuleImage", "", asWritten) != "" {
			t.tell(t.given[of+".capsuleImage"], "it is left out: an image of version 2 is the runner of GitHub, or one of your own with no part of Runpool in it. "+
				"When the jobs need what that one had, build it so and write it in `image` of the profile")
		}
		resources := of + ".resources."
		cpu, memory, pids := says(t.old, resources+"cpu", 2_000_000_000, processors), t.size(resources+"memory", 4<<30), says(t.old, resources+"pids", 1024, whole)
		all[ids[i]] = config.Profile{
			CPU:        atLeast(t, resources+"cpu", cpu+scalar.Processors(beside.Processors), scalar.Processors(least.Processors)),
			Memory:     atLeast(t, resources+"memory", memory+scalar.Size(beside.Memory), scalar.Size(least.Memory)),
			Swap:       t.size(resources+"swap", 0),
			PIDs:       atLeast(t, resources+"pids", pids+beside.Processes, least.Processes),
			JobTimeout: t.atMost(of+".jobTimeout", 8*time.Hour, config.LongestJob, timeOfJob),
		}
	}
	return all
}

// atLeast gives a profile what a job and its gateway need together. With unsafe-open-egress a tier of 1.x
// had any size.
func atLeast[N ~int64](t *translation, field string, one, least N) N {
	if one < least {
		t.tell(t.given[field], "a job and its gateway need %v at least"+written, least)
	}
	return max(one, least)
}
