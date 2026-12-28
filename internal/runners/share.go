// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"crypto/rand"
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
	// number is what its runners were held against, and shown says that one of them showed it,
	// and not GitHub.
	number Number
	shown  bool
	starts Purpose // for what it may start a runner now, or nothing
	failed error   // what the book refused of it in this pass
}

// pass counts the runners of each set, gives the room out and does what comes of it. It says
// when the next one has to come, if nothing wakes the loop before.
func (p *Pool) pass(ctx context.Context, start func(*Life, Runner)) (next time.Time) {
	led := p.led()
	rows, err := p.Book.Runners(ctx)
	now := time.Now()
	if err != nil {
		p.shut()
		p.warn(ctx, &p.told, fmt.Errorf("read the runners: %w", err))
		return now.Add(again)
	}
	all, starts, next := p.share(now, rows, led)
	for _, one := range starts {
		if one.asks() {
			one.failed = p.start(ctx, one, start)
		}
	}
	calm := true
	for _, one := range all {
		one.scaleDown(now)
		if one.asks() {
			one.failed = p.keep(ctx, one)
		}
		if one.failed != nil {
			one.refused = time.Now()
			p.warn(ctx, &one.told, one.failed)
		}
		if until := one.refused.Add(again); until.After(now) {
			next, calm = sooner(next, until), false
		} else if !one.unwritten {
			one.told = nil
		}
	}
	if calm {
		p.told = nil
	}
	return next
}

// led is whom this controller leads, by the id of the row. A pass asks for it before it reads the
// rows. The leader of a runner goes once the book has its last step, so whoever was led and is not
// any more may be alive in rows that were read a moment before.
func (p *Pool) led() map[int64]*led {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := map[int64]*led{}
	for _, s := range p.sets {
		s.life.whom(all)
	}
	return all
}

// asks says whether the book may be asked for something of a set. It is left for a while after it
// refused, however often the loop is woken.
func (one *counted) asks() bool { return one.failed == nil && time.Since(one.refused) >= again }

// warn logs why a pass did not do all that it had to, but for one that a stop cut.
func (p *Pool) warn(ctx context.Context, told *reasons, why error) {
	if ctx.Err() == nil && told.news(why) {
		p.Log.Warn("the runners could not all be counted or started", "error", why)
	}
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
// runner to start, and when time alone changes the answer. A set that is retiring is forgotten
// once neither the machine nor GitHub has a runner of it.
func (p *Pool) share(now time.Time, rows []Runner, led map[int64]*led) (all, start []*counted, next time.Time) {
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
		return r.State != Finished || now.Sub(r.FinishedAt) < clears
	}))
	var askers []Asker
	by := map[int64]*counted{}
	for _, id := range slices.Sorted(maps.Keys(p.sets)) {
		one := p.sets[id].count(now, rows, led)
		if one.retiring && !one.has(func(r Runner) bool { return r.State != Removed || r.AbsentAtGitHubSince.IsZero() }) {
			one.announce(0)
			delete(p.sets, id)
			continue
		}
		if p.admits && !one.retiring && !one.never && one.Size.Fit(most) > 0 {
			purpose, from := one.life.Next()
			probing := purpose == Probe && one.has(func(r Runner) bool { return r.Purpose == Probe && r.State != Finished && r.State != Removed })
			if from.After(now) {
				next = sooner(next, from)
			} else if !probing {
				one.starts = purpose
			}
		}
		if !one.Again.IsZero() {
			next = sooner(next, one.Again)
		}
		one.unwritten = one.unwritten && one.Needed > 0
		a := Asker{ScaleSetID: id, Size: one.Size, Open: one.open, Held: one.starts == "",
			Live: one.Live, Needed: one.Needed, Waiting: one.number.CountedAt, Due: one.Due}
		// Each asks as a job that is here. A full machine would never have room for a probe, and only
		// another row shows that the book takes them, when the job has gone back to GitHub meanwhile.
		if one.starts == Probe || one.unwritten {
			a.Needed, a.Waiting = 1, now
		}
		all, askers, by[id] = append(all, one), append(askers, a), one
	}
	turn := p.seats.Next(now, free, askers)
	if !turn.Again.IsZero() {
		next = sooner(next, turn.Again)
	}
	for _, one := range all {
		room := turn.Announce[one.ScaleSetID]
		if one.starts == Probe || one.unwritten { // Until it is over a job would be spent by waiting.
			room = 0
		}
		one.announce(room)
	}
	for _, id := range turn.Start {
		start = append(start, by[id])
	}
	return all, start, next
}

// count holds the runners of a set against its number.
func (s *scaleSet) count(now time.Time, rows []Runner, led map[int64]*led) *counted {
	one := &counted{scaleSet: s, number: s.Said}
	var known []Runner
	for _, r := range rows {
		if r.ScaleSetID == s.ScaleSetID {
			one.rows, known = append(one.rows, r), append(known, led[r.ID].known(r))
		}
	}
	one.Tally = Count(now, one.number, known)
	// The life is asked once the rows were read, and knows why a runner finished before its
	// row does. So the number that started one in vain is not there to start the next.
	if said := one.number.Shown(one.Busy, s.life.noneWaited()); said != one.number {
		one.number, one.shown, one.Tally = said, true, Count(now, said, known)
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
func (p *Pool) start(ctx context.Context, one *counted, lead func(*Life, Runner)) error {
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	r := Runner{Name: labels.Runner(one.Profile, p.Instance, random), ScaleSetID: one.ScaleSetID, Profile: one.Profile,
		Size: one.Size, Purpose: one.starts, State: Creating}
	r, err := p.crew.Add(r.Name, func() (Runner, error) { return p.Book.AddRunner(ctx, r, p.Whole.less(p.Reserve)) })
	if err != nil {
		one.unwritten = true
		return fmt.Errorf("write down a runner of the profile %s: %w", one.Profile, err)
	}
	if one.unwritten {
		one.unwritten = false
		p.wake() // It has room again, and may start more than this one.
	}
	lead(one.life, r)
	return nil
}

// scaleDown ends the runners that are too many. One that stays has a job of which it did
// not tell yet, or GitHub did not answer, so it is named once a minute and not at each pass.
func (one *counted) scaleDown(now time.Time) {
	named := map[int64]time.Time{}
	for _, id := range one.Excess {
		at := one.named[id]
		if now.Sub(at) >= each {
			at = now
			one.life.ScaleDown(id)
		}
		named[id] = at
	}
	one.named = named
}

// keep writes down what a count found. The next one finds again what could not be written.
func (p *Pool) keep(ctx context.Context, one *counted) error {
	if one.has(func(r Runner) bool {
		return (r.State == Finished || r.State == Removed) && r.AbsentFromAssignedJobsSince.IsZero() && r.FinishedAt.Before(one.UncountedBefore)
	}) {
		if err := p.Book.RecordJobsUncounted(ctx, one.ScaleSetID, one.UncountedBefore); err != nil {
			return fmt.Errorf("write down which jobs of the profile %s are counted no more: %w", one.Profile, err)
		}
	}
	if !one.shown {
		return nil
	}
	if err := p.Book.RecordAssignedJobs(ctx, one.ScaleSetID, one.number.AssignedJobs); err != nil {
		return fmt.Errorf("write down how many jobs the profile %s has: %w", one.Profile, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := one.scaleSet; s.Said.CountedAt.Before(one.number.CountedAt) { // GitHub may have said another one since.
		s.Said = one.number
	}
	return nil
}
