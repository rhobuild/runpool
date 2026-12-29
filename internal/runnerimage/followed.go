// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"slices"
	"time"
)

// followed is a reference that some profile has, and what goes on for it. Its first three do
// not change, so what goes on beside the loop may read them.
type followed struct {
	name
	profiles    []string        // in the order of the configuration
	credentials []string        // of those profiles, with an empty one where anybody may pull it
	now         string          // the digest that the reference has, once it is known
	written     bool            // it has a row, which says what is wrong with it
	ask         try             // which one a tag has
	aims        map[string]*aim // by the digest of each image that has a row
}

// aim is to have one image here and checked.
type aim struct {
	pull, check try
	cuts        int                  // of its pulls in a row, by a disk that got low
	room        int64                // the most that was free as one of those pulls began
	verdict     *verdict             // until the book has it
	refused     map[string]ErrorInfo // the profiles that it does not serve, though it passed as another one
	until       time.Time            // the rest of one that failed, once this program knows it
	noted       ErrorInfo            // what the book was last given of it
}

// rest leaves an image that failed for some time, by the clock of this program: that of the
// machine, which the rows have, may be moved.
func (a *aim) rest(long time.Duration) { a.until = time.Now().Add(min(long, rests)) }

func (f *followed) id(digest string) ID { return ID{f.reference, digest} }

func (f *followed) aim(digest string) *aim {
	a := f.aims[digest]
	if a == nil {
		a = new(aim)
		f.aims[digest] = a
	}
	return a
}

// forget leaves what was tried with images that the reference has no more, by the rows that it has.
func (f *followed) forget(has rows) {
	f.written = has.current != nil || has.previous != nil || has.candidate != nil || has.failed != nil
	for digest, a := range f.aims {
		if has.of(digest) == nil {
			a.pull.leave()
			a.check.leave()
			delete(f.aims, digest)
		}
	}
}

// follow gives each reference that the profiles name, and which one is of each profile.
func (p *Parts) follow() (all []*followed, references map[string]string) {
	references = map[string]string{}
	for _, one := range p.Profiles {
		n := nameOf(one.Image)
		if one.Image == "" {
			n = ofRelease(p.Default)
		}
		references[one.Name] = n.reference
		i := slices.IndexFunc(all, func(f *followed) bool { return f.reference == n.reference })
		if i < 0 {
			i = len(all)
			all = append(all, &followed{name: n, now: n.digest, aims: map[string]*aim{}})
		}
		f := all[i]
		f.profiles = append(f.profiles, one.Name)
		if !slices.Contains(f.credentials, one.Credential) {
			f.credentials = append(f.credentials, one.Credential)
		}
	}
	return all, references
}

// rows are those of one reference, but for what is retiring.
type rows struct {
	current, previous, candidate, failed *Row
	elsewhere                            map[string]string // the runner of each digest that passed by another reference
	ours                                 map[string]bool   // the digests that Runpool pulled by the same name for another reference
}

func rowsOf(all []Row, reference string) (has rows) {
	has.elsewhere, has.ours = map[string]string{}, map[string]bool{}
	for i := range all {
		r := &all[i]
		if r.Reference != reference {
			if r.Passed {
				has.elsewhere[r.Digest] = r.RunnerVersion
			}
			if !r.Preexisting && r.name() == (ID{reference, r.Digest}).name() {
				has.ours[r.Digest] = true
			}
			continue
		}
		switch r.State {
		case Candidate:
			has.candidate = r
		case Current:
			has.current = r
		case Previous:
			has.previous = r
		case Failed:
			has.failed = r
		case Retiring:
		}
	}
	return has
}

func (has rows) of(digest string) *Row {
	for _, r := range []*Row{has.current, has.previous, has.candidate, has.failed} {
		if r != nil && r.Digest == digest {
			return r
		}
	}
	return nil
}

// outdated says whether something else waits or failed that the reference has no more.
func (has rows) outdated(now *Row) bool {
	return has.candidate != nil && has.candidate != now || has.failed != nil && has.failed != now
}
