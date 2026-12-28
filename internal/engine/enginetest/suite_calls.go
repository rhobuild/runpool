// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// lasting are the calls that end only when something else does, each on a container of
// the case that gives it no reason to end.
type lasting struct {
	waiter, stubborn, made, gateway string
}

func (h Host) lasting(t *testing.T) lasting {
	t.Helper()
	return lasting{
		waiter: h.start(t, h.proof("waiter", "waits")), stubborn: h.start(t, h.proof("stubborn", "refuses to end")),
		made: h.make(t, h.proof("made", "waits")), gateway: h.start(t, h.gateway("runner")),
	}
}

func (o lasting) calls(e engine.Engine, files io.Reader) map[Call]func(ctx context.Context) error {
	return map[Call]func(ctx context.Context) error{
		Wait: func(ctx context.Context) error { _, err := e.Wait(ctx, o.waiter); return err },
		Output: func(ctx context.Context) error {
			_, err := e.Output(ctx, o.waiter, time.Time{}, plenty, func([]byte) {})
			return err
		},
		Copy:    func(ctx context.Context) error { return e.Copy(ctx, o.made, files) },
		Changes: func(ctx context.Context) error { return e.Changes(ctx, func() {}) },
		Stop:    func(ctx context.Context) error { return e.Stop(ctx, o.stubborn) },
		Run: func(ctx context.Context) error {
			_, _, _, err := e.Run(ctx, o.gateway, []string{GuestPath, "refuses to end"}, nil, 1)
			return err
		},
	}
}

func endsEachCall(t *testing.T, h Host) {
	of := h.lasting(t)
	files, w := io.Pipe() // in which nobody writes
	defer w.Close()
	for call, ask := range of.calls(h.Engine, files) {
		ctx, leave := context.WithTimeout(t.Context(), 50*time.Millisecond)
		if err := ask(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s ended with %v", call, err)
		}
		leave()
	}
	if state, err := h.Engine.State(t.Context(), of.waiter); err != nil || !state.Running {
		t.Errorf("after them the container is %+v, %v", state, err)
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	if _, err := h.Engine.Create(ctx, h.proof("late", "waits")); !errors.Is(err, context.Canceled) {
		t.Errorf("a call whose context had ended gave %v", err)
	}
	if all := h.owned(t, h.Instance, engine.KindContainer); len(all) != 4 {
		t.Errorf("it made one of %+v", all)
	}
}

// goesOnWithAProgram holds that a program in a gateway does not end with the call that began
// it, so what it does may come after what a later one did.
func goesOnWithAProgram(t *testing.T, h Host) {
	id := h.start(t, h.gateway("runner"))
	ctx, leave := context.WithCancel(inTime(t))
	defer leave()
	ended := h.goesOn(ctx, t, id)
	leave()
	if a := <-ended; !errors.Is(a.err, context.Canceled) {
		t.Errorf("the call ended with %d, %v", a.code, a.err)
	}
	// The end of another container is a moment of the engine's own clock.
	h.hears(t, id, working, h.wait(t, h.start(t, h.proof("clock", "rests"))).Ended)
}

// endsAProgram holds that a program ends with its gateway, and that whoever hears its end is
// soon told that the gateway does not run.
func endsAProgram(t *testing.T, h Host) {
	for name, end := range map[string]func(o engine.Object) error{
		"stopped": func(o engine.Object) error { return h.Engine.Stop(t.Context(), o.ID) },
		"removed": func(o engine.Object) error { return h.Engine.Remove(t.Context(), o) },
	} {
		c, ctx := h.gateway(name), inTime(t)
		gateway := engine.Object{Kind: engine.KindContainer, ID: h.start(t, c), Name: c.Name, Owner: c.Owner}
		ended, over := h.goesOn(ctx, t, gateway.ID), make(chan error, 1)
		go func() { over <- end(gateway) }()
		if a := <-ended; ctx.Err() != nil || a.err == nil && a.code == 0 {
			t.Errorf("the program of one that is %s ended with %d, %v", name, a.code, a.err)
		}
		for {
			state, err := h.Engine.State(ctx, gateway.ID)
			if err == nil && !state.Running || errors.Is(err, engine.ErrNotFound) {
				break
			}
			if err != nil {
				t.Fatalf("the state of one that is %s is told with %v", name, err)
			}
			<-time.After(10 * time.Millisecond)
		}
		if err := <-over; err != nil {
			t.Errorf("one that is %s gave %v", name, err)
		}
	}
}

// answer is how a call of Run ended.
type answer struct {
	code int
	err  error
}

// goesOn begins a program in a gateway that does not end by itself, and comes back once it
// is at work.
func (h Host) goesOn(ctx context.Context, t *testing.T, gateway string) <-chan answer {
	t.Helper()
	ended := make(chan answer, 1)
	go func() {
		code, _, _, err := h.Engine.Run(ctx, gateway, []string{GuestPath, "goes on"}, nil, 1)
		ended <- answer{code, err}
	}()
	h.hears(t, gateway, working, time.Time{})
	return ended
}

// losesTheEngine holds that none of them takes the loss of the engine for an end: a job
// whose controller believed that would be told as done while it runs.
func losesTheEngine(t *testing.T, h Host) {
	of := h.lasting(t)
	through, lose := h.Lost(t)
	type answer struct {
		call Call
		err  error
	}
	calls := of.calls(through, grows())
	answers := make(chan answer, len(calls))
	ctx := inTime(t)
	for call, ask := range calls {
		go func() { answers <- answer{call, ask(ctx)} }()
	}
	<-time.After(50 * time.Millisecond) // so that each waits; lose waits for one that is slower
	back := lose()
	defer back()
	for range calls {
		if a := <-answers; !errors.Is(a.err, engine.ErrUnavailable) {
			t.Errorf("%s ended with %v", a.call, a.err)
		}
	}
}

// grows is a tar whose one file goes on until nobody reads it. An engine that is lost
// while a tar gives nothing may show with its next bytes alone.
func grows() io.Reader {
	files, w := io.Pipe()
	go func() {
		all := tar.NewWriter(w)
		err := all.WriteHeader(&tar.Header{Name: "grows", Typeflag: tar.TypeReg, Mode: 0o600, Size: 1 << 30})
		for err == nil {
			<-time.After(time.Millisecond)
			_, err = all.Write([]byte{0})
		}
	}()
	return files
}
