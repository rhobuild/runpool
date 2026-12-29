// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import "context"

// Fault is how a call goes wrong.
type Fault struct {
	skip  int // how many calls it lets pass first
	times int // how many it reaches then, or zero for all until it is mended
	err   error
	form  form
	of    func(Call) bool // which calls it reaches, or nil for each
}

type form int

const (
	refused form = iota
	done
	never
	endless
)

// Times refuses the next n calls with an error, and nothing is done.
func Times(n int, err error) Fault { return Fault{times: n, err: err} }

// Always refuses each call with an error until it is mended.
func Always(err error) Fault { return Fault{err: err} }

// Done does what the next n calls ask, and gives an error that says it did not.
// One that would go on ends there: Output with the lines that there are by then,
// and Wait and Changes with none.
func Done(n int, err error) Fault { return Fault{times: n, err: err, form: done} }

// Never gives no answer until the context of the call ends.
func Never() Fault { return Fault{form: never} }

// Endless gives an Output of lines that nobody wrote and that never end. The
// other calls have one answer, so of them it is Never.
func Endless() Fault { return Fault{form: endless} }

// After lets n calls pass before the fault, so that a test breaks each one of a
// long work in its turn.
func (f Fault) After(n int) Fault {
	f.skip = n
	return f
}

// Of has the fault reach the calls of which the test says so. It is asked as each one comes, and
// may end whoever calls. It may not call the engine.
func (f Fault) Of(which func(Call) bool) Fault {
	f.of = which
	return f
}

type broken struct {
	Fault
	came int
}

// Break gives a fault to a call, in the place of the one that it had. What it
// returns mends it.
func (e *Engine) Break(call Call, fault Fault) (mend func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := &broken{Fault: fault}
	e.faults[call] = b
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.faults[call] == b {
			delete(e.faults, call)
		}
	}
}

// faultOf is the fault that reaches a call now, and spends it.
func (e *Engine) faultOf(call Call) *Fault {
	for _, at := range []Call{call, Everything} {
		b := e.faults[at]
		if b == nil || b.of != nil && !b.of(call) {
			continue
		}
		if b.came++; b.came <= b.skip {
			continue
		}
		if b.times > 0 && b.came == b.skip+b.times {
			delete(e.faults, at)
		}
		return &b.Fault
	}
	return nil
}

// play is a call that goes wrong. The end of its context has a cause.
func play[T any](ctx context.Context, end context.CancelCauseFunc, call Call, fault Fault, do func(ctx context.Context) (T, error)) (answer T, err error) {
	switch fault.form {
	case refused:
	case done:
		if call == Output || call == Wait || call == Changes {
			end(fault.err) // so it gives what there is, and waits for no more
		}
		lost, err := do(ctx)
		if call == Output {
			answer = lost // how much it dropped is said beside an error too
		}
		if err != nil {
			return answer, err
		}
	case endless:
		if call == Output {
			return do(context.WithValue(ctx, endless, true))
		}
		fallthrough
	case never:
		<-ctx.Done()
		return answer, context.Cause(ctx)
	}
	return answer, fault.err
}
