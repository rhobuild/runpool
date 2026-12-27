// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// silence is how long the engine may be asked with no answer until Run gives up. Whoever
	// starts the program again gives it the socket of the engine that is there by then.
	silence = 10 * time.Minute
	// clears is how long after the end of a runner somebody waits for its place. Its containers
	// are asked to go again all the same.
	clears = 5 * time.Minute
)

// Shared is what the scale sets of one machine have in common.
type Shared struct {
	Book    Ledger
	Machine Machine
	// Whole is all that the machine has, and Reserve what no runner gets. Swap is why its
	// swap could not be read, if it could not.
	Whole, Reserve Resources
	Swap           error
	Instance       string // whose runners these are, for their names
	Log            *slog.Logger
}

// Served is a scale set that runs here.
type Served struct {
	ScaleSetID int64 // its row
	Profile    string
	Size       Resources // of each of its runners
	GitHub     GitHub
	Hold       *Hold         // of the credential that GitHub is asked with
	Lasts      time.Duration // how long a runner has once it is registered
	Said       Number        // the last one of it, as its row has it
	Last       Standing      // how its last starts went, as its row has it
}

// Pool runs the scale sets of one machine together. One loop counts the runners of each,
// gives the room out and starts or scales down. The runners themselves are in the book alone,
// which it reads each time.
type Pool struct {
	Shared
	crew  Crew
	seats Seats         // of the loop alone
	woken chan struct{} // the loop has something to look at
	many  sync.WaitGroup

	mu     sync.Mutex
	sets   map[int64]*scaleSet
	admits bool
	// silent is since when the engine was asked with no answer, and why is its last error.
	silent time.Time
	why    error
}

// scaleSet is one that the pool serves.
type scaleSet struct {
	Served
	life  *Life
	never bool // no runner of its size fits on this machine

	open     bool // it has a session
	retiring bool // nobody wants it any more
	room     int
	changed  chan struct{} // closed when room is another one

	// These are of the loop alone. unwritten says that the book did not take its last runner, and
	// named has when each one that is too many was last scaled down.
	unwritten bool
	named     map[int64]time.Time
}

// NewPool makes the pool of a machine. It serves nobody, and starts no runner before Admit.
func NewPool(s Shared) *Pool {
	return &Pool{Shared: s, woken: make(chan struct{}, 1), sets: map[int64]*scaleSet{}}
}

// Serve begins to serve a scale set, and does nothing for one that it has. The error is of a
// profile that can never run here. Such a set starts nobody and stops no other, and the
// runners that it has go on to their end.
//
// Each set that may have a runner is served before Run, which leads no runner of another.
func (p *Pool) Serve(s Served) error {
	why := Never(s.Size, p.Whole, p.Reserve, p.Swap)
	p.mu.Lock()
	if p.sets[s.ScaleSetID] == nil {
		p.sets[s.ScaleSetID] = &scaleSet{Served: s, never: why != "", changed: make(chan struct{}), life: New(Parts{
			Book: waking{p.Book, p.wake}, Machine: p.Machine, GitHub: s.GitHub, Hold: s.Hold, Crew: &p.crew,
			ScaleSetID: s.ScaleSetID, Lasts: s.Lasts, Log: p.Log,
		}, s.Last)}
	}
	p.mu.Unlock()
	p.wake()
	if why != "" {
		return fmt.Errorf("the profile %s can never run on this machine: %s", s.Profile, why)
	}
	return nil
}

// Retire is of a scale set that nobody wants any more. It has room for no job, and is
// forgotten once neither the machine nor GitHub has a runner of it.
func (p *Pool) Retire(scaleSetID int64) {
	p.tell(scaleSetID, func(s *scaleSet) { s.retiring = true })
}

