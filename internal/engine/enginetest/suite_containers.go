// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func saysItsMachine(t *testing.T, h Host) {
	facts, err := h.Engine.Facts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if facts.Architecture != h.Architecture || facts.Processors < engine.Processor || facts.Memory <= 0 || facts.Cgroups < 1 || facts.Cgroups > 2 {
		t.Errorf("the machine is %+v, want one of %s", facts, h.Architecture)
	}
	if again, err := h.Engine.Facts(t.Context()); err != nil || facts.ID == "" || again.ID != facts.ID {
		t.Errorf("the engine is %q, and then %q, %v", facts.ID, again.ID, err)
	}
}

func tellsHowOneEnded(t *testing.T, h Host) {
	id := h.make(t, h.proof("speaker", "says", "a", "b"))
	if state, err := h.Engine.State(t.Context(), id); err != nil || state != (engine.State{}) {
		t.Fatalf("before its start it is %+v, %v", state, err)
	}
	if _, err := h.Engine.Output(t.Context(), id, time.Time{}, plenty, func([]byte) {}); err == nil {
		t.Error("before its start its output ended as if it had")
	}
	if err := h.Engine.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	state := h.wait(t, id)
	if state.Running || state.Code != spoken || state.Started.IsZero() || state.Ended.Before(state.Started) {
		t.Errorf("at its end it is %+v, want the code %d and its two times", state, spoken)
	}
	if again, err := h.Engine.State(t.Context(), id); err != nil || again != state {
		t.Errorf("State says %+v, %v, and Wait said %+v", again, err, state)
	}
	if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{"a", "b"}) {
		t.Errorf("its standard output is %q", said)
	}
}

func startsByID(t *testing.T, h Host) {
	c := h.proof("speaker", "says", "a")
	c.Image = h.Untagged
	if state := h.wait(t, h.start(t, c)); state.Code != spoken {
		t.Errorf("it ended with %+v", state)
	}
}

