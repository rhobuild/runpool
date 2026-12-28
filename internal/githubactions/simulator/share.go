// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"slices"
	"strings"
)

// share gives each job that waits to a set with room, in the order of the
// queue. What one set gets at one time is told in one message.
func (g *GitHub) share() {
	told := map[*scaleSet][]event{}
	for _, j := range g.jobs {
		if j.state != waiting {
			continue
		}
		s := g.choose(j)
		if g.keeps(j, s != nil) {
			g.host(j)
			continue
		}
		if s != nil {
			g.served(s)
			told[s] = append(told[s], g.assign(j, s))
		}
	}
	for s, events := range told {
		s.send(AtOnce, events...)
	}
}

// choose is the set that gets a job, or nil while none has room. A set has
// room for what it last announced, also while it has no session.
func (g *GitHub) choose(j *job) *scaleSet {
	var chosen *scaleSet
	for _, s := range g.sets {
		if g.room(s) > 0 && g.serves(s, j) && (chosen == nil || g.precedes(s, chosen, j)) {
			chosen = s
		}
	}
	return chosen
}

// precedes reports whether a set gets a job before one that was made earlier: one
// of the job's own repository comes before those of its owners.
func (g *GitHub) precedes(s, earlier *scaleSet, j *job) bool {
	if own := s.of(j.Repository); own != earlier.of(j.Repository) {
		return own
	}
	return g.behavior.MostRoomFirst && g.room(s) > g.room(earlier)
}

// of reports whether a set is one of an address itself, and not of one above it.
func (s *scaleSet) of(address string) bool { return strings.EqualFold(s.address, address) }

// room is how many more jobs a set may be given.
func (g *GitHub) room(s *scaleSet) int { return s.announced - g.assignedTo(s) }

func (g *GitHub) assignedTo(s *scaleSet) int {
	n := 0
	for _, j := range g.jobs {
		if j.set == s {
			n++
		}
	}
	return n
}

// serves reports whether a set may have a job: it is at the job's repository
// or above it, its group admits the repository and is the one that the job
// names, if it names one, and it holds every label that the job asks for, in
// any order and case.
func (g *GitHub) serves(s *scaleSet, j *job) bool {
	if !s.of(j.Repository) {
		repository := strings.ToLower(j.Repository)
		owner, _, _ := strings.Cut(repository, "/")
		if s.address != owner && !strings.HasPrefix(s.address, enterprises) {
			return false
		}
		if of := g.groupOf(s); !of.admits(repository, j.Public) {
			return false
		}
	}
	if j.Group != "" && !strings.EqualFold(j.Group, g.groupOf(s).Name) {
		return false
	}
	for _, asked := range j.Labels {
		if !slices.ContainsFunc(s.labels, func(l label) bool { return strings.EqualFold(l.Name, asked) }) {
			return false
		}
	}
	return true
}

func (x RunnerGroup) admits(repository string, public bool) bool {
	return (x.Public || !public) && (len(x.Repositories) == 0 ||
		slices.ContainsFunc(x.Repositories, func(r string) bool { return strings.EqualFold(r, repository) }))
}

// unheard reports whether each set that serves a job has a session and
// announces zero, which once lost the job for good.
func (g *GitHub) unheard(j *job) bool {
	found := false
	for _, s := range g.sets {
		if g.serves(s, j) {
			if s.announced > 0 || !g.alive(s.session) {
				return false
			}
			found = true
		}
	}
	return found
}
