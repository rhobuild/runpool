// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package simulator answers over HTTP as GitHub answers the owner of a runner
// scale set. A test then runs the product whole, with its real client and no
// network, and asks for what the real GitHub gives nobody on demand: an
// outage, a repeated message, a credential that ends, a cancellation.
//
// It shares no code with that client or with the adapter, so it shares no
// mistake of theirs. marks.go says of each behaviour whether it was measured
// against the real GitHub or is assumed.
package simulator

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// GitHub is one simulated GitHub. It belongs inside a bubble of
// testing/synctest, whose clock moves everything in it, and has no goroutine
// of its own.
type GitHub struct {
	behavior Behavior
	mux      *http.ServeMux
	open     connections

	// mu guards what follows. No answer is written while it is held.
	mu sync.Mutex
	// serial makes different each secret and each number that is given.
	serial int64
	// changed is closed, and made again, when a held poll has to look.
	changed chan struct{}
	grants  map[string]grant
	apps    map[string]App
	places  map[string]*place
	renamed []renaming // in their order
	groups  map[string][]group
	numbers map[string]*numbers
	// sets is in the order in which they were made.
	sets    []*scaleSet
	runners []*Runner
	// jobs has those that have not ended, in the order in which they were
	// queued, and runs has every one.
	jobs   []*job
	runs   map[Run]*job
	faults map[Route]*broken
	calls  []Call
	watch  watch
}

// numbers are the last ones that an address gave. Each address counts by
// itself, so two sets of two addresses may have the same number.
type numbers struct{ set, runner int }

// New is a GitHub with nothing in it.
func New(behavior Behavior) *GitHub {
	if behavior.Hold <= 0 {
		// Every poll would be answered at once, and the clock of the
		// bubble would never move.
		panic("simulator: a Behavior begins as Measured()")
	}
	g := &GitHub{
		behavior: behavior,
		mux:      http.NewServeMux(),
		changed:  make(chan struct{}),
		grants:   map[string]grant{},
		apps:     map[string]App{},
		places:   map[string]*place{},
		groups:   map[string][]group{},
		numbers:  map[string]*numbers{},
		runs:     map[Run]*job{},
		faults:   map[Route]*broken{},
		watch:    watch{failed: map[string]failure{}},
	}
	for _, r := range routes {
		for _, host := range r.hosts {
			g.mux.HandleFunc(r.method+" "+host+r.path, g.serve(r.route, r.handle))
		}
	}
	g.mux.HandleFunc("/", g.serve(Unknown, func(_ *GitHub, c *call) answer {
		return refuse(http.StatusNotImplemented, "", "the simulator knows no call %s %s%s", c.Method, c.Host, c.URL.Path)
	}))
	return g
}

// ServeHTTP answers a call by its host and its path, so that one sent to the
// wrong host fails.
func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) { g.mux.ServeHTTP(w, r) }

// call is one request, with its body already read. The server sees that a
// client has gone only once the body has been read.
type call struct {
	*http.Request
	body []byte
}

// read decodes the body into v.
func (c *call) read(v any) error {
	return json.Unmarshal(c.body, v) //nolint:forbidigo // the client sends more than each answer rests on, and GitHub takes it
}

type handler func(*GitHub, *call) answer

// serve makes one call of the table: its fault if it has one, what it does if
// it has none.
func (g *GitHub) serve(route Route, handle handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		c := &call{Request: r, body: body}
		fault := g.arrive(route, c)
		a := fault.play(func() answer { return handle(g, c) })
		// The answer is noted before it leaves: the client may ask again
		// the moment that it has it.
		g.note(c, a)
		a.write(w, r)
	}
}

// locked is a handler that needs the state for all of its work.
func locked(handle handler) handler {
	return func(g *GitHub, c *call) answer {
		g.mu.Lock()
		defer g.mu.Unlock()
		defer g.settle()
		return handle(g, c)
	}
}

// settle brings the state to rest after a change: it gives jobs to sets and to
// runners, looks at the rules, and lets each held poll look again.
func (g *GitHub) settle() {
	g.share()
	g.occupy()
	g.observe()
	close(g.changed)
	g.changed = make(chan struct{})
}

// after does something later, in the simulated time, and then settles.
func (g *GitHub) after(d time.Duration, do func()) {
	time.AfterFunc(d, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		do()
		g.settle()
	})
}

// next is a number that nothing had before.
func (g *GitHub) next() int64 {
	g.serial++
	return g.serial
}

// uuid is an identity in the form that GitHub gives.
func (g *GitHub) uuid() string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", g.next()) }

// answer is what goes back over the wire. Its body was encoded while the state
// was held, so nothing changes under it.
type answer struct {
	status int
	body   []byte
	form   form
	wait   string // its Retry-After
	to     string // its Location
}

// reply answers with a value, or with no body when it is nil.
func reply(status int, v any) answer {
	if v == nil {
		return answer{status: status}
	}
	body, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("simulator: %v", err))
	}
	return answer{status: status, body: body}
}

// list answers as the Actions service gives several things.
func list[T any](values []T) answer {
	if values == nil {
		values = []T{}
	}
	return reply(http.StatusOK, map[string]any{"count": len(values), "value": values})
}

// refuse answers with an error. The Actions service names the exception, by
// which a client tells one refusal from another; the rest of GitHub does not.
func refuse(status int, exception, format string, args ...any) answer {
	body := map[string]any{"message": fmt.Sprintf(format, args...)}
	if exception != "" {
		const space = "GitHub.Actions.Runtime.WebApi"
		body["typeName"] = space + "." + exception + ", " + space
		body["typeKey"] = exception
	}
	return reply(status, body)
}
