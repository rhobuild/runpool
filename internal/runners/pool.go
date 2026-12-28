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
	// Passes takes up one who works for the pool, by the name that a person calls him, and gives what
	// he tells once each pass of his has ended: what it failed with, or nothing. In a pass that may take
	// long he tells after each part what the one before failed with. Neither may wait.
	Passes func(who string) (passed func(failed error))
	Log    *slog.Logger
}

// Served is a scale set that runs here.
type Served struct {
	ScaleSetID int64 // its row
	Profile    string
	// Size is that of each runner that it starts. It is zero when its profile left the
	// configuration: nobody says any more what a runner of it takes, so it starts none.
	Size Resources
	// Closed is of a set that takes no job and starts nobody, as Close leaves one. So enters one
	// whose runners are to be led before anybody knows whether it is still wanted.
	Closed bool
	GitHub Access
	Lasts  time.Duration // how long a runner that it starts has once it is registered
	// Said is its last number, and Last how its last starts went, both as its row has them. They
	// count as the set enters. After that the pool knows them better than the row.
	Said Number
	Last Standing
}

// Pool runs the scale sets of one machine together. One loop counts the runners of each,
// gives the room out and starts or scales down. The runners themselves are in the book alone,
// which it reads each time.
type Pool struct {
	Shared
	crew  Crew
	seats Seats         // of the loop alone
	told  reasons       // of the loop alone: what was logged of a book that cannot be read
	woken chan struct{} // the loop has something to look at
	many  sync.WaitGroup
	// probes leads the runners of no scale set, about which GitHub is asked nothing.
	probes *Life

	mu     sync.Mutex
	sets   map[int64]*scaleSet
	admits bool
	trials []*trial // that wait for room, in the order in which they came
	asked  int64    // how many came
	over   bool     // Run has ended, or is about to
	// silent is since when the engine was asked with no answer, and why is its last error.
	silent time.Time
	why    error
}

// scaleSet is one that the pool has, closed or not. It stays for as long as the pool lives, since
// whoever serves it again does not say how its starts went.
type scaleSet struct {
	Served
	life *Life
	fits bool // a runner of its size does on this machine, when it has no other

	open    bool // it has a session
	over    bool // the last pass found it closed, and no runner of it
	room    int
	changed chan struct{} // closed when room is another one

	// These are of the loop alone. unwritten says that the book did not take its last runner, and may
	// take none of any set, refused is when the book last refused something of it, and refusal what it
	// said. told has what was logged of that, and named has when each one that is too many was last
	// scaled down. bare says that its profile had no image when that was last asked, which is logged once.
	unwritten bool
	bare      bool
	refused   time.Time
	refusal   error
	told      reasons
	named     map[int64]time.Time
}

// NewPool makes the pool of a machine. It serves nobody, and starts no runner before Admit.
func NewPool(s Shared) *Pool {
	p := &Pool{Shared: s, woken: make(chan struct{}, 1), sets: map[int64]*scaleSet{}}
	p.probes = New(Parts{Book: p.Book, Machine: p.Machine, GitHub: func() (GitHub, *Hold) { return nil, nil },
		Crew: &p.crew, Wake: p.wake, Log: p.Log}, Standing{})
	return p
}

// Serve has a scale set as it is told, which may be told again at any time. What is told last counts:
// who asks GitHub at once, and the rest for the runners that start from the next pass on. So it opens
// a set that was closed, which goes on from its number and its failures: the pause after a start that
// failed is not over sooner.
//
// The error is of a profile that can never run here. Such a set starts nobody and stops no other,
// and the runners that it has go on to their end.
//
// Each set that may have a runner enters before Run, closed if need be, since nobody leads a runner
// of another.
func (p *Pool) Serve(s Served) error {
	why := Never(s.Size, p.Whole, p.Reserve, p.Swap)
	p.mu.Lock()
	one := p.sets[s.ScaleSetID]
	if one == nil {
		one = &scaleSet{changed: make(chan struct{})}
		one.life = New(Parts{Book: p.Book, Machine: p.Machine, GitHub: p.accessOf(one), Crew: &p.crew,
			ScaleSetID: s.ScaleSetID, Wake: p.wake, Log: p.Log}, s.Last)
		p.sets[s.ScaleSetID] = one
	} else {
		s.Said = one.Said
	}
	one.Served, one.fits = s, why == ""
	if s.Closed {
		one.announce(0)
	}
	p.mu.Unlock()
	p.wake()
	if why != "" && s.Size != (Resources{}) { // With no size there is no profile to correct.
		return fmt.Errorf("the profile %s can never run on this machine: %s", s.Profile, why)
	}
	return nil
}

// Close has a scale set take no job and start nobody from now on, until it is served again. Its
// runners go on to their end, with one that is being written down just now. One that waits for a job
// does so for as long as in any other set. So a job that GitHub has given to the set by now runs when
// it has a runner for it, and goes back to GitHub when it has none.
//
// It says whether the set is over: the pool never had it, or the last pass found it closed already
// and that neither the machine nor GitHub has a runner of it. GitHub may still count a job for it
// then. It may be told again until it is over.
func (p *Pool) Close(scaleSetID int64) (over bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sets[scaleSetID]
	if s == nil {
		return true
	}
	s.Closed = true
	s.announce(0)
	p.wake()
	return s.over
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

// Run leads the runners of the machine until stop is closed, which ends no runner. It gives an
// error when the engine does not answer any more, and ends none then either. It comes back when
// nobody leads a runner any more: for what the book does not have by then it is asked once more, in
// a few seconds. When ctx ends, everything stays as it is.
func (p *Pool) Run(ctx context.Context, stop <-chan struct{}) error {
	writing, enough := context.WithCancel(ctx)
	defer enough()
	ctx, end := context.WithCancel(ctx)
	defer p.many.Wait()
	defer p.end()
	defer end()
	go func() {
		select {
		case <-stop:
			end()
		case <-ctx.Done():
		}
		select {
		case <-time.After(grace):
			enough()
		case <-writing.Done():
		}
	}()
	passed := p.Passes("the count of the runners")
	k := Keeper{Book: p.Book, Machine: watched{p.Machine, p}, Crew: &p.crew, Life: p.life,
		Passed: p.Passes("the look for runners that nobody leads"), Log: p.Log}
	p.many.Go(func() { k.Keep(ctx, writing) })
	lead := func(do func(ctx, writing context.Context)) { p.many.Go(func() { do(ctx, writing) }) }
	var last error
	for {
		next, failed := p.pass(ctx, lead, func() { passed(last) })
		if ctx.Err() != nil {
			return nil
		}
		last = failed
		passed(last)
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

// accessOf gives who asks GitHub about a set, as it was told last.
func (p *Pool) accessOf(s *scaleSet) Access {
	return func() (GitHub, *Hold) {
		p.mu.Lock()
		access := s.GitHub
		p.mu.Unlock()
		return access()
	}
}

func (p *Pool) life(scaleSetID int64) *Life {
	if scaleSetID == 0 {
		return p.probes
	}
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
