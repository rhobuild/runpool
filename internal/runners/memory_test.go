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
	// ends counts how the runners finished, asked the calls that change something, and fails is the
	// error of each call that it names. "add 1" is that of the runners of the set 1.
	ends  map[string]int
	asked int
	fails map[string]error
	bare  string            // the profile that has no image
	after map[string]func() // what then asks for
}

// stamp is now, as a row has it.
func stamp() time.Time { return time.Now().Truncate(tick) }

var errDisk = errors.New("the disk is full")

// keep does what a call asks for, unless it fails.
func (m *memory) keep(call string, do func()) error {
	m.mu.Lock()
	err, after := m.fails[call], m.after[call]
	if err == nil {
		do()
	}
	if call != "runners" {
		m.asked++
	}
	m.mu.Unlock()
	if err == nil && after != nil {
		after()
	}
	return err
}

// changes is how many were asked of it.
func (m *memory) changes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked
}

// started is how many runners have a row, or had one.
func (m *memory) started() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// then has something done from now on once a call was written, and before it gives its answer.
func (m *memory) then(call string, do func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.after[call] = do
}

// keepsIn has the names of these calls kept in the order in which they are written.
func (m *memory) keepsIn(written *[]string, calls ...string) {
	for _, call := range calls {
		m.then(call, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			*written = append(*written, call)
		})
	}
}

// change does something to a row, or to all when its id is 0.
func (m *memory) change(call string, id int64, do func(r *Runner)) error {
	return m.keep(call, func() { m.all(id, do) })
}

// all is of whoever holds the lock.
func (m *memory) all(id int64, do func(r *Runner)) {
	for _, r := range m.rows {
		if id == 0 || r.ID == id {
			do(r)
		}
		if r.State == Removed && !r.AbsentAtGitHubSince.IsZero() && !r.AbsentFromAssignedJobsSince.IsZero() {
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

func (m *memory) MarkRunnerProvisioned(_ context.Context, id int64) error {
	return m.change("provisioned", id, func(r *Runner) {
		r.State = Provisioned
		delete(m.stood, r.ScaleSetID)
	})
}

func (m *memory) MarkRunnerRegistered(_ context.Context, id, githubID int64, stopDueAt time.Time) error {
	return m.change("registered", id, func(r *Runner) {
		r.State, r.GitHubID, r.RegisteredAt, r.StopDueAt = Registered, githubID, stamp(), stopDueAt
	})
}

func (m *memory) RecordRunnerBusy(_ context.Context, id int64, at time.Time) error {
	return m.change("busy", id, func(r *Runner) { r.FirstBusyAt = at.Truncate(tick) })
}

func (m *memory) MarkRunnerFinished(_ context.Context, id int64, end End) error {
	return m.change("finished", id, func(r *Runner) {
		if f := end.Failed; f != nil {
			m.stood[r.ScaleSetID] = Standing{m.stood[r.ScaleSetID].Failures + 1, stamp().Add(f.Wait)}
		} else if end.Started && r.State == Creating {
			delete(m.stood, r.ScaleSetID)
		}
		r.State, r.FinishedAt = Finished, end.At.Truncate(tick)
		if end.NoJob {
			r.AbsentFromAssignedJobsSince = r.FinishedAt
		}
		m.ends[end.StopReason]++
	})
}

func (m *memory) MarkRunnerRemoved(_ context.Context, id int64) error {
	return m.change("removed", id, func(r *Runner) { r.State = Removed })
}

func (m *memory) RecordRunnerAbsent(_ context.Context, id int64) error {
	return m.change("absent", id, func(r *Runner) { r.AbsentAtGitHubSince = stamp() })
}

func (m *memory) RecordJobsUncounted(_ context.Context, scaleSetID int64, finishedBefore time.Time) error {
	return m.change("uncounted", 0, func(r *Runner) {
		if r.ScaleSetID == scaleSetID && r.AbsentFromAssignedJobsSince.IsZero() && (r.State == Finished || r.State == Removed) && r.FinishedAt.Before(finishedBefore) {
			r.AbsentFromAssignedJobsSince = stamp()
		}
	})
}

// heard is a message as whoever listens writes it down, with the runners whose jobs are over.
func (m *memory) heard(set int64, assigned int, completed []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.said[set] = Number{AssignedJobs: assigned, CountedAt: stamp()}
	m.all(0, func(r *Runner) {
		if slices.Contains(completed, r.Name) && r.AbsentFromAssignedJobsSince.IsZero() {
			r.AbsentFromAssignedJobsSince = stamp()
		}
	})
}

func (m *memory) RecordAssignedJobs(_ context.Context, scaleSetID int64, shown Number) error {
	return m.keep("assigned", func() {
		if shown.CountedAt = shown.CountedAt.Truncate(tick); !m.said[scaleSetID].CountedAt.After(shown.CountedAt) {
			m.said[scaleSetID] = shown
		}
	})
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

func (m *memory) HasImage(profile string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return profile != m.bare
}

func (m *memory) AddRunner(_ context.Context, r Runner, room Resources) (Runner, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked++
	if err := cmp.Or(m.fails["add"], m.fails[fmt.Sprint("add ", r.ScaleSetID)]); err != nil {
		return Runner{}, err
	}
	if r.Profile == "" {
		return Runner{}, fmt.Errorf("the runner %s has no profile", r.Name)
	}
	if r.ScaleSetID != 0 && r.Profile == m.bare {
		return Runner{}, ErrOver
	}
	var all []Runner
	m.all(0, func(r *Runner) { all = append(all, *r) })
	if r.Size.Fit(Free(room, Resources{}, all)) == 0 {
		return Runner{}, fmt.Errorf("there is no room for %s", r.Name)
	}
	m.last++
	r.ID = m.last
	m.rows[r.ID] = &r
	m.added(r.ScaleSetID)
	return r, nil
}

// engine is where the runners are. What runs there goes on without a controller.
type engine struct {
	*hub
	ctx    context.Context // of the test
	boots  time.Duration   // how long a runner takes to be provisioned, or to fail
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
	boots, broken := e.boots, e.broken == r.ScaleSetID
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
