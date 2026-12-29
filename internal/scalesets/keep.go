// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

const (
	// each is how long after one pass over the sets the next one comes. It asks GitHub only for
	// what is due.
	each = time.Minute
	// holds is how long what GitHub said of an address is taken for true, and unheard how long
	// while one of its sets takes no jobs, since it may be there no more.
	holds, unheard = time.Hour, 10 * time.Minute
)

// Keeper keeps the scale sets of one machine as its configuration asks.
type Keeper struct {
	Parts
	woken    chan struct{} // the next pass comes at once
	pairs    []*pair
	looks    int               // how many passes have asked GitHub
	silent   map[string]bool   // the servers that did not answer in this pass
	ways     map[int64]*way    // to the sets that are retiring, by their rows
	told     map[string]string // what was last logged of each thing that fails
	unsaid   map[string]error  // what no row says of it
	doubles  map[string]bool   // each two names of one target that were logged
	unserved []UnservedTarget  // as the book has them, once wrote says so
	wrote    bool
}

// New prepares to keep the sets. What it was given stays the same for as long as it lives.
func New(p Parts) *Keeper {
	k := &Keeper{Parts: p, woken: make(chan struct{}, 1), silent: map[string]bool{}, ways: map[int64]*way{}, told: map[string]string{}, unsaid: map[string]error{}, doubles: map[string]bool{}}
	for _, e := range p.Entries {
		of := k.pairOf(e)
		if of == nil {
			of = &pair{address: e.Address, credential: e.Credential}
			k.pairs = append(k.pairs, of)
		}
		of.entries = append(of.entries, e)
		of.wanted = append(of.wanted, e.wants(targetOf(e.Address), RunnerGroup{Name: e.RunnerGroup}, p.Architecture, ErrorInfo{})...)
	}
	return k
}

// pairOf gives the pair of an entry, or nil when there is none yet.
func (k *Keeper) pairOf(e Entry) *pair {
	i := slices.IndexFunc(k.pairs, func(p *pair) bool {
		return p.credential == e.Credential && strings.EqualFold(p.address.URL, e.Address.URL)
	})
	if i < 0 {
		return nil
	}
	return k.pairs[i]
}

