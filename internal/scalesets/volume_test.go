// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestTheJobsOfATargetGetItsVolume, and those of another one get none: before GitHub is asked, while
// it does not answer, and once the configuration says otherwise. The sets stay the same for that.
func TestTheJobsOfATargetGetItsVolume(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	silent := func(w *world) {
		w.fails = func(c call) error {
			if c.credential == "" {
				return nil // It is of the book.
			}
			return silence()
		}
	}
	renames := func(w *world) {
		w.targets[renamed] = w.targets[one]
		w.entries[0] = entry(renamed, "", small)
		w.entries[0].CacheVolume = true
	}
	for name, tc := range map[string]struct {
		change     func(w *world)
		small, big bool
	}{
		"nothing changes":             {func(*world) {}, true, false},
		"GitHub is silent":            {silent, true, false},
		"the volume moves":            {func(w *world) { w.entries[0].CacheVolume, w.entries[1].CacheVolume = false, true }, false, true},
		"it moves in a silence":       {func(w *world) { w.entries[0].CacheVolume, w.entries[1].CacheVolume = false, true; silent(w) }, false, true},
		"a label more":                {func(w *world) { w.entries[0].Profiles = []Profile{{Name: "small", Labels: []string{"linux"}}} }, true, false},
		"the target has another name": {renames, true, false},
		"nobody read that name":       {func(w *world) { renames(w); silent(w) }, false, false},
		"another set, a silence": {func(w *world) {
			w.entries[0].Profiles = []Profile{{Name: "small", Labels: []string{"linux"}}}
			silent(w)
		}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small), entry(other, "", big))
				w.entries[0].CacheVolume = true
				w.run(10 * time.Minute)
				if want := map[string]bool{"small": true, "big": false}; !maps.Equal(w.pool.volumes(), want) {
					t.Errorf("at first a cache volume is of %v; want %v", w.pool.volumes(), want)
				}
				tc.change(w)
				w.run(10 * time.Minute)
				if want := map[string]bool{"small": tc.small, "big": tc.big}; !maps.Equal(w.pool.volumes(), want) {
					t.Errorf("a cache volume is of %v; want %v", w.pool.volumes(), want)
				}
			})
		})
	}
}

// TestARepositoryByTwoNamesIsServedAsTheFirstSays, whichever of its two addresses GitHub was asked by
// last, or a job would get now one answer and now the other. The log says it once when the two do not
// agree, and never of another repository.
func TestARepositoryByTwoNamesIsServedAsTheFirstSays(t *testing.T) {
	const renamed = "https://github.com/octo-org/renamed"
	as := func(url, credential string, volume bool) Entry {
		e := entry(url, "", small)
		e.Credential, e.CacheVolume = credential, volume
		return e
	}
	for name, tc := range map[string]struct {
		first, second Entry
		told          int
	}{
		"the first asks for a volume":  {as(one, "app", true), as(renamed, "app", false), 1},
		"the second asks for a volume": {as(one, "app", false), as(renamed, "app", true), 1},
		"by another credential":        {as(one, "app", true), as(renamed, "token", true), 1},
		"they agree":                   {as(one, "app", true), as(renamed, "app", true), 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, tc.first, tc.second, as(other, "token", false))
				w.targets[renamed] = w.targets[one]
				// It ends once both were asked, after the next pass, and once both were asked again.
				for _, lasts := range []time.Duration{each / 2, each + each/2, holds + each/2} {
					w.log.Reset()
					w.run(lasts)
					if len(w.book.rows) != 2 {
						t.Fatalf("after %s there are the sets %+v", lasts, w.book.rows)
					}
					if got := w.pool.told[w.book.rows[0].ID]; got.CacheVolume != tc.first.CacheVolume || got.Credential != "app" || got.Target.URL != one {
						t.Errorf("after %s it is served as %+v", lasts, got)
					}
				}
				if said := w.log.String(); strings.Count(said, "\n") != tc.told || strings.Count(said, renamed+" and "+one) != tc.told {
					t.Errorf("the log says %q; want %d lines", said, tc.told)
				}
			})
		})
	}
}

// TestTheFirstOfTheConfigurationSays, though the address of one that comes later was there before it for
// another group. Each two names are told once, also when a third one shares a set with each of them.
func TestTheFirstOfTheConfigurationSays(t *testing.T) {
	const second, third = "https://github.com/octo-org-2", "https://github.com/octo-org-3"
	by := func(credential string, e Entry) Entry {
		e.Credential = credential
		return e
	}
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, by("app", entry(org, "CI", small)), by("token", entry(second, "release", small)), by("app", entry(org, "release", small)),
			by("narrow", entry(third, "CI", small)), by("narrow", entry(third, "release", small)))
		w.targets[second], w.targets[third] = w.targets[org], w.targets[org]
		w.run(3 * time.Hour)
		for _, r := range w.book.rows {
			if got, want := w.pool.told[r.ID].Credential, map[string]string{"CI": "app", "release": "token"}[r.RunnerGroup.Name]; got != want {
				t.Errorf("the set of the group %s is served by the credential %s; want %s", r.RunnerGroup.Name, got, want)
			}
		}
		if last := w.signed[len(w.signed)-1]; last.failed != nil {
			t.Errorf("the sets serve, and the sign says %v", last.failed)
		}
		said := w.log.String()
		for _, both := range []string{`"` + org + " and " + second + `"`, `"` + third + " and " + org + `"`, `"` + third + " and " + second + `"`} {
			if strings.Count(said, both) != 1 {
				t.Errorf("the log says %d times %q: %s", strings.Count(said, both), both, said)
			}
		}
	})
}
