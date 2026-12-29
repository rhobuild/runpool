// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Fault is how a call goes wrong. The client repeats by itself a call that was
// cut or got a 5xx, unless it creates something, so one failure that the product
// has to see of any call is a 501.
type Fault struct {
	// times is how many calls it reaches, or zero for all until it is
	// mended.
	times int
	// does makes the call do its work before it goes wrong.
	does   bool
	status int
	form   form
	// lacks are the fields that are taken out of the answer.
	lacks []string
	// wait is how long the answer asks to wait, or empty.
	wait string
	// of says which calls it reaches, or is nil for each.
	of func(Route) bool
}

// form is how much of an answer arrives.
type form int

const (
	whole form = iota
	// none arrives, and the call stays open until the client leaves.
	none
	// endless arrives in pieces for as long as the client reads.
	endless
	// half arrives, and the connection ends.
	half
)

// Times refuses the next n calls with a status, and nothing is done.
func Times(n, status int) Fault { return Fault{times: n, status: status} }

// Limited answers the next n calls that there are too many, and nothing is done. It asks
// to wait for a time, or with zero does not say for how long.
func Limited(n int, wait time.Duration) Fault {
	f := Times(n, http.StatusTooManyRequests)
	if wait > 0 {
		f.wait = strconv.Itoa(int(wait / time.Second))
	}
	return f
}

// Always refuses each call with a status until it is mended.
func Always(status int) Fault { return Fault{status: status} }

// Done does what the next n calls ask, and answers a status that says it did
// not.
func Done(n, status int) Fault { return Fault{times: n, does: true, status: status} }

// Never gives no answer.
func Never() Fault { return Fault{form: none} }

// Endless gives an answer that does not end.
func Endless() Fault { return Fault{status: http.StatusOK, form: endless} }

// Cut does what the next n calls ask, and ends the connection half way through
// the answer.
func Cut(n int) Fault { return Fault{times: n, does: true, form: half} }

// Without does what the next n calls ask, and answers with no such fields.
func Without(n int, fields ...string) Fault { return Fault{times: n, does: true, lacks: fields} }

// Of has the fault reach the calls of which the test says so. It is asked as each one comes, and
// may end whoever calls. It may not call the simulator.
func (f Fault) Of(which func(Route) bool) Fault {
	f.of = which
	return f
}

type broken struct {
	Fault
	left int
}

// Break gives a fault to a kind of call. What it returns mends it.
func (g *GitHub) Break(route Route, fault Fault) (mend func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	b := &broken{Fault: fault, left: fault.times}
	g.faults[route] = b
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.faults[route] == b {
			delete(g.faults, route)
		}
	}
}

// faultOf is the fault that reaches a call now, and spends it.
func (g *GitHub) faultOf(route Route) *Fault {
	for _, at := range []Route{route, Everything} {
		b := g.faults[at]
		if b == nil || b.of != nil && !b.of(route) {
			continue
		}
		if b.times > 0 {
			if b.left--; b.left == 0 {
				delete(g.faults, at)
			}
		}
		return &b.Fault
	}
	return nil
}

// play is the answer of a call, with its fault if it has one.
func (f *Fault) play(do func() answer) answer {
	if f == nil {
		return do()
	}
	var a answer
	if f.does {
		if a = do(); a.form == none {
			return a // Its caller left, and the fault would be an answer.
		}
	}
	if f.status != 0 {
		a = refuse(f.status, "", "the test asked for this answer")
	}
	if len(f.lacks) > 0 {
		a = a.without(f.lacks)
	}
	a.form, a.wait = f.form, f.wait
	return a
}

// without is the answer with some of its fields taken out. A field that it has not is
// a mistake of the test, which would go on as if there were no fault.
func (a answer) without(fields []string) answer {
	var left map[string]json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(a.body)).Decode(&left); err != nil {
		panic(fmt.Sprintf("simulator: an answer of %d has no fields: %v", a.status, err))
	}
	for _, field := range fields {
		if _, has := left[field]; !has {
			panic(fmt.Sprintf("simulator: an answer of %d has no %q to take out", a.status, field))
		}
		delete(left, field)
	}
	return reply(a.status, left)
}

// write sends an answer in its form. One that is not whole ends by breaking the
// connection: a handler that returned would give what it wrote a proper end.
func (a answer) write(w http.ResponseWriter, r *http.Request) {
	switch a.form {
	case whole:
		if len(a.body) > 0 {
			w.Header().Set("Content-Type", "application/json")
		}
		if a.wait != "" {
			w.Header().Set("Retry-After", a.wait)
		}
		if a.to != "" {
			w.Header().Set("Location", a.to)
		}
		w.WriteHeader(a.status)
		w.Write(a.body) //nolint:errcheck // the client has left, and nobody else is told
		return
	case none:
		<-r.Context().Done()
	case endless:
		w.WriteHeader(a.status)
		drip(w, r)
	case half:
		if len(a.body) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(a.body)))
			w.WriteHeader(a.status)
			send(w, a.body[:len(a.body)/2]) //nolint:errcheck // the connection breaks next, whatever had arrived
		}
	}
	panic(http.ErrAbortHandler)
}

// drip sends one piece after another until the client leaves. The pause between
// them is what lets the simulated clock move, and with it the limit that the
// client set.
func drip(w http.ResponseWriter, r *http.Request) {
	pause := time.NewTicker(time.Second)
	defer pause.Stop()
	piece := bytes.Repeat([]byte(" "), 1024)
	for send(w, piece) == nil {
		select {
		case <-r.Context().Done():
			return
		case <-pause.C:
		}
	}
}

// send writes a piece of an answer, and lets it leave now.
func send(w http.ResponseWriter, piece []byte) error {
	if _, err := w.Write(piece); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}
