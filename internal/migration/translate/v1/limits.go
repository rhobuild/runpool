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

// writtenInstead ends the notice of a value that was brought to a limit of version 2.
const writtenInstead = ", and that is written in its place"

// size reads a size, which is at most the largest one of version 2.
func (t *translator) size(field string, fallback scalar.Size) scalar.Size {
	return valueOr(t.source, field, fallback, func(text string) (scalar.Size, error) {
		size, err := scalar.ParseSize(leadingZeros.ReplaceAllString(text, "$1"))
		if errors.Is(err, scalar.ErrMostSize) {
			t.addNotice(t.values[field], "the largest size is %v now"+writtenInstead, scalar.MostSize)
			return scalar.MostSize, nil
		}
		return size, err
	})
}

// duration reads a time, which is at most the longest one that version 2 takes there.
func (t *translator) duration(field string, fallback, longest time.Duration, parse func(string) (time.Duration, error)) time.Duration {
	d := valueOr(t.source, field, fallback, parse)
	if d > longest {
		t.addNotice(t.values[field], "the longest time is %s now"+writtenInstead, formatDuration(longest))
	}
	return min(d, longest)
}

// parseJobTimeout reads the longest life of a job, where a zero is wrong for 1.x and not a silence.
func parseJobTimeout(text string) (time.Duration, error) {
	d, err := parseDuration(text)
	if err == nil && d < time.Minute {
		return 0, errors.New("1.x takes a minute or more here")
	}
	return d, err
}

// parseRetention reads the time for which a record is kept. A zero kept all of them, and in version 2 it
// keeps none.
func parseRetention(text string) (time.Duration, error) {
	d, err := parseDuration(text)
	if err == nil && d == 0 {
		return math.MaxInt64, nil
	}
	return d, err
}

// reserve is what jobs never get. A dedicated machine has one by itself, and a shared one has to say its
// own. No job began under the larger of two numbers of the disk, and version 2 has one.
func (t *translator) reserve() config.Reserve {
	var fallback config.Reserve
	if t.enumValue("host.topology", "shared-daemon", "dedicated-daemon") == "dedicated-daemon" {
		fallback = config.Reserve{CPU: 1_000_000_000, Memory: 2 << 30, FreeDisk: 20 << 30}
	}
	r := config.Reserve{
		CPU:      valueOr(t.source, "host.reserve.cpu", fallback.CPU, parseProcessors),
		Memory:   t.size("host.reserve.memory", fallback.Memory),
		Swap:     t.size("host.reserve.swap", 0),
		FreeDisk: t.size("host.reserve.freeDisk", fallback.FreeDisk),
	}
	if r.CPU == 0 || r.Memory == 0 || r.FreeDisk == 0 {
		t.addInconsistent(cmp.Or(t.values["host.reserve"], t.values["host"], t.values[""]), "1.x asks a shared daemon for cpu, memory and freeDisk, each over zero")
	}
	const floorField = "cache.global.softEmergencyFreeBytes"
	at, is := t.values[floorField]
	switch floor := t.size(floorField, 20<<30); {
	case floor > r.FreeDisk:
		r.FreeDisk = floor
		t.addNotice(cmp.Or(at, t.values["host.reserve.freeDisk"]), "no job began with less than %v free, whatever the reserve said, so reserve.freeDisk has that", floor)
	case is:
		t.addNotice(at, "it has no place: reserve.freeDisk is as large or larger, and is the one limit now")
	}
	return r
}

// tiers gives what a job of each tier had, by the id of the tier. Gateway is the room that each needs beside
// that for a gateway, when a job of 1.x had none.
func (t *translator) tiers(gateway engine.Limits) map[string]config.Profile {
	least, profiles, ids := capsule.Least(), map[string]config.Profile{}, t.uniqueIDs("tiers")
	for i, tier := range t.itemPaths("tiers") {
		if valueOr(t.source, tier+".capsuleImage", "", parseText) != "" {
			t.addNotice(t.values[tier+".capsuleImage"], "it is left out: an image of version 2 is the runner of GitHub, or one of your own with no part of Runpool in it. "+
				"When the jobs need what that one had, build one from that runner, push it to a registry and write it in `image` of the profile. "+
				"When the registry asks for a login, `imageCredential` there names a credential with `registry`")
		}
		resources := tier + ".resources."
		cpu := valueOr(t.source, resources+"cpu", 2_000_000_000, parseProcessors)
		memory := t.size(resources+"memory", 4<<30)
		pids := valueOr(t.source, resources+"pids", 1024, parseInteger)
		profiles[ids[i]] = config.Profile{
			CPU:        atLeast(t, resources+"cpu", cpu+scalar.Processors(gateway.Processors), scalar.Processors(least.Processors)),
			Memory:     atLeast(t, resources+"memory", memory+scalar.Size(gateway.Memory), scalar.Size(least.Memory)),
			Swap:       t.size(resources+"swap", 0),
			PIDs:       atLeast(t, resources+"pids", pids+gateway.Processes, least.Processes),
			JobTimeout: t.duration(tier+".jobTimeout", 8*time.Hour, config.LongestJob, parseJobTimeout),
		}
	}
	return profiles
}

// atLeast gives a profile what a job and its gateway need together. With unsafe-open-egress a tier of 1.x
// had any size.
func atLeast[N ~int64](t *translator, field string, value, least N) N {
	if value < least {
		t.addNotice(t.values[field], "a job and its gateway need %v at least"+writtenInstead, least)
	}
	return max(value, least)
}
