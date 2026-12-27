// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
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
	// while one of its sets has no open session, since it may be there no more.
	holds, unheard = time.Hour, 10 * time.Minute
)

// Keeper keeps the scale sets of one machine as its configuration asks.
type Keeper struct {
	Parts
	targets []*target
	silent  map[string]bool   // the servers that did not answer in this pass
	ways    map[int64]*way    // to the sets that leave, by their rows
	told    map[string]string // what was last logged of each thing
	closed  []Closed          // as the book has them, once wrote says so
	wrote   bool
}

// New prepares to keep the sets. What it was given stays the same for as long as it lives.
func New(p Parts) *Keeper {
	k := &Keeper{Parts: p, silent: map[string]bool{}, ways: map[int64]*way{}, told: map[string]string{}}
	for _, e := range p.Entries {
		i := slices.IndexFunc(k.targets, func(t *target) bool {
			return t.credential == e.Credential && strings.EqualFold(t.address.URL, e.Address.URL)
		})
		if i < 0 {
			i = len(k.targets)
			k.targets = append(k.targets, &target{address: e.Address, credential: e.Credential})
		}
		t := k.targets[i]
		t.entries = append(t.entries, e)
		t.wanted = append(t.wanted, k.wants(e, placeOf(e.Address), Group{Name: e.Group}, Trouble{})...)
	}
	return k
}

// Keep brings the sets to what the configuration asks for, and goes on until the context ends.
// What one controller had begun, the next one takes up from the rows. A set that serves goes on
// before GitHub is asked for anything.
func (k *Keeper) Keep(ctx context.Context) {
	for {
		clear(k.silent)
		err := k.settle(ctx)
		if ctx.Err() == nil {
			k.tell("rows", err)
		}
		k.look(ctx)
		next := time.Now().Add(each)
		for _, t := range k.targets {
			if t.next.Before(next) {
				next = t.next
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}

// look asks GitHub about each target that is due. One that fails stops no other, and waits
// longer each time. The others of a server that does not answer are left to the next pass, which
// comes at once, so they hold up those of another server for no longer than one of them does.
func (k *Keeper) look(ctx context.Context) {
	for _, t := range k.targets {
		if k.silent[t.address.Host] || time.Now().Before(t.next) {
			continue
		}
		err := k.visit(ctx, t)
		if ctx.Err() != nil {
			return
		}
		t.asked = time.Now()
		if err == nil {
			t.failures, t.next = 0, t.asked.Add(holds)
		} else {
			t.failures++
			t.next = t.asked.Add(runners.Wait(t.failures))
			if rests := k.Hold(t.credential).Until(); rests.After(t.next) {
				t.next = rests
			}
		}
		k.tell(t.address.URL+" by the credential "+t.credential, err)
	}
}

// settle does what waits for no answer of GitHub, and then has the sets deleted there that are
// ready to go. Its error is of the book alone.
func (k *Keeper) settle(ctx context.Context) error {
	rows, err := k.Book.Sets(ctx)
	if err != nil {
		return fmt.Errorf("read the scale sets: %w", err)
	}
	var wanted []Wanted
	for _, t := range k.targets {
		wanted = append(wanted, t.wanted...)
	}
	plan := Compare(wanted, rows)
	open := map[int64]bool{}
	for _, r := range plan.Same {
		if open[r.ID] = k.serve(r); r.State == Serving && !open[r.ID] {
			k.doubt(r)
		}
	}
	serves := func(w Wanted) bool {
		return slices.ContainsFunc(plan.Same, func(r Row) bool { return r.is(w) && open[r.ID] })
	}
	var failed []error
	for _, l := range plan.Retire {
		failed = append(failed, k.retire(ctx, l, wanted, serves))
	}
	failed = append(failed, k.tellClosed(ctx, plan))
	stay, err := k.stay(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, r := range rows {
		if r.State == Leaving {
			failed = append(failed, k.end(ctx, r, stay[r.ID], wanted))
		}
	}
	return errors.Join(failed...)
}

// serve tells the pool of a set that is there, and says whether it has an open session.
func (k *Keeper) serve(r Row) (open bool) {
	switch r.State {
	case Serving:
		return k.Pool.Serve(r)
	case Refused:
		k.Pool.Close(r)
	case Unmade, Leaving:
	}
	return false
}

// doubt has GitHub asked again about a set that serves and still has no open session.
func (k *Keeper) doubt(r Row) {
	for _, t := range k.targets {
		if t.credential == r.Credential && t.address.URL == r.Place.URL && time.Since(t.asked) >= unheard {
			t.next = time.Now()
		}
	}
}

// retire lets a set go that is not wanted as it is, once each that takes its place serves. Until
// then it serves on, or nobody would hold its labels. A label of it may have gone to another
// profile of the same group, and then it waits for one that has it too.
func (k *Keeper) retire(ctx context.Context, l Leave, wanted []Wanted, serves func(Wanted) bool) error {
	stays, asked, unread := false, true, Trouble{}
	for _, w := range l.After {
		if w.known() {
			stays = stays || l.State == Serving && !serves(w)
			continue
		}
		stays = true
		if w.at(l.Place) {
			asked, unread = w.Unread.Code != "", w.Unread
		}
	}
	for _, label := range l.Labels {
		holds := func(w Wanted) bool {
			return w.at(l.Place) && (w.Group.Number == 0 || w.Group.Number == l.Group.Number) && labels.Set{Labels: w.Labels}.Holds([]string{label})
		}
		serving := func(w Wanted) bool { return holds(w) && serves(w) }
		stays = stays || l.State == Serving && slices.ContainsFunc(wanted, holds) && !slices.ContainsFunc(wanted, serving)
	}
	if !stays {
		if err := k.Book.Retire(ctx, l.ID); err != nil {
			return fmt.Errorf("retire the scale set %s: %w", l.Name, err)
		}
		k.Pool.Close(l.Row)
		return nil
	}
	k.serve(l.Row)
	if !asked { // What an earlier controller said of it still holds.
		return nil
	}
	return k.note(ctx, l.Row, unread)
}
