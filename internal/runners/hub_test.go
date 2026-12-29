// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// hub is GitHub with its scale sets. What it does is what the model of the seats takes for
// true: see lapse and strikes.
type hub struct {
	mu        sync.Mutex
	last      int64 // the id that it gave last to a runner
	sets      map[int64]*remote
	runners   map[string]*connected
	overtaken int // the most that one set was served while a job of another waited
}

type task struct {
	set                 *remote
	lasts               time.Duration
	queued, began, over time.Time
	strikes             int
	back                *time.Timer
}

func (j *task) String() string {
	if j.began.IsZero() {
		return "one that no runner took"
	}
	if j.over.IsZero() {
		return fmt.Sprintf("one that waited %s and runs", j.began.Sub(j.queued))
	}
	return fmt.Sprintf("one that waited %s and ran %s", j.began.Sub(j.queued), j.over.Sub(j.began))
}

// connected is a runner at GitHub.
type connected struct {
	id     int64
	set    *remote
	online bool
	works  bool
	job    chan *task
	gone   *event
}

// remote is one scale set, with whoever listens to it here.
type remote struct {
	*hub
	set     int64
	hold    *Hold
	size    Resources
	queue   []*task // that no set has
	here    []*task // that the set has, and no runner
	works   int
	passed  map[int64]int // the starts of each other set since a job of this one waits
	room    int
	told    bool // it has something to say
	news    chan struct{}
	end     context.CancelFunc // of whoever listens
	down    bool               // its session does not work
	forgets bool               // a session says none as it opens, whatever the set has
	names   []string           // the runners whose jobs are over, for the next message
	silent  bool               // it tells no end of a job
	seen    time.Duration      // how long a runner goes on after its job
	limit   time.Duration      // it asks to wait this long, once
	hears   time.Duration      // how long after the pool it has another room
	refuses bool               // it lets no runner go
	away    bool               // it does not answer who asks it to let one go
	asked   int                // how often it was asked to let one go
	done    int
	lost    int // it ended them for want of a runner
	longest time.Duration
}

// access is the Access of the set.
func (r *remote) access() (GitHub, *Hold) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hold == nil { // Nobody knows its credential.
		return nil, nil
	}
	return r, r.hold
}

func (r *remote) NewRunner(_ context.Context, name string) (int64, secret.Text, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if wait := r.limit; wait > 0 {
		r.limit = 0
		return 0, secret.Text{}, &Limited{For: wait, Err: ErrWorks}
	}
	r.last++
	r.runners[name] = &connected{id: r.last, set: r, job: make(chan *task, 1), gone: newEvent()}
	return r.last, secret.Hide(name), nil
}

func (r *remote) RunnerNamed(_ context.Context, name string) (int64, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.runners[name]; c != nil {
		return c.id, true, nil
	}
	return 0, false, nil
}

func (r *remote) RemoveRunner(_ context.Context, githubID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.away {
		return false, errors.New("the connection timed out")
	}
	for name, c := range r.runners {
		if c.id != githubID {
			continue
		}
		if r.asked++; c.works || r.refuses {
			return false, nil
		}
		delete(r.runners, name)
		c.gone.come()
	}
	return true, nil
}

// make adds a scale set, whose runners take so many cores.
func (h *hub) make(id, size int64) *remote {
	r := &remote{hub: h, set: id, size: cores(size), hold: new(Hold), passed: map[int64]int{}, news: make(chan struct{}, 1)}
	h.is(func() { h.sets[id] = r })
	return r
}

// connect is of a runner that begins to wait for a job. It is over when it was let go before.
func (h *hub) connect(name string) *connected {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.runners[name]
	if c == nil {
		c = &connected{gone: newEvent()}
		c.gone.come()
		return c
	}
	c.online = true
	c.set.move()
	return c
}

// complete ends a job. Its runner has nothing more to do, and GitHub has no such runner after
// that.
func (r *remote) complete(j *task, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.runners, name)
	r.works--
	r.done++
	j.over = time.Now()
	if !r.silent {
		r.names = append(r.names, name)
		r.tell()
	}
	r.move()
}

func (r *remote) count() int { return len(r.here) + r.works }

func (r *remote) tell() {
	r.told = true
	select {
	case r.news <- struct{}{}:
	default:
	}
}

// move gives the set the jobs for which it has room, and those that it has to its runners.
func (r *remote) move() {
	for len(r.queue) > 0 && r.count() < r.room {
		j := r.queue[0]
		r.queue, r.here = r.queue[1:], append(r.here, j)
		j.back = time.AfterFunc(lapse, func() { r.lapses(j) })
		r.tell()
	}
	for _, c := range r.runners {
		if len(r.here) == 0 {
			return
		}
		if c.set != r || !c.online || c.works {
			continue
		}
		j := r.here[0]
		r.here = r.here[1:]
		j.back.Stop()
		j.began = time.Now()
		r.longest = max(r.longest, j.began.Sub(j.queued))
		r.works++
		c.works = true
		c.job <- j
	}
}

// starts is of a set that starts a runner, as the model counts it.
func (h *hub) starts(set int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, other := range h.sets {
		if other.set == set || len(other.queue)+len(other.here) == 0 {
			clear(other.passed)
			continue
		}
		other.passed[set]++
		h.overtaken = max(h.overtaken, other.passed[set])
	}
}

// lapses takes back a job that no runner took.
func (r *remote) lapses(j *task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.Index(r.here, j)
	if i < 0 {
		return
	}
	r.here = slices.Delete(r.here, i, i+1)
	if j.strikes++; j.strikes < strikes {
		r.queue = slices.Insert(r.queue, 0, j)
	} else {
		r.lost++
	}
	r.tell()
	r.move()
}

// poll announces a room, and gives what there is to say. With no room nothing is said.
func (r *remote) poll(room int) (assigned int, completed []string, came bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.room = room
	r.move()
	if !r.told || room == 0 {
		return 0, nil, false
	}
	completed, r.names, r.told = r.names, nil, false
	return r.count(), completed, true
}

// opening is what a session says as it opens, if it does.
func (r *remote) opening() (assigned int, works bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.forgets {
		return 0, !r.down
	}
	return r.count(), !r.down
}

// cancel takes away a job that has no runner.
func (r *remote) cancel(j *task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j.back.Stop()
	r.here = slices.DeleteFunc(r.here, func(x *task) bool { return x == j })
	r.tell()
}

// is changes something of GitHub or of the engine.
func (h *hub) is(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
}
