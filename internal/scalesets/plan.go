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

// Target is what a scale set serves: a repository, an organization or an enterprise.
type Target struct {
	Server         string
	Scope          address.Scope
	GitHubID       int64  // zero for an enterprise, and for any other until GitHub said it
	EnterpriseSlug string // the name of an enterprise in its URL, which stands for its id
	URL            string // as it was last seen, since a target may get another name
}

// RunnerGroup says who may ask for the runners of a set.
type RunnerGroup struct {
	GitHubID int
	Name     string // as it was last seen
	Default  bool   // the one that every address has
	Public   bool   // it lets in public repositories, or its one repository is public, as it was last seen
}

// Wanted is a scale set that the configuration asks for. GitHub says the ids of its target
// and of its group, and what the configuration has are names, which may be others by now. While
// one of the two is missing it is not known which set this is.
type Wanted struct {
	Target       Target
	RunnerGroup  RunnerGroup
	Profile      string
	Architecture string
	Labels       []string  // the name of the profile and those beside it, in any order and case
	Credential   string    // by which GitHub is asked. Another one makes no other set
	CacheVolume  bool      // its jobs get a cache volume. It is of Runpool alone, so it makes no other set
	Unread       ErrorInfo // why an id is missing, once GitHub was asked
	// AcceptsPublic says that it may have the jobs of public repositories. It makes no other set either.
	AcceptsPublic bool
}

// State is how far a set is in its life.
type State string

const (
	Creating State = "creating" // GitHub may have it already, by its name
	Serving  State = "serving"  // GitHub has it
	Failed   State = "failed"   // it is wanted, takes no jobs because of its error, and is tried again
	Retiring State = "retiring" // nobody wants it any more, and GitHub may still have it
)

// ErrorInfo is what goes wrong, by a code for a program and a message for a person. There is
// none when it has no code.
type ErrorInfo struct {
	Code, Message string
	Since         time.Time // which the book alone gives
}

// Row is a scale set of this machine, as it was last written down.
type Row struct {
	ID int64
	Wanted
	Name      string // which it has at GitHub
	GitHubID  int    // zero until GitHub gave one
	State     State
	ErrorInfo ErrorInfo
	Closed    bool // it is served with no room for a job, for now. The Keeper alone says so, to the Pool
}

// Plan is what makes of the sets that there are those that are wanted.
type Plan struct {
	Make []Wanted // those that have no row, but for those that are refused
	// Same are the rows of the others, with what may change of a set that stays the same: the address,
	// the name of the group and whether it lets in public repositories, and what the entry says of it.
	Same   []Row
	Retire []Retirement // the rows that are not wanted as they are
}

// Row gives the row of a set that is wanted, or none when it has none yet.
func (p Plan) Row(w Wanted) (Row, bool) {
	i := slices.IndexFunc(p.Same, func(r Row) bool { return r.is(w) })
	if i < 0 {
		return Row{}, false
	}
	return p.Same[i], true
}

// Retirement is of a set that goes once those after it serve, so that no label is ever without a
// set. One that is not known holds it whatever its state: it may turn out to be this very set.
// The one of the same group is alone there, and otherwise all those of the target that have the
// profile, since nothing says which of them its group became.
type Retirement struct {
	Row
	After []Wanted
}

// unread is what is wanted at the target of the set itself and is not known, for the row to say
// why. It is the first of several, since a row says one reason alone.
func (l Retirement) unread() (Wanted, bool) {
	i := slices.IndexFunc(l.After, func(w Wanted) bool { return w.at(l.Target) && !w.known() })
	if i < 0 {
		return Wanted{}, false
	}
	return l.After[i], true
}

