// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// memory is the book of a machine. Like the one of the product it shows no runner that is over,
// and its moments are whole milliseconds.
type memory struct {
	added func(set int64)

	mu    sync.Mutex
	last  int64
	rows  map[int64]*Runner
	said  map[int64]Number   // of each set
	stood map[int64]Standing // of each set
	// ends counts how the runners ended, and fails is the error of each call that it names.
	ends  map[string]int
	fails map[string]error
	// after has what is done once a call was written, and before it gives its answer.
	after map[string]func()
}

// stamp is now, as a row has it.
func stamp() time.Time { return time.Now().Truncate(tick) }

var errDisk = errors.New("the disk is full")

// change does something to a row, or to all when its number is 0.
func (m *memory) change(call string, id int64, do func(r *Runner)) error {
	m.mu.Lock()
	err, after := m.fails[call], m.after[call]
	if err == nil {
		m.all(id, do)
	}
	m.mu.Unlock()
	if err == nil && after != nil {
		after()
	}
	return err
}

// all is of whoever holds the lock.
func (m *memory) all(id int64, do func(r *Runner)) {
	for _, r := range m.rows {
		if id == 0 || r.ID == id {
			do(r)
		}
		if r.State == Gone && !r.Left.IsZero() && !r.Settled.IsZero() {
			delete(m.rows, r.ID)
		}
	}
}

// breaks gives a call an error from now on, or none.
func (m *memory) breaks(call string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fails[call] = err
}

func (m *memory) Ready(_ context.Context, id int64) error {
	return m.change("ready", id, func(r *Runner) { r.State = Ready })
}

func (m *memory) Ordered(_ context.Context, id, number int64, deadline time.Time) error {
	return m.change("ordered", id, func(r *Runner) { r.State, r.Number, r.Ordered, r.Deadline = Ordered, number, stamp(), deadline })
}

func (m *memory) Busy(_ context.Context, id int64) error {
	return m.change("busy", id, func(r *Runner) { r.Busy = stamp() })
}

func (m *memory) Ended(_ context.Context, id int64, end End) error {
	return m.change("ended", id, func(r *Runner) {
		r.State, r.Ended = Ended, stamp()
		if end.NoJob {
			r.Settled = r.Ended
		}
		m.ends[end.Outcome]++
	})
}

func (m *memory) Gone(_ context.Context, id int64) error {
	return m.change("gone", id, func(r *Runner) { r.State = Gone })
}

func (m *memory) Left(_ context.Context, id int64) error {
	return m.change("left", id, func(r *Runner) { r.Left = stamp() })
}

func (m *memory) Settle(_ context.Context, set int64, before time.Time) error {
	return m.change("settle", 0, func(r *Runner) {
		if r.Set == set && r.Settled.IsZero() && (r.State == Ended || r.State == Gone) && r.Ended.Before(before) {
			r.Settled = stamp()
		}
	})
}

// heard is a message as whoever listens writes it down, with the runners whose jobs are over.
func (m *memory) heard(set int64, assigned int, completed []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.said[set] = Number{Assigned: assigned, At: stamp()}
	m.all(0, func(r *Runner) {
		if slices.Contains(completed, r.Name) && r.Settled.IsZero() {
			r.Settled = stamp()
		}
	})
}

func (m *memory) Counted(_ context.Context, set int64, assigned int) error {
	m.heard(set, assigned, nil)
	return m.change("counted", -1, nil) // Of no row, for whoever waits for the call.
}

func (m *memory) StartFailed(_ context.Context, set int64, wait time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stood[set] = Standing{m.stood[set].Failures + 1, stamp().Add(wait)}
	return nil
}

func (m *memory) StartWorked(_ context.Context, set int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.stood, set)
	return nil
}

// stands is how the last starts of a set went.
func (m *memory) stands(set int64) Standing {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stood[set]
}

func (m *memory) Runners(context.Context) (all []Runner, err error) {
	err = m.change("runners", 0, func(r *Runner) { all = append(all, *r) })
	return all, err
}

