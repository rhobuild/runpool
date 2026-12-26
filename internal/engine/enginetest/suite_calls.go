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
