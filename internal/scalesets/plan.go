// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package scalesets has GitHub hold the scale sets that the configuration asks for: it makes
// those that are missing, puts another in the place of one that changes, and takes away those
// that nobody wants any more.
//
// Compare decides, and reads no clock, no store and no network. Keeper does what it says, and
// asks the others by the interfaces of parts.go.
package scalesets

import (
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// Place is what a scale set serves: a repository, an organization or an enterprise.
type Place struct {
	Server string
	Scope  address.Scope
	Number string // GitHub's own of it, or the name of an enterprise
	URL    string // as it was last seen, since a place may get another name
}

// Group is a runner group, which says who may ask for the runners of a set.
type Group struct {
	Number  int
	Name    string // as it was last seen
	Default bool   // the one that every address has
}

// Wanted is a scale set that the configuration asks for. GitHub says the numbers of its place
// and of its group, and what the configuration has are names, which may be others by now. While
// one of the two is missing it is not known which set this is.
type Wanted struct {
	Place        Place
	Group        Group
	Profile      string
	Architecture string
	Labels       []string // the name of the profile and those beside it, in any order and case
	Credential   string   // by which GitHub is asked. Another one makes no other set
	Unread       Trouble  // why a number is missing, once GitHub was asked
}

// State is how far a set is in its life.
type State string

const (
	Unmade  State = "wanted"  // GitHub may have it already, by its name
	Serving State = "serving" // GitHub has it
	Refused State = "refused" // it is wanted, and closed here
	Leaving State = "leaving" // nobody wants it any more, and GitHub may still have it
)

// Trouble is what goes wrong, by a code for a program and a text for a person. There is none
// when it has no code.
type Trouble struct {
	Code, Text string
	Since      time.Time // which the book alone gives
}

// Row is a scale set of this machine, as it was last written down.
type Row struct {
	ID int64
	Wanted
	Name    string // which it has at GitHub
	Number  int    // GitHub's own of it, or zero until it gave one
	State   State
	Trouble Trouble
}

// Plan is what makes of the sets that there are those that are wanted.
type Plan struct {
	Make []Wanted // those that have no row
	// Same are the rows of the others, with what may change of a set that stays the same: the
	// address, the name of the group and the credential.
	Same   []Row
	Retire []Leave // the rows that are not wanted as they are
}

// Leave is a set that goes once those after it serve, so that no label is ever without a set.
// One that is not known holds it whatever its state: it may turn out to be this very set. The
// one of the same group is alone there, and otherwise all those of the place that have the
// profile, since nothing says which of them its group became.
type Leave struct {
	Row
	After []Wanted
}

// Compare holds what is wanted against the rows. It passes over those that leave: when such a
// set is wanted again it is made beside the one that goes.
func Compare(wanted []Wanted, rows []Row) Plan {
	var p Plan
	for _, r := range rows {
		if r.State == Leaving {
			continue
		}
		if i := slices.IndexFunc(wanted, r.is); i >= 0 {
			r.Place, r.Group, r.Credential = wanted[i].Place, wanted[i].Group, wanted[i].Credential
			p.Same = append(p.Same, r)
			continue
		}
		l := Leave{Row: r}
		for _, w := range wanted {
			if labels.Fold(w.Profile) == labels.Fold(r.Profile) && w.mayBeAt(r.Place, rows) {
				l.After = append(l.After, w)
			}
		}
		inGroup := func(w Wanted) bool { return w.known() && w.at(r.Place) && w.Group.Number == r.Group.Number }
		if i := slices.IndexFunc(l.After, inGroup); i >= 0 {
			l.After = l.After[i : i+1]
		}
		if len(l.After) > 0 {
			l.Credential = l.After[0].Credential
		}
		for _, some := range [][]Wanted{wanted, l.After} { // The last that is of the place itself.
			if i := slices.IndexFunc(some, func(w Wanted) bool { return w.at(r.Place) }); i >= 0 {
				l.Credential, l.Place.URL = some[i].Credential, some[i].Place.URL
			}
		}
		p.Retire = append(p.Retire, l)
	}
	for _, w := range wanted {
		same := func(r Row) bool { return r.is(w) }
		if w.known() && !slices.ContainsFunc(p.Same, same) && !slices.ContainsFunc(p.Make, w.same) {
			p.Make = append(p.Make, w)
		}
	}
	return p
}

// known says whether GitHub gave both numbers.
func (w Wanted) known() bool { return w.Place.Number != "" && w.Group.Number != 0 }

// is says whether a row is the set that is wanted.
func (r Row) is(w Wanted) bool { return w.known() && w.same(r.Wanted) }

// same says whether two are one set. No name of a place or of a group decides it.
func (w Wanted) same(other Wanted) bool {
	return w.Place.same(other.Place) && w.Group.Number == other.Group.Number &&
		labels.Fold(w.Profile) == labels.Fold(other.Profile) && w.Architecture == other.Architecture &&
		alike(w.Labels, other.Labels)
}

// same says whether two places whose numbers are known are one.
func (p Place) same(other Place) bool {
	return p.Server == other.Server && p.Scope == other.Scope && labels.Fold(p.Number) == labels.Fold(other.Number)
}

// at says whether a place is that of what is wanted: by its number, or by its address while
// GitHub has not said the number.
func (w Wanted) at(p Place) bool {
	if w.Place.Number != "" {
		return w.Place.same(p)
	}
	return w.Place.Server == p.Server && w.Place.Scope == p.Scope && strings.EqualFold(w.Place.URL, p.URL)
}

// mayBeAt says whether a place could be that of what is wanted. An address that no row has may
// be the new name of any place of its server. One that a row has is taken for that place, or a
// set that left the configuration would serve on for as long as another address is not read.
func (w Wanted) mayBeAt(p Place, rows []Row) bool {
	if w.at(p) {
		return true
	}
	seen := func(r Row) bool { return w.at(r.Place) }
	return w.Place.Number == "" && w.Place.Server == p.Server && w.Place.Scope == p.Scope && !slices.ContainsFunc(rows, seen)
}

// alike says whether two lists are the same labels for GitHub, which looks at neither their
// order nor their case. A list with nothing in it is like no other.
func alike(a, b []string) bool {
	return labels.Set{Labels: a}.Holds(b) && labels.Set{Labels: b}.Holds(a)
}
