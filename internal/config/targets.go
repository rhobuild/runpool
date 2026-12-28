// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"fmt"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// offers holds the names of the profiles against the entries that offer them.
func (j judge) offers() {
	u := j.uses("profiles", len(j.Profiles))
	for i := range j.Targets {
		offered := j.taken[item("targets", i)+".profiles"]
		j.repeated(offered, nil)
		u.by(len(offered) > 0 && !j.refused[item("targets", i)+".profiles"], offered...)
	}
	u.tell("no profile has this name", "no entry of targets offers this profile")
}

// entries judges who may ask, one entry after the other.
func (j judge) entries() {
	first := map[string]document.Value{} // each address with its runner group
	for i, t := range j.Targets {
		urls := j.taken[item("targets", i)+".urls"]
		known := len(urls) > 0 && j.oneKind(t.URLs, urls)
		grouped := known && t.URLs[0].Scope != address.Repository
		j.cacheOf(i, grouped, urls)
		if !known || !j.groupOf(i, grouped, urls[0].Place.Line) {
			continue
		}
		for k, v := range urls {
			key, what := strings.ToLower(t.URLs[k].URL), "line %d has this address already"
			if grouped {
				key, what = key+" "+labels.Fold(t.RunnerGroup), what+", with the same runner group"
			}
			if other, is := first[key]; is {
				j.wrong(v, what, other.Place.Line)
				continue
			}
			first[key] = v
		}
	}
}

// oneKind refuses an entry that has both repositories and what has runner groups. What
// else is wrong with it depends on which of the two leaves, but for a volume that
// strangers reach.
func (j judge) oneKind(all []address.Address, urls []document.Value) bool {
	for k, a := range all {
		if (a.Scope == address.Repository) != (all[0].Scope == address.Repository) {
			j.wrong(urls[k], "an entry has repositories, or organizations and enterprises, and line %d has the other kind", urls[0].Place.Line)
			return false
		}
	}
	return true
}

// groupOf refuses a runner group where there can be none, and an entry that needs one
// and has none. It says whether what is known of the group is all.
func (j judge) groupOf(i int, grouped bool, line int) bool {
	path := item("targets", i) + ".runnerGroup"
	group, is := j.once(path)
	switch {
	case is && !grouped:
		j.wrong(group, "a repository has no runner groups, and line %d has one", line)
	case is || !grouped:
	case !j.refused[path] && !j.refused[item("targets", i)]:
		entry, _ := j.once(item("targets", i))
		j.refuse(entry.Place, path, fmt.Sprintf("it is not here, and line %d has an organization or an enterprise: the group says which of its repositories may ask", line))
	}
	return is || !grouped
}

// cacheOf refuses a volume that jobs of more than one repository would share, or those
// of strangers. A runner of an organization may get the job of any repository in it.
func (j judge) cacheOf(i int, grouped bool, urls []document.Value) {
	if !j.Targets[i].CacheVolume {
		return
	}
	cache, _ := j.once(item("targets", i) + ".cacheVolume")
	public, _ := j.once(item("targets", i) + ".unsafePublicRepositories")
	switch {
	case grouped:
		j.wrong(cache, "a volume is of one repository, and line %d has an organization or an enterprise", urls[0].Place.Line)
	case j.Targets[i].UnsafePublicRepositories:
		j.wrong(cache, "line %d lets in public repositories, where the job of a stranger could leave files for the next one", public.Place.Line)
	}
}