// Keep brings the sets to what the configuration asks for, and goes on until the context ends.
// What one controller had begun, the next one takes up from the rows. A set that serves goes on once
// GitHub was asked whether anybody may send it jobs by now, also when it gave no answer.
func (k *Keeper) Keep(ctx context.Context) {
	// No pass begins after the end: a call that it cuts would be told as a refused credential.
	for ctx.Err() == nil {
		clear(k.silent)
		err := k.settle(ctx)
		if err != nil {
			err = unsaid{err}
		}
		if ctx.Err() == nil {
			k.tell("rows", err)
		}
		k.look(ctx)
		k.looks++
		k.goesOn()
		next := time.Now().Add(each)
		for _, p := range k.pairs {
			if p.next.Before(next) {
				next = p.next
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-k.woken:
		case <-time.After(time.Until(next)):
		}
	}
}

// Wake has the next pass over the sets come at once, as when a profile gets its image. It waits for
// nobody, and asks GitHub for nothing that is not due.
func (k *Keeper) Wake() {
	select {
	case k.woken <- struct{}{}:
	default: // It was woken already, and has not looked since.
	}
}

// goesOn says that the work does, with what fails by now and no row says. A pass may ask GitHub and the
// book hundreds of things and wait long for each answer, and still nothing hangs.
func (k *Keeper) goesOn() {
	var failed []error
	for _, about := range slices.Sorted(maps.Keys(k.unsaid)) {
		failed = append(failed, fmt.Errorf("%s: %w", about, k.unsaid[about]))
	}
	k.Passed(errors.Join(failed...))
}

// look asks GitHub about each pair that is due. One that fails stops no other, and waits
// longer each time. The others of a server that does not answer are left to the next pass, which
// comes at once, so they hold up those of another server for no longer than one of them does.
func (k *Keeper) look(ctx context.Context) {
	for _, p := range k.pairs {
		// A rest that GitHub asked for keeps the runners of each set of the credential from starting, whoever
		// was told. Its sets say so, by a look that asks GitHub for nothing, and the next one comes after it.
		rests := k.Hold(p.credential).Until()
		news := time.Until(rests) > each && !p.rested.Equal(rests)
		if k.silent[p.address.Host] || time.Now().Before(p.next) && !news {
			continue
		}
		err := k.visit(ctx, p)
		if ctx.Err() != nil {
			return
		}
		p.asked = time.Now()
		if err == nil {
			p.failures, p.next = 0, p.asked.Add(holds)
		} else {
			p.failures++
			p.next = p.asked.Add(runners.Wait(p.failures))
			if p.rested = k.Hold(p.credential).Until(); p.rested.After(p.next) {
				p.next = p.rested
			}
		}
		k.tell(p.address.URL+" by the credential "+p.credential, errors.Join(err, k.refused(p)))
	}
}

// wanted is what every entry asks for, in the order of the configuration, with what GitHub said of
// each by now. A pair has its own in the order of its entries, one for each profile.
func (k *Keeper) wanted() (all []Wanted) {
	given := map[*pair]int{}
	for _, e := range k.Entries {
		p := k.pairOf(e)
		from := given[p]
		given[p] = from + len(e.Profiles)
		all = append(all, p.wanted[from:given[p]]...)
	}
	return all
}

// settle does what waits for no answer of GitHub, and then has the sets deleted there that are
// ready to go. Its error is of the book alone.
func (k *Keeper) settle(ctx context.Context) error {
	rows, err := k.Book.ScaleSets(ctx)
	if err != nil {
		return fmt.Errorf("read the scale sets: %w", err)
	}
	wanted := k.wanted()
	k.tellDoubles(wanted)
	plan := Compare(wanted, rows)
	open := map[int64]bool{}
	var failed []error
	for _, r := range plan.Same {
		open[r.ID] = k.serve(r, false)
		switch {
		case r.Refused():
			failed = append(failed, k.note(ctx, r, ErrorInfo{}))
		case r.State == Serving && !open[r.ID]:
			k.doubt(r)
		}
	}
	serves := func(w Wanted) bool {
		return slices.ContainsFunc(plan.Same, func(r Row) bool { return r.is(w) && open[r.ID] })
	}
	for _, l := range plan.Retire {
		failed = append(failed, k.retire(ctx, l, wanted, serves))
		k.goesOn()
	}
	failed = append(failed, k.tellUnserved(ctx, plan, wanted))
	stay, err := k.stay(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, r := range rows {
		if r.State == Retiring {
			failed = append(failed, k.end(ctx, r, stay[r.ID], wanted))
			k.goesOn()
		}
	}
	return errors.Join(failed...)
}

// serve has the pool serve a set that GitHub has, and says whether it takes jobs by now. One that
// failed never served. One that is refused is served closed, and so is one about which nobody asked yet.
func (k *Keeper) serve(r Row, unasked bool) (open bool) {
	r.Closed = r.Refused() || unasked
	return r.State == Serving && k.Pool.Serve(r)
}

// doubt has GitHub asked again about a set that serves and still takes no jobs.
func (k *Keeper) doubt(r Row) {
	for _, p := range k.pairs {
		if p.credential == r.Credential && p.address.URL == r.Target.URL && time.Since(p.asked) >= unheard {
			p.next = time.Now()
		}
	}
}

// retire lets a set go that is not wanted as it is, once each that takes its place serves. Until
// then it serves on, or nobody would hold its labels. A label of it may have gone to another
// profile of the same group, and then it waits for one that has it too.
func (k *Keeper) retire(ctx context.Context, l Retirement, wanted []Wanted, serves func(Wanted) bool) error {
	stays := false
	for _, w := range l.After {
		stays = stays || !w.known() || l.State == Serving && !serves(w)
	}
	for _, label := range l.Labels {
		holds := func(w Wanted) bool {
			return w.at(l.Target) && (w.RunnerGroup.GitHubID == 0 || w.RunnerGroup.GitHubID == l.RunnerGroup.GitHubID) &&
				labels.Set{Labels: w.Labels}.Holds([]string{label})
		}
		serving := func(w Wanted) bool { return holds(w) && serves(w) }
		stays = stays || l.State == Serving && slices.ContainsFunc(wanted, holds) && !slices.ContainsFunc(wanted, serving)
	}
	if !stays {
		if err := k.Book.RetireScaleSet(ctx, l.ID); err != nil {
			return fmt.Errorf("retire the scale set %s: %w", l.Name, err)
		}
		k.Pool.Close(l.Row)
		return nil
	}
	k.serve(l.Row, k.unasked(l, wanted))
	w, is := l.unread()
	if is && w.Unread.Code == "" { // What an earlier controller said of it still holds.
		return nil
	}
	return k.note(ctx, l.Row, w.Unread)
}