func hearsFromAMoment(t *testing.T, h Host) {
	c := h.proof("echo", "repeats")
	c.Input = true
	id := h.start(t, c)
	var whole []string
	var moment time.Time
	if _, err := h.Engine.Output(t.Context(), id, time.Time{}, plenty, func(line []byte) {
		whole = append(whole, string(line))
		if string(line) != ready {
			return
		}
		// The end of another container is a moment of the engine's own clock.
		moment = h.wait(t, h.start(t, h.proof("clock", "rests"))).Ended
		if err := h.Engine.Input(t.Context(), id, "after"); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(whole, []string{ready, "after"}) {
		t.Errorf("from its start it said %q", whole)
	}
	if said := h.said(t, id, moment); !slices.Equal(said, []string{"after"}) {
		t.Errorf("from the moment on it said %q", said)
	}
}

func givesOneLine(t *testing.T, h Host) {
	c := h.proof("echo", "repeats")
	c.Input = true
	id := h.make(t, c)
	if err := h.Engine.Input(t.Context(), id, "early"); err == nil {
		t.Error("a container that had not started took a line")
	}
	if err := h.Engine.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := h.Engine.Input(t.Context(), id, "one\ntwo"); err == nil {
		t.Error("two lines were taken for one")
	}
	if err := h.Engine.Input(t.Context(), id, "one"); err != nil {
		t.Fatal(err)
	}
	if state := h.wait(t, id); state.Code != 0 { // it ends when its input does
		t.Errorf("it ended with %+v", state)
	}
	if err := h.Engine.Input(t.Context(), id, "late"); err == nil {
		t.Error("a container that ended took a line")
	}
	if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{ready, "one"}) {
		t.Errorf("it was given %q", said)
	}
	if err := h.Engine.Input(t.Context(), h.start(t, h.proof("deaf", "waits")), "one"); err == nil {
		t.Error("a container that takes no input took a line")
	}
	if state := h.wait(t, h.start(t, h.proof("empty", "repeats"))); state.Code != 0 { // there is nothing to wait for
		t.Errorf("one that takes no input ended with %+v", state)
	}
}

func startsOnce(t *testing.T, h Host) {
	id := h.start(t, h.proof("worker", "waits"))
	if err := h.Engine.Start(t.Context(), id); err != nil {
		t.Errorf("to start one that runs gave %v", err)
	}
	if err := h.Engine.Stop(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	ended := h.wait(t, id)
	if err := h.Engine.Start(t.Context(), id); err == nil {
		t.Error("a container that ended started again")
	}
	if state, err := h.Engine.State(t.Context(), id); err != nil || state != ended {
		t.Errorf("it ended as %+v, and now it is %+v, %v", ended, state, err)
	}
}

func copiesBeforeTheStart(t *testing.T, h Host) {
	files := func(file tar.Header, text string) *bytes.Buffer {
		var all bytes.Buffer
		w := tar.NewWriter(&all)
		file.Size = int64(len(text))
		if err := errors.Join(w.WriteHeader(&tar.Header{Name: "./run/", Typeflag: tar.TypeDir, Mode: 0o755}), w.WriteHeader(&file)); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return &all
	}
	order := tar.Header{Name: "./run/order", Typeflag: tar.TypeReg, Mode: 0o600}
	id := h.make(t, h.proof("reader", "reads", "run/link"))
	for _, some := range []*bytes.Buffer{ // the second leaves what the first one brought
		files(tar.Header{Name: "./run/link", Typeflag: tar.TypeSymlink, Mode: 0o777, Linkname: "order"}, ""),
		files(order, "the order\n"),
	} {
		if err := h.Engine.Copy(t.Context(), id, some); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Engine.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	h.wait(t, id)
	if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{"the order"}) {
		t.Errorf("it read %q", said)
	}
	if err := h.Engine.Copy(t.Context(), id, files(order, "another\n")); err == nil {
		t.Error("a file was copied into a container that had started")
	}
}

func endsWhatDoesNotEnd(t *testing.T, h Host) {
	for does, code := range map[string]int{"waits": 0, "refuses to end": killed} {
		c := h.proof(map[int]string{0: "obeys", killed: "resists"}[code], does)
		if code == 0 {
			c.Limits.Stop = time.Minute // a slow machine is no reason to kill it
		}
		id := h.start(t, c)
		h.hearsReady(t, id)
		ctx, leave := context.WithTimeout(t.Context(), 10*time.Millisecond)
		if err := h.Engine.Stop(ctx, id); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		leave()
		if err := h.Engine.Stop(t.Context(), id); err != nil { // after one that did not wait for the end
			t.Fatal(err)
		}
		if state, err := h.Engine.State(t.Context(), id); err != nil || state.Running || state.Code != code {
			t.Errorf("one that %s is %+v, %v once it was stopped, want the code %d", does, state, err, code)
		}
		if err := h.Engine.Stop(t.Context(), id); err != nil {
			t.Errorf("stop one that ended: %v", err)
		}
	}
}

func endsEachCall(t *testing.T, h Host) {
	e, gateway := h.Engine, h.start(t, h.gateway("runner"))
	id, stubborn := h.start(t, h.proof("waiter", "waits")), h.start(t, h.proof("stubborn", "refuses to end"))
	made := h.make(t, h.proof("made", "waits"))
	for call, ask := range map[Call]func(ctx context.Context) error{
		Wait: func(ctx context.Context) error { _, err := e.Wait(ctx, id); return err },
		Output: func(ctx context.Context) error {
			_, err := e.Output(ctx, id, time.Time{}, plenty, func([]byte) {})
			return err
		},
		Copy: func(ctx context.Context) error {
			files, w := io.Pipe() // in which nobody writes
			defer w.Close()
			return e.Copy(ctx, made, files)
		},
		Changes: func(ctx context.Context) error { return e.Changes(ctx, func() {}) },
		Stop:    func(ctx context.Context) error { return e.Stop(ctx, stubborn) },
		Run: func(ctx context.Context) error {
			_, _, _, err := e.Run(ctx, gateway, []string{GuestPath, "refuses to end"}, nil, 1)
			return err
		},
	} {
		ctx, leave := context.WithTimeout(t.Context(), 50*time.Millisecond)
		if err := ask(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s ended with %v", call, err)
		}
		leave()
	}
	if state, err := e.State(t.Context(), id); err != nil || !state.Running {
		t.Errorf("after them the container is %+v, %v", state, err)
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	if _, err := e.Create(ctx, h.proof("late", "waits")); !errors.Is(err, context.Canceled) {
		t.Errorf("a call whose context had ended gave %v", err)
	}
	if all := h.owned(t, h.Instance, engine.KindContainer); len(all) != 4 {
		t.Errorf("it made one of %+v", all)
	}
}

func runsInAGateway(t *testing.T, h Host) {
	type answer struct {
		code    int
		output  string
		dropped int64
	}
	run := func(id string, limit int, program ...string) (answer, error) {
		code, output, dropped, err := h.Engine.Run(t.Context(), id, program, []byte("rules"), limit)
		return answer{code, string(output), dropped}, err
	}
	id := h.start(t, h.gateway("runner"))
	if got, err := run(id, 1<<10, GuestPath, "repeats"); err != nil || got != (answer{0, ready + "\nrules", 0}) {
		t.Errorf("it answered %+v, %v", got, err)
	}
	if got, err := run(id, len(ready), GuestPath, "repeats"); err != nil || got != (answer{0, ready, 6}) {
		t.Errorf("with a limit of its first word it answered %+v, %v", got, err)
	}
	if got, err := run(id, 1<<10, GuestPath, "says", "a"); err != nil || got.code != spoken || !strings.Contains(got.output, unheard) {
		t.Errorf("one that ends with %d and writes errors gave %+v, %v", spoken, got, err)
	}
	if got, err := run(id, 1, "/nothing"); err == nil && got.code == 0 {
		t.Error("a program that is not there ran")
	}
	if _, err := run(id, 1); err == nil {
		t.Error("no program ran")
	}
	if _, err := run(id, 0, GuestPath, "repeats"); err == nil {
		t.Error("a program ran with no limit to its output")
	}
	if err := h.Engine.Stop(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := run(id, 1<<10, GuestPath, "repeats"); err == nil {
		t.Error("a program ran in a gateway that had ended")
	}
	if _, err := run(h.start(t, h.proof("other", "waits")), 1<<10, GuestPath, "repeats"); err == nil {
		t.Error("a program ran in a container that is no gateway")
	}
}

func endsAFlood(t *testing.T, h Host) {
	id := h.start(t, h.proof("flood", "floods"))
	bound, heard := engine.Bound{Line: 1 << 10, Bytes: 1 << 10}, 0
	dropped, err := h.Engine.Output(t.Context(), id, time.Time{}, bound, func(line []byte) { heard += len(line) + 1 })
	if err != nil {
		t.Fatal(err)
	}
	if all := floodLines * (len(floodLine) + 1); heard == 0 || heard > bound.Bytes || heard+int(dropped) != all {
		t.Errorf("of %d bytes, %d were heard and %d were dropped; the bound is %d", all, heard, dropped, bound.Bytes)
	}
}

func keepsSomeOutput(t *testing.T, h Host) {
	c := h.proof("flood", "floods")
	c.Limits.Log = 1 << 14
	id := h.start(t, c)
	h.wait(t, id)
	kept := int64(len(h.said(t, id, time.Time{})) * (len(floodLine) + 1))
	if kept == 0 || kept > c.Limits.Log+int64(len(floodLine)+1) { // the line that fills it is whole
		t.Errorf("of an output with a limit of %d bytes it kept %d", c.Limits.Log, kept)
	}
}

func refusesWhatCheckRefuses(t *testing.T, h Host) {
	for name, wrong := range map[string]func(c *engine.Container){
		"has no limit of processes": func(c *engine.Container) { c.Limits.Processes = 0 },
		"is of nobody":              func(c *engine.Container) { c.Owner = engine.Owner{} },
		"is of a tag":               func(c *engine.Container) { c.Image = h.Tag },
	} {
		c := h.proof("wrong", "waits")
		wrong(&c)
		if id, err := h.Engine.Create(t.Context(), c); err == nil {
			t.Errorf("a container that %s was made: %s", name, id)
		}
	}
	h.make(t, h.proof("twin", "waits"))
	if _, err := h.Engine.Create(t.Context(), h.proof("twin", "waits")); !errors.Is(err, engine.ErrAlreadyExists) {
		t.Errorf("a second container of the same name gave %v", err)
	}
	if all := h.owned(t, h.Instance, engine.KindContainer); len(all) != 1 {
		t.Errorf("there are %d containers, want the first twin alone", len(all))
	}
}

func saysWhatIsNotThere(t *testing.T, h Host) {
	const nothing = "00000000000000000000000000000000000000000000000000000000000000ff"
	ctx, e := t.Context(), h.Engine
	absent, bare := h.proof("absent", "waits"), h.proof("bare", "waits")
	absent.Image = "sha256:" + nothing
	bare.Volumes = map[string]string{"/cache": h.Instance + "-nothing"} // an engine may make it, with no owner
	for call, ask := range map[Call]func() error{
		Start:  func() error { return e.Start(ctx, nothing) },
		Copy:   func() error { return e.Copy(ctx, nothing, new(bytes.Buffer)) },
		Input:  func() error { return e.Input(ctx, nothing, "one") },
		State:  func() error { _, err := e.State(ctx, nothing); return err },
		Wait:   func() error { _, err := e.Wait(ctx, nothing); return err },
		Stop:   func() error { return e.Stop(ctx, nothing) },
		Output: func() error { _, err := e.Output(ctx, nothing, time.Time{}, plenty, func([]byte) {}); return err },
		Run:    func() error { _, _, _, err := e.Run(ctx, nothing, []string{GuestPath}, nil, 1); return err },
		Image:  func() error { _, err := e.Image(ctx, absent.Image); return err },
		Create: func() error { _, err := e.Create(ctx, absent); return err },
	} {
		if err := ask(); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("%s of what is not there gave %v", call, err)
		}
	}
	if _, err := e.Create(ctx, bare); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("a container with a volume that is not there gave %v", err)
	}
	stray, empty := h.proof("stray", "waits"), h.proof("empty", "waits")
	stray.Network, empty.Program = nothing, []string{"/nothing"}
	for _, c := range []engine.Container{stray, empty} { // an engine may see it only when it starts
		if id, err := e.Create(ctx, c); err == nil && e.Start(ctx, id) == nil {
			t.Errorf("the container %q started", c.Name)
		}
	}
}
