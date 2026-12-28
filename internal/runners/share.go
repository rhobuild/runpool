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
	// Served is the set as the pass shares the room by it. It hides that of the scaleSet, which may
	// be told anew at any time.
	Served
	Tally
	rows []Runner
	// number is what its runners were held against, and shown says that one of them showed it,
	// and not GitHub.
	number Number
	shown  bool
	// next is for what it may start its next runner, or nothing, and from when on. starts is that when
	// it may start one now.
	next, starts Purpose
	from         time.Time
	failed       error // what the book refused of it in this pass
}

// pass counts the runners of each set, gives the room out and does what comes of it. It says
// when the next one has to come, if nothing wakes the loop before, and what the book refuses by now.
// lead has a runner that has its row led beside the loop. goesOn is told after each set for which
// the book may have been asked, since one that gives no answer holds each call for seconds.
func (p *Pool) pass(ctx context.Context, lead func(do func(ctx, writing context.Context)), goesOn func()) (next time.Time, failed error) {
	led := p.led()
	rows, err := p.Book.Runners(ctx)
	now := time.Now()
	if err != nil {
		p.shut()
		err = fmt.Errorf("read the runners: %w", err)
		p.warn(ctx, &p.told, err)
		return now.Add(again), err
	}
	tellAbsent(rows, led)
	all := p.count(now, rows, led)
	for _, one := range all {
		one.scaleDown(now)
		one.next, one.from = p.purpose(one.scaleSet)
	}
	starts, trials, next := p.share(now, rows, all)
	for _, one := range starts {
		if !one.asks() {
			continue
		}
		// Those before it may have taken long to be written down. Meanwhile the set or the machine may
		// have closed, a start may have failed, or GitHub may have asked to wait.
		if purpose, from := p.purpose(one.scaleSet); purpose == "" || time.Until(from) > 0 {
			p.wake() // The next pass gives its place to another.
			continue
		}
		one.failed = p.start(ctx, one, lead)
		goesOn()
	}
	var refusals []error
	for _, one := range trials {
		if time.Since(one.refused) >= again {
			p.begin(ctx, one, lead)
		}
		if until := one.refused.Add(again); until.After(now) {
			next, refusals = sooner(next, until), append(refusals, one.refusal)
		}
	}
	calm := true
	for _, one := range all {
		if one.asks() {
			one.failed = p.keep(ctx, one)
			goesOn()
		}
		if one.failed != nil {
			one.refused, one.refusal = time.Now(), one.failed
			p.warn(ctx, &one.told, one.failed)
		}
		if until := one.refused.Add(again); until.After(now) {
			next, calm, refusals = sooner(next, until), false, append(refusals, one.refusal)
		} else if !one.unwritten {
			one.told = nil
		}
	}
	if calm {
		p.told = nil
	}
	return next, errors.Join(refusals...)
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

// tellAbsent tells whoever leads a runner that GitHub has it no more, once its row says so or is over.
// Somebody else writes that down when GitHub cannot be asked for longer than it keeps a runner.
func tellAbsent(rows []Runner, led map[int64]*led) {
	there := map[int64]bool{}
	for _, r := range rows {
		there[r.ID] = r.AbsentAtGitHubSince.IsZero()
	}
	for id, one := range led {
		if !there[id] {
			one.absent.come()
		}
	}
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

// serves says whether a set starts runners at all. It is of whoever has the lock.
func (p *Pool) serves(s *scaleSet) bool { return p.admits && !s.Closed && s.fits }

// purpose says for what a set may start its next runner, and from when on. It is for nothing in one
// that starts none, whose credential nobody is asked for, and in one whose profile has no image. The pool
// is not locked meanwhile, since whoever knows the credential may be telling it of a set.
func (p *Pool) purpose(s *scaleSet) (next Purpose, from time.Time) {
	p.mu.Lock()
	serves, profile := p.serves(s), s.Profile
	p.mu.Unlock()
	if !serves {
		return "", time.Time{}
	}
	told := s.bare
	if s.bare = !p.Book.HasImage(profile); s.bare {
		if !told {
			p.Log.Warn("nobody starts for a profile that has no image", "profile", profile)
		}
		return "", time.Time{}
	}
	return s.life.Next()
}

// count holds the runners of each set against its number.
func (p *Pool) count(now time.Time, rows []Runner, led map[int64]*led) (all []*counted) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range slices.Sorted(maps.Keys(p.sets)) {
		all = append(all, p.sets[id].count(now, rows, led))
	}
	return all
}

// share says to each set how many jobs it may have. It gives one of them for each runner to start,
// the trials that begin, and when time alone changes the answer.
func (p *Pool) share(now time.Time, rows []Runner, all []*counted) (start []*counted, begin []*trial, next time.Time) {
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
	for _, one := range all {
		// Whom the pass before started has a row by now, so no runner of it is missing in these.
		one.over = one.scaleSet.Closed && !one.has(func(r Runner) bool { return r.State != Removed || r.AbsentAtGitHubSince.IsZero() })
		if p.serves(one.scaleSet) && one.Size.Fit(most) > 0 {
			probing := one.next == Probe && one.has(func(r Runner) bool { return r.Purpose == Probe && r.State != Finished && r.State != Removed })
			if one.from.After(now) {
				next = sooner(next, one.from)
			} else if !probing {
				one.starts = one.next
			}
		}
		if !one.Again.IsZero() {
			next = sooner(next, one.Again)
		}
		one.unwritten = one.unwritten && one.Needed > 0
		a := Asker{ScaleSetID: one.ScaleSetID, Size: one.Size, Open: one.open, Held: one.starts == "",
			Live: one.Live, Needed: one.Needed, Waiting: one.number.CountedAt, Due: one.Due}
		// Each asks as a job that is here. A full machine would never have room for a probe, and only
		// another row shows that the book takes them, when the job has gone back to GitHub meanwhile.
		if one.starts == Probe || one.unwritten {
			a.Needed, a.Waiting = 1, now
		}
		askers, by[one.ScaleSetID] = append(askers, a), one
	}
	tries := map[int64]*trial{}
	asks := func(one *trial) { // as a job that is here, as the probe of a set does
		askers = append(askers, Asker{ScaleSetID: one.seat, Size: one.Size, Open: true, Needed: 1, Waiting: now})
		tries[one.seat] = one
	}
	for _, one := range p.trials {
		if !one.Spare && one.Size.Fit(most) > 0 {
			asks(one)
		}
	}
	for _, one := range slices.Clone(p.trials) {
		switch {
		case !one.Spare:
		case one.Size.Fit(spared(now, free, askers)) > 0:
			asks(one)
		default:
			p.answer(one, ErrNoRoom)
		}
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
		if one := tries[id]; one != nil {
			begin = append(begin, one)
		} else {
			start = append(start, by[id])
		}
	}
	return start, begin, next
}

// count holds the runners of a set against its number.
func (s *scaleSet) count(now time.Time, rows []Runner, led map[int64]*led) *counted {
	one := &counted{scaleSet: s, Served: s.Served, number: s.Said}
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

// add gives a new runner its name and its row.
func (p *Pool) add(ctx context.Context, r Runner) (Runner, error) {
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		return r, err
	}
	r.Name, r.State = labels.Runner(r.Profile, p.Instance, random), Creating
	added, err := p.crew.Add(r.Name, func() (Runner, error) { return p.Book.AddRunner(ctx, r, p.Whole.less(p.Reserve)) })
	if err != nil {
		return added, fmt.Errorf("write down a runner of the profile %s: %w", r.Profile, err)
	}
	return added, nil
}

// start gives a set one more runner, and somebody who leads it. When the book refuses what this set
// asks for, it waits as after a start that failed, and the room is for the others.
func (p *Pool) start(ctx context.Context, one *counted, lead func(do func(ctx, writing context.Context))) error {
	r, err := p.add(ctx, Runner{ScaleSetID: one.ScaleSetID, Profile: one.Profile, Size: one.Size, Purpose: one.starts})
	if errors.Is(err, ErrOver) {
		one.unwritten = false
		one.life.pause.fail(&one.life.pause.machine)
		p.wake()
		return err
	}
	if err != nil {
		one.unwritten = true
		return err
	}
	if one.unwritten {
		one.unwritten = false
		p.wake() // It has room again, and may start more than this one.
	}
	lead(func(ctx, writing context.Context) { one.life.Start(ctx, writing, r, one.Lasts) })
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

// keep writes down what a count found. The next one finds again what could not be written. The book
// has no use for what is found of a set that was retired meanwhile.
func (p *Pool) keep(ctx context.Context, one *counted) error {
	if one.has(func(r Runner) bool {
		return (r.State == Finished || r.State == Removed) && r.AbsentFromAssignedJobsSince.IsZero() && r.FinishedAt.Before(one.UncountedBefore)
	}) {
		if err := p.Book.RecordJobsUncounted(ctx, one.ScaleSetID, one.UncountedBefore); err != nil && !errors.Is(err, ErrOver) {
			return fmt.Errorf("write down which jobs of the profile %s are counted no more: %w", one.Profile, err)
		}
	}
	if !one.shown {
		return nil
	}
	if err := p.Book.RecordAssignedJobs(ctx, one.ScaleSetID, one.number); err != nil && !errors.Is(err, ErrOver) {
		return fmt.Errorf("write down how many jobs the profile %s has: %w", one.Profile, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := one.scaleSet; s.Said.CountedAt.Before(one.number.CountedAt) { // GitHub may have said another one since.
		s.Said = one.number
	}
	return nil
}
