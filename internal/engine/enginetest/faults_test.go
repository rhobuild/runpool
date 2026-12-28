// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

var errPlayed = errors.New("a fault of this test")

func TestTheFakeFails(t *testing.T) {
	for name, body := range map[string]func(t *testing.T, e *Engine, h Host){
		"some times and then no more": func(t *testing.T, e *Engine, h Host) {
			e.Break(Create, Times(2, errPlayed))
			for i, want := range []error{errPlayed, errPlayed, nil} {
				if _, err := e.Create(t.Context(), h.proof("one", "waits")); !errors.Is(err, want) || len(e.Left()) != i/2 {
					t.Errorf("call %d gave %v, and there is %+v", i, err, e.Left())
				}
			}
		},
		"until it is mended": func(t *testing.T, e *Engine, _ Host) {
			mend := e.Break(Facts, Always(errPlayed))
			facts := func() error { _, err := e.Facts(t.Context()); return err }
			for range 3 {
				if err := facts(); !errors.Is(err, errPlayed) {
					t.Errorf("it gave %v", err)
				}
			}
			mendNext := e.Break(Facts, Always(errPlayed))
			if mend(); facts() == nil {
				t.Error("the end of one fault mended the next")
			}
			if mendNext(); facts() != nil {
				t.Error("it was mended, and fails")
			}
		},
		"after some that pass": func(t *testing.T, e *Engine, _ Host) {
			e.Break(Everything, Times(1, errPlayed).After(1))
			_, first := e.Facts(t.Context())
			_, second := e.Owned(t.Context(), engine.Owner{Instance: engine.AnyInstance})
			_, third := e.Facts(t.Context())
			if first != nil || !errors.Is(second, errPlayed) || third != nil {
				t.Errorf("three calls gave %v, %v and %v", first, second, third)
			}
		},
		"with no answer": func(t *testing.T, e *Engine, h Host) {
			for _, fault := range []Fault{Never(), Endless()} {
				e.Break(Create, fault)
				began := time.Now()
				ctx, leave := context.WithTimeout(t.Context(), time.Hour)
				if _, err := e.Create(ctx, h.proof("one", "waits")); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Hour {
					t.Errorf("after %s it gave %v", time.Since(began), err)
				}
				leave()
			}
			if left := e.Left(); len(left) > 0 {
				t.Errorf("there is %+v", left)
			}
		},
		"with an output that has no end": func(t *testing.T, e *Engine, h Host) {
			id := h.start(t, h.proof("speaker", "says", "a"))
			h.wait(t, id)
			e.Break(Output, Endless())
			ctx, leave := context.WithTimeout(t.Context(), time.Hour)
			defer leave()
			heard := 0
			if _, err := e.Output(ctx, id, time.Time{}, plenty, func([]byte) { heard++ }); !errors.Is(err, context.DeadlineExceeded) || heard < 3_000 {
				t.Errorf("in an hour it gave %d lines, and %v", heard, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) { bubble(t, Machine(), body) })
	}
}

func TestTheFakeLosesAnAnswer(t *testing.T) {
	for name, body := range map[string]func(t *testing.T, e *Engine, h Host){
		"and what it made is found": func(t *testing.T, e *Engine, h Host) {
			uplink, err := e.Uplink(t.Context(), h.Instance)
			if err != nil {
				t.Fatal(err)
			}
			e.Break(OpenJobNetwork, Done(1, errPlayed))
			if job, err := e.OpenJobNetwork(t.Context(), uplink, h.gateway("runner")); !errors.Is(err, errPlayed) || job.ID != "" {
				t.Errorf("it gave %+v, %v", job, err)
			}
			var parts []engine.Part
			all, err := e.Owned(t.Context(), engine.Owner{Instance: h.Instance})
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range all {
				parts = append(parts, o.Owner.Part)
			}
			if !slices.Equal(parts, []engine.Part{engine.PartUplink, engine.PartNetwork, engine.PartGateway}) {
				t.Errorf("there is %q", parts)
			}
		},
		"in the middle of an output": func(t *testing.T, e *Engine, h Host) {
			c := h.proof("echo", "repeats")
			c.Input = true
			id := h.start(t, c)
			<-time.After(time.Second) // it says that it is ready
			e.Break(Output, Done(1, errPlayed))
			var heard []string
			small := engine.Bound{Line: 16, Bytes: 1}
			dropped, err := e.Output(t.Context(), id, time.Time{}, small, func(line []byte) { heard = append(heard, string(line)) })
			if !errors.Is(err, errPlayed) || dropped != int64(len(ready+"\n")) || len(heard) > 0 {
				t.Errorf("it dropped %d bytes of all but %q, and ended with %v", dropped, heard, err)
			}
			if err := e.Input(t.Context(), id, "one"); err != nil {
				t.Fatal(err)
			}
			if said := h.said(t, id, time.Time{}); !slices.Equal(said, []string{ready, "one"}) {
				t.Errorf("the next read gave %q", said)
			}
		},
		"of a call that would go on": func(t *testing.T, e *Engine, h Host) {
			id := h.start(t, h.proof("waiter", "waits"))
			e.Break(Everything, Done(2, errPlayed))
			if _, err := e.Wait(inTime(t), id); !errors.Is(err, errPlayed) {
				t.Errorf("Wait gave %v", err)
			}
			if err := e.Changes(inTime(t), func() {}); !errors.Is(err, errPlayed) {
				t.Errorf("Changes gave %v", err)
			}
		},
		"of a call that fails by itself": func(t *testing.T, e *Engine, _ Host) {
			e.Break(Start, Done(1, errPlayed))
			if err := e.Start(t.Context(), "nothing"); !errors.Is(err, engine.ErrNotFound) {
				t.Errorf("Start gave %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) { bubble(t, Machine(), body) })
	}
}

func TestTheFakeGoesAwayAndComesBack(t *testing.T) {
	for _, test := range []struct {
		name             string
		killed, outlives bool
		during, after    bool // whether a container runs
	}{
		{"by an order", false, false, false, false},
		{"killed", true, false, true, false},
		{"by an order, and its containers outlive it", false, true, true, true},
		{"killed, and its containers outlive it", true, true, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			machine := Machine()
			machine.Outlives = test.outlives
			bubble(t, machine, func(t *testing.T, e *Engine, h Host) {
				c := h.proof("echo", "repeats")
				c.Input = true
				id, stubborn := h.start(t, c), h.start(t, h.proof("stubborn", "refuses to end"))
				lost := make(chan error, 1)
				go func() {
					_, err := e.Output(t.Context(), stubborn, time.Time{}, plenty, func([]byte) {})
					lost <- err
				}()
				<-time.After(time.Second)
				began := time.Now()
				up := e.Down(test.killed)
				if err := <-lost; !errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("what was being asked ended with %v", err)
				}
				if _, err := e.State(t.Context(), stubborn); !errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("while it was away it answered %v", err)
				}
				if running := e.Left()[1].State.Running; running != test.during {
					t.Errorf("while it was away a container ran: %t", running)
				}
				first := make(chan engine.State, 1)
				go func() { // asks until it answers again
					state, err := e.State(t.Context(), stubborn)
					for ; err != nil; state, err = e.State(t.Context(), stubborn) {
						<-time.After(time.Millisecond)
					}
					first <- state
				}()
				up()
				state := <-first
				if state.Running != test.after {
					t.Fatalf("after it the container is %+v", state)
				}
				if !test.after && (state.Code != killed || state.Ended.Sub(began) != c.Limits.Stop) {
					t.Errorf("it was given %s, and ended with %d", state.Ended.Sub(began), state.Code)
				}
				if test.after {
					if err := e.Input(t.Context(), id, "one"); err != nil {
						t.Fatal(err)
					}
					if said := h.said(t, id, began); !slices.Equal(said, []string{"one"}) {
						t.Errorf("after it the other said %q", said)
					}
				}
			})
		})
	}
}
