// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package translate writes the configuration of version 2 that asks for what one of 1.x asked for,
// and says what a person has to look at. Version 2 never reads one of 1.x by itself.
//
// A value whose meaning changed is written as what it meant, and each one that 1.x has by itself is
// written too, so no default of version 2 takes its place. It reads that file alone, and repeats
// nothing of it that may be a secret.
package translate

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Translation is what a configuration of 1.x becomes. The places are those of the old file, but for
// the ones of Refused.
type Translation struct {
	File    []byte            // the configuration of version 2
	Look    document.Problems // what a person has to look at
	Gone    []Gone            // each field that version 2 does not have
	Refused error             // what version 2 does not take in File, by its own lines
}

// New is the name that the lines of a new file have in Refused.
const New = "the new file"

// Config translates a file, whose name is for the places, for a machine of this architecture. Its error
// is document.Problems, with all that 1.x does not read in it or that cannot be read for certain, and
// then there is no translation of the rest.
func Config(name string, data []byte, architecture string) (Translation, error) {
	o, err := open(name, data)
	if err != nil {
		return Translation{}, err
	}
	t := &translation{old: o, architecture: architecture}
	f := config.File{
		Isolation: config.None,
		Reserve:   t.reserve(),
		CacheVolumes: config.CacheVolumes{
			MaxSize:              t.size("cache.global.maxManagedBytes", 150<<30),
			MaxSizePerRepository: t.size("cache.defaults.repositoryMaxBytes", 15<<30),
			UnusedFor:            t.atMost("cache.defaults.unusedTTL", 720*time.Hour, scalar.MostTime, span),
		},
		History: config.History{MaxAge: t.atMost("retention.leaseHistory", 2160*time.Hour, scalar.MostTime, orForever)},
		Log: config.Log{
			Level:  config.LogLevel(t.word("observability.log.level", "info", "debug", "warn", "error")),
			Format: config.LogFormat(t.word("observability.log.format", "json", "text")),
		},
	}
	t.network(&f)
	t.targets(&f)
	if wrong := o.refused(); len(wrong) > 0 {
		return Translation{}, wrong
	}
	t.look.Sort()
	var text bytes.Buffer
	if err := layout.Execute(&text, f); err != nil {
		return Translation{}, err
	}
	_, refused := config.Parse(New, text.Bytes(), architecture)
	return Translation{text.Bytes(), t.look, o.gone(), refused}, nil
}

type translation struct {
	*old
	architecture string
	look         document.Problems
}

// tell has a person look at a thing of the old file.
func (t *translation) tell(at document.Value, what string, values ...any) {
	t.look = append(t.look, document.Problem{Place: at.Place, Field: at.Field, What: fmt.Sprintf(what, values...)})
}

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

// network opens and closes what 1.x did. There an allowance won over a denial, and in version 2 the
// denial wins, so what was open leaves the ranges that are closed.
func (t *translation) network(f *config.File) {
	const unsafe = "unsafe-open-egress"
	if t.word("network.profile", "public-internet-only", unsafe) == unsafe {
		at, gateway := t.given["network.profile"], capsule.Gateway()
		f.Network.UnsafePrivateNetworks = true
		t.tell(at, "a job reached all that this machine reaches. unsafePrivateNetworks opens the private networks and those of this machine. "+
			"This machine itself, its containers, what a cloud serves to its machines and the ranges kept for a purpose, such as 100.64.0.0/10, stay closed until allowPrivateCIDRs names them. "+
			"What denyCIDRs has is closed to every job all the same")
		t.tell(at, "a job had no gateway, and it has one now that takes %v of its cpu, %v of its memory and %d of its pids. Each profile has that much more than its tier had: "+
			"write less when this machine has no room for it", scalar.Processors(gateway.Processors), scalar.Size(gateway.Memory), gateway.Processes)
	} else {
		t.tell(cmp.Or(t.given["network.profile"], t.given["network"], t.given[""]), "a job had HTTP and HTTPS alone, by a proxy, and it reaches the internet by any port now")
	}
	var allowed, denied []netip.Prefix
	for _, field := range t.items("network.allowPrivateCIDRs") {
		allowed = with(allowed, says(t.old, field, netip.Prefix{}, addresses))
	}
	if slices.ContainsFunc(allowed, func(one netip.Prefix) bool { return !one.IsSingleIP() }) {
		t.tell(t.given["network.allowPrivateCIDRs"], "no range opens this machine itself now, nor the networks of its Docker, nor what a cloud serves to it, also when it has them: "+
			"each needs an entry of its own. Add the address of each service of this machine that a job needs")
	}
	for _, field := range t.items("network.denyCIDRs") {
		one := says(t.old, field, netip.Prefix{}, addresses)
		if slices.ContainsFunc(allowed, one.Overlaps) {
			t.tell(t.given[field], "allowPrivateCIDRs has some of it too, and a denial wins now: only the rest of it is written")
		}
		parts := []netip.Prefix{one}
		if one.IsValid() && one.Bits() == 0 { // Version 2 takes no range of every address.
			parts = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
		}
		for _, part := range parts {
			denied = with(denied, egress.Without(part, allowed)...)
		}
	}
	f.EveryProfile.AllowPrivateCIDRs, f.Network.DenyCIDRs = allowed, denied
}

// with adds to a list what it does not have.
func with[T comparable](list []T, others ...T) []T {
	for _, one := range others {
		if !slices.Contains(list, one) {
			list = append(list, one)
		}
	}
	return list
}
