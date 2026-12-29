// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package statetest

import (
	"bytes"
	"context"
	"strings"
	"sync"
)

// Call is what the store asks of SQLite, and what a test can break.
type Call string

const (
	Everything Call = "Everything" // Reads and Writes
	Reads      Call = "Reads"      // each View, before its function is called
	Writes     Call = "Writes"     // each Update, before its function is called

	// Statements are all of them. The first one of a View or an Update is of the
	// store itself, which asks for the form of the file.
	Statements Call = "Statements"
	// Rows are those after the first of a read, since SQLite gives that one with
	// its answer. Only whoever reads them has the error.
	Rows Call = "Rows"
	// Commits are of each Update whose function gave no error. A small change on
	// a disk that is full fails here, after all of the function went well. One that
	// wrote nothing asks nothing of a disk, and fails here alone.
	Commits Call = "Commits"
)

// Fault is how a call goes wrong.
type Fault struct {
	skip  int // how many calls it lets pass first
	times int // how many it reaches then, or zero for all until it is mended
	err   error
	form  form
	of    func(change string) bool // which commits it reaches, or nil for each

	goesOn chan struct{} // closed when a disk that hangs does
}

type form int

const (
	refused form = iota
	done
	never
	hangs
)

// Times refuses the next n calls with an error. Nothing of their change stays,
// whichever of its calls it was.
func Times(n int, err error) Fault { return Fault{times: n, err: err} }

// Always refuses each call with an error until it is mended.
func Always(err error) Fault { return Fault{err: err} }

// Done calls the functions of the next n looks or changes, and gives an error at
// their end. No program that goes on finds such a change, as the promise of
// Update says. The next start finds it, unless one that wrote something was kept
// since: so does a disk that fails once it has written all. A store that is closed
// in order forgets it, but not while the disk still fails or a command reads, so
// here the next start finds it then too. Statements and Rows have no such case.
func Done(n int, err error) Fault { return Fault{times: n, err: err, form: done} }

// Never gives no answer until the context of the call ends, or the limit that
// the store sets to each, as when another process writes for long. Commits have no
// such case, and have Hangs.
func Never() Fault { return Fault{form: never} }

// Hangs is a disk that does not answer until it is mended. SQLite waits for it in
// a commit, whatever the context of the call says, and the change is kept. It is of
// Commits alone, and the others have Never.
func Hangs() Fault { return Fault{form: hangs, goesOn: make(chan struct{})} }

// After lets n calls pass before the fault, so that a test breaks each one of a
// long work in its turn.
func (f Fault) After(n int) Fault {
	f.skip = n
	return f
}

// Of has a fault of Commits reach those of which the test says so. It is asked as each one comes, by
// the names that sqlc gives to the statements that write in the change, and may end whoever makes
// it. It may not call the store.
func (f Fault) Of(which func(change string) bool) Fault {
	f.of = which
	return f
}

// answer is the error of a call that goes wrong, when it comes.
func (f *Fault) answer(ctx context.Context) error {
	if f.form == never {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

type broken struct {
	Fault
	came int
}

// plan is what a test has asked of one store, and what came.
type plan struct {
	mu     sync.Mutex
	faults map[Call]*broken
	calls  map[Call]int
	lost   []byte // the file with a change that only the next start finds
	before []byte // and with no such change
}

// Break gives a fault to a call, in the place of the one that it had. What it
// returns mends it. A call that never goes wrong in that way fails the test, since
// what it would learn is of no store.
func (s *Store) Break(call Call, fault Fault) (mend func()) {
	s.t.Helper()
	if fault.form == done && (call == Statements || call == Rows) || fault.form == never && call == Commits ||
		(fault.form == hangs || fault.of != nil) && call != Commits {
		s.t.Fatalf("SQLite has no such fault of its %s", call)
	}
	p, b := s.plan, &broken{Fault: fault}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.faults[call] = b
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.faults[call] == b {
			delete(p.faults, call)
		}
		if fault.form == hangs {
			close(fault.goesOn)
		}
	})
}

// Calls is how many times something was asked since the store was opened,
// whatever was answered.
func (s *Store) Calls(call Call) int {
	s.plan.mu.Lock()
	defer s.plan.mu.Unlock()
	return s.plan.calls[call]
}

// came counts a call, and gives the fault that reaches it, which it spends. A commit has the names
// of the statements that write in it.
func (p *plan) came(call Call, change ...string) *Fault {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := []Call{call}
	if call == Reads || call == Writes {
		names = append(names, Everything)
	}
	for _, name := range names {
		p.calls[name]++
	}
	for _, name := range names {
		b := p.faults[name]
		if b == nil || b.of != nil && !b.of(strings.Join(change, " ")) {
			continue
		}
		if b.came++; b.came <= b.skip {
			continue
		}
		if b.times > 0 && b.came == b.skip+b.times {
			delete(p.faults, name)
		}
		return &b.Fault
	}
	return nil
}

// lose leaves a change to the next start alone. One that wrote nothing leaves
// there what was lost before it.
func (p *plan) lose(with, without []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !bytes.Equal(with, without) {
		p.lost, p.before = with, without
	}
}

// keep is of a change that stays. It takes the place of the one that was lost,
// if it wrote anything.
func (p *plan) keep(file func() ([]byte, error)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lost == nil {
		return nil
	}
	now, err := file()
	if !bytes.Equal(now, p.before) {
		p.lost = nil
	}
	return err
}
