// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// counted is a scale set as one pass found it.
type counted struct {
	*scaleSet
	Tally
	rows []Runner
	// number is what its runners were held against. It is proved when one of them showed it,
	// and not GitHub.
	number Number
	proved bool
	starts Purpose // for what it may start a runner now, or nothing
}

// pass counts the runners of each set, gives the room out and does what comes of it. It says
// when the next one has to come, if nothing wakes the loop before.
func (p *Pool) pass(ctx context.Context) (next time.Time, err error) {
	rows, err := p.Book.Runners(ctx)
	now := time.Now()
	if err != nil {
		p.shut()
		return now.Add(again), fmt.Errorf("read the runners: %w", err)
	}
	all, start, next := p.share(now, rows)
	var failed []error
	for _, one := range start {
		failed = append(failed, p.start(ctx, one))
	}
	for _, one := range all {
		one.takeBack(now)
		failed = append(failed, p.keep(ctx, one))
	}
	if err = errors.Join(failed...); err != nil {
		next = sooner(next, now.Add(again))
	}
	return next, err
}

// shut leaves no set any room. With no book nobody can start, and a job that came would be
// spent by waiting.
func (p *Pool) shut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.sets {
		s.announce(0)
	}
}

// share says to each set how many jobs it may have. It gives all of them, one of them for each
// runner to start, and when time alone changes the answer. A set that left is forgotten.
func (p *Pool) share(now time.Time, rows []Runner) (all, start []*counted, next time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next = now.Add(each)
	if !p.silent.IsZero() {
		next = sooner(next, p.silent.Add(silence))
	}
	free := Free(p.Whole, p.Reserve, rows)
	// What stays on the machine for too long is as a part of the reserve: a size that does not
	// fit beside it would have room kept without end.
	most := Free(p.Whole, p.Reserve, slices.DeleteFunc(slices.Clone(rows), func(r Runner) bool {
		return r.State != Ended || now.Sub(r.Ended) < clears
	}))
	var askers []Asker
	by := map[int64]*counted{}
	for _, set := range slices.Sorted(maps.Keys(p.sets)) {
		one := p.sets[set].count(now, rows)
		if one.leaves && !one.has(func(r Runner) bool { return r.State != Gone || r.Left.IsZero() }) {
			one.announce(0)
			delete(p.sets, set)
			continue
		}
		if p.admits && !one.leaves && !one.never && one.Size.Fit(most) > 0 {
			purpose, from := one.life.Next()
			proves := purpose == Proof && one.has(func(r Runner) bool { return r.Purpose == Proof && r.State != Ended && r.State != Gone })
			if from.After(now) {
				next = sooner(next, from)
			} else if !proves {
				one.starts = purpose
			}
		}
		if !one.Again.IsZero() {
			next = sooner(next, one.Again)
		}
		one.unwritten = one.unwritten && one.Needed > 0
		a := Asker{Set: set, Size: one.Size, Open: one.open, Held: one.starts == "",
			Live: one.Live, Needed: one.Needed, Waiting: one.number.At, Due: one.Due}
		// Each asks as a job that is here. A full machine would never have room for a proof, and only
		// another row shows that the book takes them, when the job has gone back to GitHub meanwhile.
		if one.starts == Proof || one.unwritten {
			a.Needed, a.Waiting = 1, now
		}
		all, askers, by[set] = append(all, one), append(askers, a), one
	}
	turn := p.seats.Next(now, free, askers)
	if !turn.Again.IsZero() {
		next = sooner(next, turn.Again)
	}
	for _, one := range all {
		room := turn.Announce[one.Set]
		if one.starts == Proof || one.unwritten { // Until it is over a job would be spent by waiting.
			room = 0
		}
		one.announce(room)
	}
	for _, set := range turn.Start {
		start = append(start, by[set])
	}
	return all, start, next
}

// count holds the runners of a set against its number.
func (s *scaleSet) count(now time.Time, rows []Runner) *counted {
	one := &counted{scaleSet: s, number: s.Said}
	for _, r := range rows {
		if r.Set == s.Set {
			one.rows = append(one.rows, r)
		}
	}
	one.Tally = Count(now, one.number, one.rows)
	// The life is asked once the rows were read, and knows why a runner ended before its row
	// does. So the number that started one in vain is not there to start the next.
	if said := one.number.Proved(one.Busy, s.life.noneWaited()); said != one.number {
		one.number, one.proved, one.Tally = said, true, Count(now, said, one.rows)
	}
	return one
}

func (one *counted) has(is func(Runner) bool) bool { return slices.ContainsFunc(one.rows, is) }

// announce changes the room of a set, and tells whoever listens for it.
func (s *scaleSet) announce(room int) {
	if room == s.room {
		return
	}
	s.room = room
	close(s.changed)
	s.changed = make(chan struct{})
}

// start gives a runner its row, and somebody who leads it.
func (p *Pool) start(ctx context.Context, one *counted) error {
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	r := Runner{Name: labels.Runner(one.Profile, p.Instance, random), Set: one.Set, Profile: one.Profile,
		Size: one.Size, Purpose: one.starts, State: Creating}
	r, err := p.crew.Add(r.Name, func() (Runner, error) { return p.Book.Add(ctx, r, p.Whole.less(p.Reserve)) })
	if one.unwritten = err != nil; err != nil {
		return fmt.Errorf("write down a runner of the profile %s: %w", one.Profile, err)
	}
	p.many.Go(func() { one.life.Start(ctx, r) })
	return nil
}

// takeBack takes back the runners that are too many. One that stays has a job of which it did
// not tell yet, or GitHub did not answer, so it is named once a minute and not at each pass.
func (one *counted) takeBack(now time.Time) {
	named := map[int64]time.Time{}
	for _, id := range one.Back {
		at := one.named[id]
		if now.Sub(at) >= each {
			at = now
			one.life.TakeBack(id)
		}
		named[id] = at
	}
	one.named = named
}

// keep writes down what a count found. The next one finds again what could not be written.
func (p *Pool) keep(ctx context.Context, one *counted) error {
	if one.has(func(r Runner) bool {
		return (r.State == Ended || r.State == Gone) && r.Settled.IsZero() && r.Ended.Before(one.Settle)
	}) {
		if err := p.Book.Settle(ctx, one.Set, one.Settle); err != nil {
			return fmt.Errorf("settle the runners of the profile %s: %w", one.Profile, err)
		}
	}
	if !one.proved {
		return nil
	}
	if err := p.Book.Counted(ctx, one.Set, one.number.Assigned); err != nil {
		return fmt.Errorf("write down how many jobs the profile %s has: %w", one.Profile, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := one.scaleSet; s.Said.At.Before(one.number.At) { // GitHub may have said another one since.
		s.Said = one.number
	}
	return nil
}
