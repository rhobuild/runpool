// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// runs starts a container of a program that the test gives.
func runs(t *testing.T, e *Engine, h Host, change func(c *engine.Container), program Program) (id string) {
	t.Helper()
	c := h.proof("program")
	c.Image = e.Add(engine.Image{}, map[string]Program{GuestPath: program})
	change(&c)
	return h.start(t, c)
}

func asItIs(*engine.Container) {}

// TestTheFakeKeepsALog: what a program writes aside takes the room of its first
// words, so who listens again from the start does not hear them.
func TestTheFakeKeepsALog(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		id := runs(t, e, h, func(c *engine.Container) { c.Limits.Log = 100 }, func(_ context.Context, p Process) int {
			fmt.Fprintln(p.Out, ready)
			fmt.Fprint(p.Errors, strings.Repeat("a", 100))
			fmt.Fprintln(p.Out, "busy")
			return 0
		})
		h.wait(t, id)
		if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{"busy"}) {
			t.Errorf("who comes late hears %q", said)
		}
	})
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		listens := make(chan struct{})
		id := runs(t, e, h, func(c *engine.Container) { c.Limits.Log = 1 }, func(_ context.Context, p Process) int {
			fmt.Fprintln(p.Out, ready)
			<-listens
			fmt.Fprintln(p.Out, "busy\nbusy again")
			return 0
		})
		var heard []string
		if _, err := e.Output(t.Context(), id, time.Time{}, plenty, func(line []byte) {
			if heard = append(heard, string(line)); len(heard) == 1 {
				close(listens)
			}
		}); err != nil || !slices.Equal(heard, []string{ready, "busy", "busy again"}) {
			t.Errorf("who listens all the time hears %q, %v", heard, err)
		}
	})
}

func TestTheFakeWritesWholeLines(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		id := runs(t, e, h, asItIs, func(_ context.Context, p Process) int {
			fmt.Fprint(p.Out, "to")
			<-time.After(time.Minute)
			fmt.Fprintln(p.Out, "day")
			return 0
		})
		from := h.wait(t, id).Started.Add(time.Second)
		if said := h.said(t, id, from); !slices.Equal(said, []string{"today"}) {
			t.Errorf("from the middle of a line on it said %q", said)
		}
	})
}

// TestTheFakeEndsAReadOfOneThatGoesOn: its program has always written the next
// line before anybody heard the last one.
func TestTheFakeEndsAReadOfOneThatGoesOn(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		next, written := make(chan struct{}), make(chan struct{})
		id := runs(t, e, h, asItIs, func(_ context.Context, p Process) int {
			fmt.Fprintln(p.Out, ready)
			for range next {
				fmt.Fprintln(p.Out, "more")
				written <- struct{}{}
			}
			return 0
		})
		ctx, leave := context.WithCancel(t.Context())
		heard := 0
		_, err := e.Output(ctx, id, time.Time{}, plenty, func([]byte) {
			if heard++; heard <= 10 {
				next <- struct{}{}
				<-written
			}
			leave()
		})
		close(next)
		if !errors.Is(err, context.Canceled) || heard != 2 { // and not less than there was by then
			t.Errorf("its context ended with two lines there, and it gave %d, and %v", heard, err)
		}
	})
}

func TestTheFakeCutsAProgramOfAGateway(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		id := h.start(t, h.gateway("runner"))
		stopped := make(chan error, 1)
		time.AfterFunc(time.Second, func() { stopped <- e.Stop(t.Context(), id) })
		if code, _, _, err := e.Run(t.Context(), id, []string{GuestPath, "refuses to end"}, nil, 1<<10); err != nil || code != killed {
			t.Errorf("a program that ended with its gateway gave the code %d, %v", code, err)
		}
		if err := <-stopped; err != nil { // the test has to be there when the answer comes
			t.Error(err)
		}
	})
}

// TestTheFakeRefusesWhatAnEngineCannotDo: the port does not say so, and a test
// that got it would pass.
func TestTheFakeRefusesWhatAnEngineCannotDo(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		ctx := t.Context()
		uplink, err := e.Uplink(ctx, h.Instance)
		if err != nil {
			t.Fatal(err)
		}
		job, err := e.OpenJobNetwork(ctx, uplink, h.gateway("runner"))
		if err != nil {
			t.Fatal(err)
		}
		late := h.proof("late", "waits")
		late.Owner.Runner, late.Network = "runner", job.ID
		id := h.make(t, late)
		if err := e.Stop(ctx, job.Gateway); err != nil {
			t.Fatal(err)
		}
		for _, o := range h.owned(t, h.Instance, engine.KindNetwork) {
			if err := e.Remove(ctx, o); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.Start(ctx, id); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("to start a container whose network went gave %v", err)
		}

		closed := h.proof("closed", "waits")
		closed.ReadOnly = true
		if err := e.Copy(ctx, h.make(t, closed), new(bytes.Buffer)); err == nil {
			t.Error("a file was copied into a root that is read only")
		}

		var all bytes.Buffer // an engine can take this one, and the fake says that it does not
		w := tar.NewWriter(&all)
		if err := errors.Join(w.WriteHeader(&tar.Header{Name: "hard", Typeflag: tar.TypeLink, Linkname: "guest"}), w.Close()); err != nil {
			t.Fatal(err)
		}
		if err := e.Copy(ctx, h.make(t, h.proof("open", "waits")), &all); err == nil {
			t.Error("a hard link was copied, and it leads to nothing")
		}
	})
}

func TestTheFakeLetsGoOfWhatItIsGiven(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		files, w := io.Pipe()
		written := make(chan error, 1)
		go func() {
			_, err := w.Write(make([]byte, 1<<20))
			written <- err
		}()
		if err := e.Copy(t.Context(), "nothing", files); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("Copy gave %v", err)
		}
		if err := <-written; !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("whoever wrote the files was told %v", err)
		}
	})
}

func TestTheFakeLosesASecondLine(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		id := runs(t, e, h, func(c *engine.Container) { c.Input = true }, func(_ context.Context, p Process) int {
			io.Copy(p.Out, p.In) //nolint:errcheck // what it was given is judged
			<-p.Stop
			return 0
		})
		for _, line := range []string{"one", "two"} { // an engine does not say that it lost one
			if err := e.Input(t.Context(), id, line); err != nil {
				t.Errorf("the line %q gave %v", line, err)
			}
		}
		if err := e.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{"one"}) {
			t.Errorf("it was given %q", said)
		}
	})
}

func TestTheFakeGivesOneTimeToEnd(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		c := h.proof("stubborn", "refuses to end")
		id, began := h.start(t, c), time.Now()
		ctx, leave := context.WithTimeout(t.Context(), c.Limits.Stop/2)
		defer leave()
		if err := e.Stop(ctx, id); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Stop gave %v", err)
		}
		if err := e.Stop(t.Context(), id); err != nil {
			t.Error(err)
		}
		if state := h.wait(t, id); state.Ended.Sub(began) != c.Limits.Stop || state.Code != 137 { // 128 and the number of SIGKILL
			t.Errorf("one that was stopped twice had %s, and ended with %d", state.Ended.Sub(began), state.Code)
		}
	})
}
