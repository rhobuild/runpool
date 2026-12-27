// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

type runnerState int

const (
	// registered is a runner whose program has not started.
	registered runnerState = iota
	connecting
	idle
	busy
	// silent is one whose program has gone without a word to GitHub.
	silent
	gone
)

// Runner is the program that a configuration starts, as GitHub sees it. It
// takes one job and ends with it.
type Runner struct {
	github  *GitHub
	set     *scaleSet
	id      int
	name    string
	encoded string
	made    time.Time
	state   runnerState
	job     *job
	// unused is the time that it has no job.
	unused stretch
	busy   chan struct{}
	done   chan struct{}
}

// ErrNoSuchRunner is a configuration that starts nothing: GitHub never gave
// it, the runner was removed, or it has already started.
var ErrNoSuchRunner = errors.New("GitHub has no runner that waits for this configuration")

// configureRunner registers a runner that has not started.
func (g *GitHub) configureRunner(c *call) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		var in struct{ Name string }
		if err := c.read(&in); err != nil {
			return refuse(http.StatusBadRequest, "", "%v", err)
		}
		if slices.ContainsFunc(g.runners, func(r *Runner) bool { return r.set.address == s.address && r.name == in.Name }) {
			return refuse(http.StatusConflict, "AgentExistsException", "There is already a runner %s.", in.Name)
		}
		numbers := g.count(s.address)
		numbers.runner++
		r := &Runner{github: g, set: s, id: numbers.runner, name: in.Name, made: time.Now(), busy: make(chan struct{}), done: make(chan struct{})}
		r.encoded = base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%s %d %d", s.address, r.id, g.next()))
		g.runners = append(g.runners, r)
		return reply(http.StatusOK, map[string]any{"runner": r.view(), "encodedJITConfig": r.encoded})
	})
}

func (r *Runner) view() map[string]any {
	return map[string]any{"id": r.id, "name": r.name, "runnerScaleSetId": r.set.id}
}

func (g *GitHub) findRunner(c *call) answer {
	address, ok := g.tenant(c)
	if !ok {
		return badCredentials()
	}
	var found []any
	for _, r := range g.runners {
		if r.set.address == address && r.name == c.URL.Query().Get("agentName") {
			found = append(found, r.view())
		}
	}
	return list(found)
}

// removeRunner forgets a runner, whose program then ends, unless it has a job.
func (g *GitHub) removeRunner(c *call) answer {
	address, ok := g.tenant(c)
	if !ok {
		return badCredentials()
	}
	for _, r := range g.runners {
		if r.set.address != address || strconv.Itoa(r.id) != c.PathValue("runner") {
			continue
		}
		if r.job != nil && g.behavior.RemovesBusy {
			g.runners = slices.DeleteFunc(g.runners, func(x *Runner) bool { return x == r })
			return answer{status: http.StatusNoContent}
		}
		if r.job != nil {
			return refuse(http.StatusBadRequest, "JobStillRunningException", "The runner %s is still running a job.", r.name)
		}
		g.leave(r)
		return answer{status: http.StatusNoContent}
	}
	return refuse(http.StatusNotFound, "AgentNotFoundException", "There is no runner %s.", c.PathValue("runner"))
}

// StartRunner starts the program of a runner, by the configuration that the
// product was given for it.
func (g *GitHub) StartRunner(encoded string) (*Runner, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range g.runners {
		if r.encoded != encoded || r.state != registered {
			continue
		}
		r.state = connecting
		g.after(g.behavior.Connect, func() {
			if r.state == connecting {
				r.state = idle
			}
		})
		return r, nil
	}
	return nil, ErrNoSuchRunner
}

// Busy is closed when the runner has its job.
func (r *Runner) Busy() <-chan struct{} { return r.busy }

// Done is closed when the program of the runner ends.
func (r *Runner) Done() <-chan struct{} { return r.done }

// Stop ends the program at once, with no word to GitHub. A runner with no job
// stays registered, and the job of one that had it fails later.
func (r *Runner) Stop() {
	g := r.github
	g.mu.Lock()
	defer g.mu.Unlock()
	defer g.settle()
	if r.state == silent || r.state == gone {
		return
	}
	r.state = silent
	close(r.done)
	if j := r.job; j != nil {
		g.after(g.behavior.Lost, func() {
			if j.state == running {
				g.finish(j, Failed)
			}
		})
	}
}

// occupy gives each idle runner the job of its set that was assigned first,
// whatever the runner was started for.
func (g *GitHub) occupy() {
	for _, r := range g.runners {
		if r.state != idle {
			continue
		}
		var first *job
		for _, j := range g.jobs {
			if j.set == r.set && j.state == assigned && (first == nil || j.turn < first.turn) {
				first = j
			}
		}
		if first != nil {
			g.start(first, r)
		}
	}
}

func (g *GitHub) start(j *job, r *Runner) {
	j.state, j.runner, j.Runner, j.Started = running, r, r.name, time.Now()
	r.state, r.job = busy, j
	close(r.busy)
	r.set.send(g.behavior.Started, j.event("JobStarted", ""))
	if j.Lasts > 0 {
		g.after(j.Lasts, func() {
			if j.state == running && r.state == busy {
				g.finish(j, Succeeded)
			}
		})
	}
}

// leave takes a runner out of GitHub, and its program ends.
func (g *GitHub) leave(r *Runner) {
	if r.state != silent {
		close(r.done)
	}
	g.seeRunner(r, false)
	r.state, r.job = gone, nil
	g.runners = slices.DeleteFunc(g.runners, func(x *Runner) bool { return x == r })
}
