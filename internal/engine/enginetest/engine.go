// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package enginetest has what the tests of Runpool put in the place of an
// engine: a fake with the whole port, and the suite that holds the fake and a
// real one to the same answers.
package enginetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

var _ engine.Engine = (*Engine)(nil)

// Engine is an engine in the memory of a test, with nothing in it at first. Its
// containers are functions, so it belongs in a bubble of testing/synctest, whose
// clock is the one of the machine. All of them end with the test.
type Engine struct {
	t       testing.TB
	facts   engine.Facts
	life    context.Context // of the containers
	running sync.WaitGroup  // their programs

	mu      sync.Mutex
	number  int // of what was made last
	self    *engine.Self
	images  []*picture // of the machine
	served  []*served  // of the registries
	objects []*object  // in the order in which they were made
	made    []engine.Container
	news    chan struct{} // closed, and made again, when a network comes or goes
	changes int           // how many times that was
	calls   map[Call]int
	faults  map[Call]*broken
	here    context.Context // ends when the engine goes away
	leave   context.CancelCauseFunc
}

// Machine is one that Runpool supports, with room for some jobs.
func Machine() engine.Facts {
	return engine.Facts{
		Name: "fake", Version: "29.10.1", ID: "fake-engine", Kernel: "6.12.0", Firewall: "iptables", Architecture: "amd64", Folder: "/var/lib/engine",
		Cgroups: 2, Processors: 8 * engine.Processor, Memory: 32 << 30, Walls: []engine.Wall{engine.WallNone}, Supported: true, Floor: "29.10.1",
	}
}

// New gives an engine on a machine.
func New(t testing.TB, machine engine.Facts) *Engine {
	e := &Engine{t: t, facts: machine, life: t.Context(), news: make(chan struct{}), calls: map[Call]int{}, faults: map[Call]*broken{}}
	e.here, e.leave = context.WithCancelCause(e.life)
	t.Cleanup(e.running.Wait) // the context of the test has ended by then
	return e
}

// Inside says in which container of the engine the test runs.
func (e *Engine) Inside(self engine.Self) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.self = &self
}

// Made gives each container as it was asked for, those that are gone too.
func (e *Engine) Made() []engine.Container {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.made)
}

func (e *Engine) Facts(ctx context.Context) (engine.Facts, error) {
	return ask(ctx, e, Facts, func(context.Context) (engine.Facts, error) { return e.facts, nil })
}

func (e *Engine) Self(ctx context.Context) (engine.Self, error) {
	return ask(ctx, e, Self, func(context.Context) (engine.Self, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.self == nil {
			return engine.Self{}, errors.New("this program is in no container of the engine")
		}
		return *e.self, nil
	})
}

func (e *Engine) Close() error { return nil }

// next is an ID that nothing has, in the form of those of Docker.
func (e *Engine) next() string {
	e.number++
	return fmt.Sprintf("%08x%056x", e.number, 0)
}