func (m *memory) Add(_ context.Context, r Runner, room Size) (Runner, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails["add"]; err != nil {
		return Runner{}, err
	}
	if r.Profile == "" {
		return Runner{}, fmt.Errorf("the runner %s has no profile", r.Name)
	}
	var all []Runner
	m.all(0, func(r *Runner) { all = append(all, *r) })
	if r.Size.Fit(Free(room, Size{}, all)) == 0 {
		return Runner{}, fmt.Errorf("there is no room for %s", r.Name)
	}
	m.last++
	r.ID = m.last
	m.rows[r.ID] = &r
	m.added(r.Set)
	return r, nil
}

// engine is where the runners are. What runs there goes on without a controller.
type engine struct {
	*hub
	ctx    context.Context // of the test
	boots  time.Duration   // how long a runner takes to be ready, or to fail
	broken int64           // the set whose runners fail
	stuck  string          // the runner that is not removed
	clears time.Duration   // how long it takes to remove one
	fails  error           // of each call, which waits in vain when it is the end of its time
	vain   time.Time       // when it was first asked and gave no answer
	there  map[string]*container
}

type container struct {
	busy, over *event
	stop       *event
	exit       Exit
}

// errGone is of an engine where nobody listens, which is known at once.
var errGone = fmt.Errorf("%w: the connection was refused", ErrNoAnswer)

func (e *engine) answers(ctx context.Context) error {
	e.mu.Lock()
	why := e.fails
	if errors.Is(why, ErrNoAnswer) || errors.Is(why, context.DeadlineExceeded) {
		e.vain = sooner(e.vain, time.Now())
	}
	e.mu.Unlock()
	if errors.Is(why, context.DeadlineExceeded) {
		<-ctx.Done()
		return ctx.Err()
	}
	return cmp.Or(why, ctx.Err())
}

func (e *engine) Run(ctx context.Context, r Runner, ask func(context.Context) (secret.Text, error), tell Tell) (Exit, error) {
	if err := e.answers(ctx); err != nil {
		return Exit{}, err
	}
	c := &container{busy: newEvent(), over: newEvent(), stop: newEvent()}
	e.mu.Lock()
	e.there[r.Name] = c
	boots, broken := e.boots, e.broken == r.Set
	e.mu.Unlock()
	if err := rest(ctx, boots); err != nil {
		return Exit{}, err
	}
	if broken {
		return Exit{}, errors.New("its image has no program")
	}
	if _, err := ask(ctx); err != nil {
		return Exit{}, err
	}
	go e.program(c, r.Name)
	return e.Stay(ctx, r.Name, tell)
}

func (e *engine) Stay(ctx context.Context, name string, tell Tell) (Exit, error) {
	c := e.container(name)
	if c == nil {
		return Exit{}, ErrNotThere
	}
	ctx, end := context.WithCancel(ctx)
	defer end()
	go c.busy.then(ctx, tell.Busy)
	select {
	case <-c.over.is:
		if c.busy.came() {
			tell.Busy()
		}
		return c.exit, nil
	case <-ctx.Done():
		return Exit{}, ctx.Err()
	}
}

func (e *engine) container(name string) *container {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.there[name]
}

func (e *engine) Stop(ctx context.Context, name string) error {
	if err := e.answers(ctx); err != nil {
		return err
	}
	if c := e.container(name); c != nil {
		c.stop.come()
	}
	return nil
}

func (e *engine) Remove(ctx context.Context, name string) error {
	if err := cmp.Or(e.answers(ctx), rest(ctx, e.clears)); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stuck == name {
		return errors.New("the device is busy")
	}
	delete(e.there, name)
	return nil
}

func (e *engine) Owned(ctx context.Context) ([]string, error) {
	if err := e.answers(ctx); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Sorted(maps.Keys(e.there)), nil
}

// program is the runner in its container: it takes one job, or ends when GitHub lets it go.
func (e *engine) program(c *container, name string) {
	r := e.connect(name)
	code := 0
	select {
	case j := <-r.job:
		c.busy.come()
		select {
		case <-time.After(j.lasts):
			j.set.complete(j, name)
			<-time.After(j.set.seen)
		case <-c.stop.is:
			code = 143
		case <-e.ctx.Done():
			return
		}
	case <-r.gone.is:
	case <-c.stop.is:
		code = 143
	case <-e.ctx.Done():
		return
	}
	c.exit = Exit{code, time.Now()}
	c.over.come()
}