// Compare holds what is wanted against the rows. It passes over those that are retiring: when
// such a set is wanted again it is made beside the one that goes. Two that are wanted may be one set,
// as when a repository is there by a former name too. Then the first that is known says all that may
// differ.
func Compare(wanted []Wanted, rows []Row) Plan {
	var p Plan
	for _, r := range rows {
		if r.State == Retiring {
			continue
		}
		if i := slices.IndexFunc(wanted, r.is); i >= 0 {
			w := wanted[i]
			r.Target, r.RunnerGroup, r.Credential, r.CacheVolume, r.AcceptsPublic = w.Target, w.RunnerGroup, w.Credential, w.CacheVolume, w.AcceptsPublic
			p.Same = append(p.Same, r)
			continue
		}
		l := Retirement{Row: r}
		for _, w := range wanted {
			if labels.Fold(w.Profile) == labels.Fold(r.Profile) && w.mayBeAt(r.Target, rows) {
				l.After = append(l.After, w)
			}
		}
		inGroup := func(w Wanted) bool {
			return w.known() && w.at(r.Target) && w.RunnerGroup.GitHubID == r.RunnerGroup.GitHubID
		}
		if i := slices.IndexFunc(l.After, inGroup); i >= 0 {
			l.After = l.After[i : i+1]
		}
		if len(l.After) > 0 { // GitHub may refuse a credential that is only guessed, and nobody would refuse a volume.
			l.Credential = l.After[0].Credential
		}
		for _, some := range [][]Wanted{wanted, l.After} { // The last that is of the target itself.
			if i := slices.IndexFunc(some, func(w Wanted) bool { return w.at(r.Target) }); i >= 0 {
				l.Credential, l.Target.URL, l.CacheVolume = some[i].Credential, some[i].Target.URL, some[i].CacheVolume
			}
		}
		l.AcceptsPublic = l.accepts(wanted)
		p.Retire = append(p.Retire, l)
	}
	for _, w := range wanted {
		same := func(r Row) bool { return r.is(w) }
		if first, _ := w.First(wanted); w.known() && !first.Refused() && !slices.ContainsFunc(p.Same, same) && !slices.ContainsFunc(p.Make, w.same) {
			p.Make = append(p.Make, w)
		}
	}
	return p
}

// First gives which of all that is wanted says what a set has that several addresses of one target ask
// for, by the rule of Compare. Otherwise is whether this one asks for it by another credential, or not the
// same of a cache volume or of public repositories, and does not get that.
func (w Wanted) First(all []Wanted) (first Wanted, otherwise bool) {
	i := slices.IndexFunc(all, w.same)
	if !w.known() || i < 0 {
		return w, false
	}
	return all[i], all[i].Credential != w.Credential || all[i].CacheVolume != w.CacheVolume || all[i].AcceptsPublic != w.AcceptsPublic
}

// MayGet says whether a job of a target that asks for one label alone may go to the set. GitHub gives a job
// to the sets of its own repository, and to those of the organization or the enterprise that this one is in,
// where the runner group says which repositories it lets in. Of which enterprise one is nobody knows here.
func (w Wanted) MayGet(label string, of Target) bool {
	around := w.Target.Server == of.Server && w.Target.Scope != of.Scope &&
		(w.Target.Scope == address.Enterprise || strings.HasPrefix(strings.ToLower(of.URL), strings.ToLower(w.Target.URL)+"/"))
	return (around || w.at(of)) && labels.Set{Labels: w.Labels}.Holds([]string{label})
}

// known says whether it is known which set this is: GitHub gave both ids, or the one of the
// group in an enterprise.
func (w Wanted) known() bool { return w.Target.known() && w.RunnerGroup.GitHubID != 0 }

// is says whether a row is the set that is wanted.
func (r Row) is(w Wanted) bool { return w.known() && w.same(r.Wanted) }

// same says whether two are one set. No name of a target or of a group decides it.
func (w Wanted) same(other Wanted) bool {
	return w.Target.same(other.Target) && w.RunnerGroup.GitHubID == other.RunnerGroup.GitHubID &&
		labels.Fold(w.Profile) == labels.Fold(other.Profile) && w.Architecture == other.Architecture &&
		alike(w.Labels, other.Labels)
}

// known says whether it is known which target this is. An address may be of another one by now.
func (t Target) known() bool { return t.GitHubID != 0 || t.EnterpriseSlug != "" }

// same says whether two targets that are known are one.
func (t Target) same(other Target) bool {
	return t.Server == other.Server && t.Scope == other.Scope && t.GitHubID == other.GitHubID &&
		labels.Fold(t.EnterpriseSlug) == labels.Fold(other.EnterpriseSlug)
}

// at says whether a target is that of what is wanted: by its id, or by its address while GitHub
// has not said the id.
func (w Wanted) at(t Target) bool {
	if w.Target.known() {
		return w.Target.same(t)
	}
	return w.Target.Server == t.Server && w.Target.Scope == t.Scope && strings.EqualFold(w.Target.URL, t.URL)
}

// mayBeAt says whether a target could be that of what is wanted. An address that no row has may
// be the new name of any target of its server. One that a row has is taken for that target, or a
// set that left the configuration would serve on for as long as another address is not read.
func (w Wanted) mayBeAt(t Target, rows []Row) bool {
	if w.at(t) {
		return true
	}
	seen := func(r Row) bool { return w.at(r.Target) }
	return !w.Target.known() && w.Target.Server == t.Server && w.Target.Scope == t.Scope && !slices.ContainsFunc(rows, seen)
}

// alike says whether two lists are the same labels for GitHub, which looks at neither their
// order nor their case. A list with nothing in it is like no other.
func alike(a, b []string) bool {
	return labels.Set{Labels: a}.Holds(b) && labels.Set{Labels: b}.Holds(a)
}
