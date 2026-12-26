// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// step is a call on a container, with a Docker where it goes well.
type step struct {
	on   func(t *testing.T) *stock
	call func(ctx context.Context, e *Engine) error
}

// steps are the calls that make a container and those on one.
func steps() map[string]step {
	it := func(part engine.Part, state container.State, says any) func(*testing.T) *stock {
		return func(t *testing.T) *stock {
			s := withOne(t, part, state)
			s.says, s.other = says, func(in io.Reader, to wire) {
				drain(in, to)
				s.ends(0)
			}
			return s
		}
	}
	return map[string]step{
		"Create": {func(t *testing.T) *stock {
			return &stock{t: t, networks: []network.Network{closedNetwork("mine")}, volumes: []volume.Volume{{Name: "lane"}}, driver: "cgroupfs"}
		}, func(ctx context.Context, e *Engine) error { _, err := e.Create(ctx, aCapsule()); return err }},
		"OpenJobNetwork": {func(t *testing.T) *stock {
			return &stock{t: t, networks: []network.Network{anUplink("mine")}}
		}, func(ctx context.Context, e *Engine) error {
			_, err := e.OpenJobNetwork(ctx, theUplink(), aGateway())
			return err
		}},
		"Copy":  {it(engine.PartCapsule, created, nil), func(ctx context.Context, e *Engine) error { return e.Copy(ctx, "it", strings.NewReader("a tar")) }},
		"Start": {it(engine.PartCapsule, created, nil), func(ctx context.Context, e *Engine) error { return e.Start(ctx, "it") }},
		"State": {it(engine.PartCapsule, runs, nil), func(ctx context.Context, e *Engine) error { _, err := e.State(ctx, "it"); return err }},
		"Wait":  {it(engine.PartCapsule, over, container.WaitResponse{}), func(ctx context.Context, e *Engine) error { _, err := e.Wait(ctx, "it"); return err }},
		"Stop":  {it(engine.PartCapsule, runs, nil), func(ctx context.Context, e *Engine) error { return e.Stop(ctx, "it") }},
		"Input": {it(engine.PartCapsule, runs, nil), func(ctx context.Context, e *Engine) error { return e.Input(ctx, "it", "a line") }},
		"Output": {it(engine.PartCapsule, over, strings.NewReader(frame(stdcopy.Stdout, "a line\n"))), func(ctx context.Context, e *Engine) error {
			_, err := e.Output(ctx, "it", time.Time{}, engine.Bound{Line: 8, Bytes: 8}, func([]byte) {})
			return err
		}},
		"Run": {it(engine.PartGateway, runs, nil), func(ctx context.Context, e *Engine) error {
			_, _, _, err := e.Run(ctx, "it", []string{"/rules"}, []byte("the rules"), 8)
			return err
		}},
	}
}

// TestEachStepOfACallMayFail, and says why: Docker is away at any question of a
// call, goes in the middle of its answer, or the context of the call ends there.
func TestEachStepOfACallMayFail(t *testing.T) {
	type breaks func(s *stock, conn wire, leave context.CancelCauseFunc, whole chan<- bool) (refused error)
	for name, one := range steps() {
		for way, c := range map[string]struct {
			broken breaks // it says whether the answer came whole for all that
			want   error
		}{
			"Docker is not there": {func(_ *stock, _ wire, _ context.CancelCauseFunc, whole chan<- bool) error {
				whole <- false
				return &net.OpError{Op: "dial", Net: "unix", Err: syscall.ECONNREFUSED}
			}, engine.ErrUnavailable},
			"Docker hangs up": {func(_ *stock, conn wire, _ context.CancelCauseFunc, whole chan<- bool) error {
				whole <- false
				return conn.Close()
			}, engine.ErrUnavailable},
			"Docker is cut": {func(s *stock, conn wire, _ context.CancelCauseFunc, whole chan<- bool) error {
				go func() { whole <- s.serve(conn, true) }()
				return nil
			}, engine.ErrUnavailable},
			"its context ends": {func(_ *stock, conn wire, leave context.CancelCauseFunc, whole chan<- bool) error {
				whole <- false
				go func() {
					leave(errors.New("the time of this step is over"))
					drain(conn, conn)
				}()
				return nil
			}, context.Canceled},
		} {
			t.Run(name+", and "+way, func(t *testing.T) {
				for at := 1; ; at++ {
					ctx, leave := context.WithCancelCause(t.Context())
					s, asked, whole := one.on(t), 0, make(chan bool, 1)
					err := one.call(ctx, wired(t, func(number int, conn wire) error {
						asked = number
						if number == at {
							return c.broken(s, conn, leave, whole)
						}
						go s.serve(conn, false)
						return nil
					}))
					leave(nil)
					if asked < at {
						if err != nil || at == 1 {
							t.Errorf("after %d questions with an answer it gave %v", asked, err)
						}
						return
					}
					if way == "Docker is cut" && err != nil && strings.Contains(err.Error(), "about this machine") {
						continue // of that answer alone the library keeps no more than the text
					}
					if !<-whole && (!errors.Is(err, c.want) || errors.Is(err, engine.ErrUnavailable) != errors.Is(c.want, engine.ErrUnavailable)) {
						t.Errorf("at question %d it gave %v; want %v", at, err, c.want)
					}
				}
			})
		}
	}
}
