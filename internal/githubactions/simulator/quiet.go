// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Rule is one that must hold when a test has come to rest.
type Rule string

const (
	// JobWaits: a job waits although a set that serves it has a session and
	// some set has room that it does not use. Room is what was announced: a
	// product that announces zero for a free machine is not named, and a test
	// asks Job for what became of the job.
	JobWaits Rule = "a job waits while there is room"
	// JobUnserved: GitHub took back a job, or ended it, for want of a runner.
	JobUnserved Rule = "a job had no runner in time"
	// SetOvertaken: a set was given two jobs while one of another waited.
	SetOvertaken Rule = "a set was served twice before one that waits"
	// RunnerIdle: a runner that connected had no job for too long. One that
	// never did is named while it is left.
	RunnerIdle Rule = "a runner is idle"
	// CallRepeated: a call that failed came again with no pause. To register
	// a runner of another name is another call, so a test of what gives each
	// try a new name counts them by Calls.
	CallRepeated Rule = "a call is repeated with no pause"
	// SessionLeft and RunnerLeft: something of the product is still at
	// GitHub.
	SessionLeft Rule = "a session is left"
	RunnerLeft  Rule = "a runner is left"
)

const (
	// roomLimit is how long a job may wait while there is room, which is
	// time enough for the product to offer the room to each of its sets.
	roomLimit = time.Minute
	idleLimit = 2 * time.Minute
	// pause is the shortest that counts as one. The client of the product
	// waits a little more before it repeats a call.
	pause = time.Second
)

// Breach is one case of a rule that did not hold.
type Breach struct {
	Rule Rule
	// Of names what broke it: a run, a set, a runner or a call.
	Of string
	// For is how long it had lasted.
	For time.Duration
}

func (b Breach) String() string { return fmt.Sprintf("%s: %s, %s", b.Rule, b.Of, b.For) }

// watch is what is kept of the rules while the test runs.
type watch struct {
	breaches []Breach
	failed   map[string]failure
}

// failure is the last answer to a call, when it was not what was asked for.
type failure struct {
	at time.Time
	// free is a repeat that needs no pause, and spent says that there was
	// one: the client renews a token and asks again, and asks again by
	// itself when a connection that it had kept is cut.
	free, spent bool
}

// stretch is a time that may be going on. One that needs somebody goes on
// until he was last heard, which is not set while nobody has to be.
type stretch struct{ since, heard time.Time }

// step begins a stretch, lets it go on or ends it, and gives how long it was
// when it ends.
func (s *stretch) step(on bool, heard time.Time) time.Duration {
	if !on {
		lasted := s.lasted()
		*s = stretch{}
		return lasted
	}
	if s.since.IsZero() {
		s.since = time.Now()
	}
	s.heard = heard
	return 0
}

func (s *stretch) lasted() time.Duration {
	switch {
	case s.since.IsZero():
		return 0
	case s.heard.IsZero():
		return time.Since(s.since)
	}
	return max(0, s.heard.Sub(s.since))
}

func (r Run) String() string { return fmt.Sprintf("run %d", int64(r)) }

// Quiet gives each case in which a rule did not hold, from the beginning until
// now. What is at GitHub when it is asked counts as left, so a test asks once
// its product has stopped.
func (g *GitHub) Quiet() []Breach {
	g.mu.Lock()
	defer g.mu.Unlock()
	found := slices.Clone(g.watch.breaches)
	for _, j := range g.jobs {
		if d := j.room.lasted(); d > roomLimit {
			found = append(found, Breach{JobWaits, j.run.String(), d})
		}
	}
	for _, r := range g.runners {
		if d := r.unused.lasted(); d > idleLimit {
			found = append(found, Breach{RunnerIdle, r.name, d})
		}
		found = append(found, Breach{RunnerLeft, r.name, time.Since(r.made)})
	}
	for _, s := range g.sets {
		if s.session != nil {
			found = append(found, Breach{SessionLeft, s.address + "/" + s.name, time.Since(s.session.made)})
		}
	}
	return found
}