// Heard takes how many jobs GitHub says that a set has, as a session opens or in a message
// of it. So the set has a session.
func (p *Pool) Heard(scaleSetID int64, assigned int, opening bool) {
	p.tell(scaleSetID, func(s *scaleSet) {
		said := Number{AssignedJobs: assigned, CountedAt: time.Now()}
		if opening {
			said = s.Said.Opened(said.AssignedJobs, said.CountedAt)
		}
		s.Said, s.open = said, true
	})
}

// Session says whether a set has a session that works. With none it is offered no room. It is
// told again after each message was written down, since that may have completed a job.
func (p *Pool) Session(scaleSetID int64, open bool) {
	p.tell(scaleSetID, func(s *scaleSet) { s.open = open })
}

// Room is how many jobs a set may have, and what is closed when that is another number.
func (p *Pool) Room(scaleSetID int64) (int, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sets[scaleSetID]; s != nil {
		return s.room, s.changed
	}
	return 0, nil
}

// Admit says whether the machine may start runners. When it may not, those that it has go on.
func (p *Pool) Admit(open bool) {
	p.mu.Lock()
	p.admits = open
	p.mu.Unlock()
	p.wake()
}

// Run leads the runners of the machine until the context ends, which ends no runner. It gives
// an error when the engine does not answer any more, and ends none then either. It comes back
// when nobody leads a runner any more.
func (p *Pool) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer p.many.Wait()
	defer stop()
	k := Keeper{Book: p.Book, Machine: watched{p.Machine, p}, Crew: &p.crew, Life: p.life, Log: p.Log}
	p.many.Go(func() { k.Keep(ctx) })
	for told := ""; ; {
		next, err := p.pass(ctx)
		if ctx.Err() != nil {
			return nil
		}
		now := ""
		if err != nil {
			now = err.Error()
		}
		if now != "" && now != told {
			p.Log.Warn("the runners could not all be counted or started", "error", now)
		}
		told = now
		if err := p.lost(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-p.woken:
		case <-time.After(time.Until(next)):
		}
	}
}

// tell changes something of a set, if it is served, and has the loop look at it.
func (p *Pool) tell(scaleSetID int64, change func(*scaleSet)) {
	p.mu.Lock()
	if s := p.sets[scaleSetID]; s != nil {
		change(s)
	}
	p.mu.Unlock()
	p.wake()
}

func (p *Pool) wake() {
	select {
	case p.woken <- struct{}{}:
	default: // It has not looked yet since it was woken before.
	}
}

func (p *Pool) life(scaleSetID int64) *Life {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sets[scaleSetID]; s != nil {
		return s.life
	}
	return nil
}

// lost gives an error once the engine was asked for too long with no answer.
func (p *Pool) lost() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.silent.IsZero() || time.Since(p.silent) < silence {
		return nil
	}
	return fmt.Errorf("the engine has not answered for %s: %w", silence, p.why)
}

// watched is the machine that a Keeper asks each minute, which shows whether it answers.
type watched struct {
	Machine
	pool *Pool
}

func (w watched) Owned(ctx context.Context) ([]string, error) {
	began := time.Now()
	names, err := w.Machine.Owned(ctx)
	w.pool.mu.Lock()
	defer w.pool.mu.Unlock()
	if !errors.Is(err, ErrNoAnswer) && !errors.Is(err, context.DeadlineExceeded) {
		w.pool.silent = time.Time{}
		return names, err
	}
	if w.pool.why = err; w.pool.silent.IsZero() {
		w.pool.silent = began
	}
	return names, err
}

// waking is the book of the runners that a pool leads. It wakes the loop when each one finishes,
// whose job may be out of the number, and again when its place is free.
type waking struct {
	Book
	wake func()
}

func (b waking) MarkRunnerFinished(ctx context.Context, id int64, end End) error {
	defer b.wake()
	return b.Book.MarkRunnerFinished(ctx, id, end)
}

func (b waking) MarkRunnerRemoved(ctx context.Context, id int64) error {
	defer b.wake()
	return b.Book.MarkRunnerRemoved(ctx, id)
}
