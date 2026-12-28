// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Job is what a workflow asks for.
type Job struct {
	// Repository is OWNER/NAME, and Public says that anybody reads it.
	Repository string
	Public     bool
	// Of is the run that it is a job of, when another one began that run. The messages
	// tell of it, and a test goes on asking for the job by the number that Queue gave.
	Of Run
	// Name is what its workflow calls it. With none it is "simulated".
	Name string
	// Labels are the words of its runs-on, and Group the runner group that it names there.
	// With no group, a set of any may serve it.
	Labels []string
	Group  string
	// Lasts is how long it runs. With none, it runs until Finish.
	Lasts time.Duration
}

// Run is the number of a workflow run. Each job begins one here, also when it is told as
// one of another.
type Run int64

// Record is what GitHub shows of a job.
type Record struct {
	// ID is the job's own number, which changes each time it goes back,
	// and Returns is how many times it did.
	ID      string
	Returns int
	// Set and Runner are the last that had it.
	Set, Runner string
	// Result is empty until it ends.
	Result                           string
	Queued, Assigned, Started, Ended time.Time
}

// The results that the simulator gives by itself.
const (
	Succeeded = "succeeded"
	Failed    = "failed"
	Canceled  = "canceled"
)

type jobState int

const (
	// away is a job between two sets, and lost one that no set will hear of.
	away jobState = iota
	waiting
	assigned
	running
	// hosted is a job that a machine of GitHub's own has, or that it waits for.
	hosted
	ended
	lost
)

type job struct {
	Job
	Record
	run   Run
	state jobState
	set   *scaleSet
	// turn orders the jobs of a set by when they were assigned.
	turn   int64
	runner *Runner
	// waits is when it began to wait, room the time that it does so while
	// there is room for it, and overtaken the jobs that each other set was
	// given since.
	waits     time.Time
	room      stretch
	overtaken map[*scaleSet]int
}

// Queue starts a workflow run with one job.
func (g *GitHub) Queue(asked Job) Run {
	if _, _, ok := strings.Cut(asked.Repository, "/"); !ok || len(asked.Labels) == 0 {
		panic("simulator: a job has a repository, as OWNER/NAME, and at least one label")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	defer g.settle()
	j := &job{Job: asked, Record: Record{Queued: time.Now()}, run: Run(g.next())}
	g.runs[j.run] = j
	g.jobs = append(g.jobs, j)
	g.wait(j)
	return j.run
}

// Job is what GitHub shows of a run now.
func (g *GitHub) Job(run Run) Record {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.known(run).Record
}

func (g *GitHub) known(run Run) *job {
	j := g.runs[run]
	if j == nil {
		panic(fmt.Sprintf("simulator: there is no %s", run))
	}
	return j
}

// Finish ends a job that a runner has, with the result of its steps.
func (g *GitHub) Finish(run Run, result string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	defer g.settle()
	j := g.known(run)
	if j.state != running {
		panic(fmt.Sprintf("simulator: no runner has the job of %s", run))
	}
	g.finish(j, result)
}

// Cancel ends a run as a person does on its page. The set hears of it when no
// runner has the job yet, as it hears of one that is taken back.
func (g *GitHub) Cancel(run Run) {
	g.mu.Lock()
	defer g.mu.Unlock()
	defer g.settle()
	switch j := g.known(run); j.state {
	case running:
		g.finish(j, Canceled)
	case assigned:
		g.end(j, Canceled)
		j.set.send(AtOnce, j.event("JobCompleted", Canceled))
	case waiting, away, lost, hosted:
		g.end(j, Canceled)
	case ended:
		// It stays as it ended.
	}
}

// wait puts a job in the queue under a number of its own. There it waits until
// a set takes it, or until GitHub ends it.
func (g *GitHub) wait(j *job) {
	j.ID, j.state = g.uuid(), waiting
	j.waits, j.overtaken = time.Now(), map[*scaleSet]int{}
	if !g.behavior.RaiseDelivers && g.unheard(j) {
		j.state = lost
	}
	id := j.ID
	g.after(time.Until(j.Queued.Add(g.behavior.QueueLimit)), func() {
		if j.ID == id && (j.state == waiting || j.state == lost) {
			g.breach(JobUnserved, j.run.String(), g.behavior.QueueLimit)
			g.end(j, Canceled)
		}
	})
}

// assign gives a job to a set, which has to have a runner for it in time.
func (g *GitHub) assign(j *job, s *scaleSet) event {
	j.state, j.set, j.turn = assigned, s, g.next()
	j.Set, j.Assigned = s.name, time.Now()
	id := j.ID
	g.after(g.behavior.Lapse, func() {
		if j.ID == id && j.state == assigned {
			g.breach(JobUnserved, j.run.String(), g.behavior.Lapse)
			s.send(AtOnce, j.event("JobCompleted", Canceled))
			g.takeBack(j)
		}
	})
	return j.event("JobAssigned", "")
}

// takeBack takes a job from its set, to be given again later or, when it has
// gone back too often, to end.
func (g *GitHub) takeBack(j *job) {
	if j.Returns == g.behavior.Returns {
		g.end(j, Canceled)
		return
	}
	j.state, j.set = away, nil
	j.Returns++
	id := j.ID
	g.after(g.behavior.Return, func() {
		if j.ID == id && j.state == away {
			g.wait(j)
		}
	})
}

// finish ends a job that ran, and with it its runner.
func (g *GitHub) finish(j *job, result string) {
	s, r := j.set, j.runner
	g.end(j, result)
	s.send(g.behavior.Completed, j.event("JobCompleted", result))
	g.leave(r)
}

func (g *GitHub) end(j *job, result string) {
	g.seeJob(j, false, time.Time{})
	j.state, j.Result, j.Ended = ended, result, time.Now()
	g.jobs = slices.DeleteFunc(g.jobs, func(x *job) bool { return x == j })
}

// event is the job as a message tells it. No number of a request is given: the
// one of each job that was measured is zero.
func (j *job) event(kind, result string) event {
	owner, repository, _ := strings.Cut(j.Repository, "/")
	e := event{Type: kind, Repository: repository, Owner: owner, JobID: j.ID, Run: cmp.Or(j.Of, j.run),
		Workflow: j.Repository + "/.github/workflows/simulated.yml@refs/heads/main", Name: cmp.Or(j.Name, "simulated"),
		EventName: "workflow_dispatch", Labels: j.Labels, Queued: j.Queued, Assigned: j.Assigned,
		Started: j.Started, Ended: j.Ended, Result: result}
	if j.runner != nil {
		e.RunnerID, e.RunnerName = j.runner.id, j.runner.name
	}
	return e
}