func (g *GitHub) breach(rule Rule, of string, lasted time.Duration) {
	g.watch.breaches = append(g.watch.breaches, Breach{rule, of, lasted})
}

// observe looks at what waits, after each change.
func (g *GitHub) observe() {
	for _, j := range g.jobs {
		roomed, heard := g.hasRoom(j)
		g.seeJob(j, (j.state == waiting || j.state == lost) && roomed, heard)
	}
	for _, r := range g.runners {
		g.seeRunner(r, r.state == idle)
	}
}

func (g *GitHub) seeJob(j *job, roomed bool, heard time.Time) {
	if d := j.room.step(roomed, heard); d > roomLimit {
		g.breach(JobWaits, j.run.String(), d)
	}
}

func (g *GitHub) seeRunner(r *Runner, unused bool) {
	if d := r.unused.step(unused, time.Time{}); d > idleLimit {
		g.breach(RunnerIdle, r.name, d)
	}
}

// hasRoom reports whether the owner of a set that serves the job has room, in
// that set or in another one, and when he was last heard.
func (g *GitHub) hasRoom(j *job) (bool, time.Time) {
	for _, s := range g.sets {
		if g.room(s) > 0 && g.sharesOwner(s, j) {
			return true, g.lastHeard(s.session.owner)
		}
	}
	return false, time.Time{}
}

// lastHeard is when the last poll of an owner ended, and is not set while one
// is held.
func (g *GitHub) lastHeard(owner string) time.Time {
	var last time.Time
	for _, s := range g.sets {
		switch x := s.session; {
		case x == nil || x.owner != owner:
		case x.held > 0:
			return time.Time{}
		case x.heard.After(last):
			last = x.heard
		}
	}
	return last
}

// sharesOwner reports whether the owner of a set's session has one too for a
// set that serves the job.
func (g *GitHub) sharesOwner(s *scaleSet, j *job) bool {
	return g.alive(s.session) && slices.ContainsFunc(g.sets, func(x *scaleSet) bool {
		return g.alive(x.session) && x.session.owner == s.session.owner && g.serves(x, j)
	})
}

// served counts a job that a set was given against each one that waits for
// another set of the same owner.
func (g *GitHub) served(s *scaleSet) {
	for _, j := range g.jobs {
		if (j.state != waiting && j.state != lost) || g.serves(s, j) || !g.sharesOwner(s, j) {
			continue
		}
		if j.overtaken[s]++; j.overtaken[s] == 2 {
			g.breach(SetOvertaken, j.run.String(), time.Since(j.waits))
		}
	}
}

// key is what makes two calls the same one. The path of the queue is one for
// all the sets, and each address has its own set 1, so it has whose they are.
// It has the set and not the session: a poll that failed is the same one from a
// new session.
func (g *GitHub) key(c *call) string {
	k := g.grantOf(c)
	of := k.address
	if k.session != nil {
		of = k.session.set.address + " " + strconv.Itoa(k.session.set.id)
	}
	return strings.Join([]string{c.Method, c.Host, c.URL.Path, c.URL.RawQuery, of, string(c.body)}, " ")
}

// arrive looks at a call before it is answered, and gives its fault.
func (g *GitHub) arrive(route Route, c *call) *Fault {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.receive(route, c)
	key := g.key(c)
	if f, failed := g.watch.failed[key]; failed {
		switch since := time.Since(f.at); {
		case since >= pause:
			delete(g.watch.failed, key)
		case f.free:
			g.watch.failed[key] = failure{at: f.at, spent: true}
		default:
			g.breach(CallRepeated, string(route), since)
		}
	}
	return g.faultOf(route)
}

// note keeps how a call was answered.
func (g *GitHub) note(c *call, a answer) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := g.key(c)
	if a.status < http.StatusBadRequest && a.form != half {
		delete(g.watch.failed, key)
		return
	}
	spent := g.watch.failed[key].spent
	g.watch.failed[key] = failure{at: time.Now(), spent: spent,
		free: !spent && (a.status == http.StatusUnauthorized || a.form == half)}
}
