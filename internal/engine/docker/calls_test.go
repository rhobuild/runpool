// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// call is one of the port, with a Docker where it goes well. One that asks a single
// question has none.
type call struct {
	on  func() *stock
	ask func(ctx context.Context, e *Engine) error
}

func calls() map[string]call {
	cache := engine.Owner{Instance: "mine", Part: engine.PartCache}
	it := func(part engine.Part, state container.State, says any) func() *stock {
		return func() *stock {
			s := withOne(part, state)
			s.says, s.other = says, func(in io.Reader, to wire) {
				if part == engine.PartGateway { // whose program may write before it reads
					_, _ = io.WriteString(to, frame(stdcopy.Stdout, "it begins"))
				}
				drain(in)
				s.code = new(0)
			}
			return s
		}
	}
	full := func() *stock {
		return &stock{
			info:       map[string]any{"CgroupVersion": "2", "CgroupDriver": "cgroupfs"},
			containers: []container.InspectResponse{aContainer("c", cache.Labels(), runs)},
			networks:   []network.Network{anUplink("mine"), aNetwork("mine")},
			volumes:    []volume.Volume{{Name: "lane", Labels: cache.Labels()}},
		}
	}
	return map[string]call{
		"Facts":  {full, func(ctx context.Context, e *Engine) error { _, err := e.Facts(ctx); return err }},
		"Create": {full, func(ctx context.Context, e *Engine) error { _, err := e.Create(ctx, aCapsule()); return err }},
		"OpenJobNetwork": {full, func(ctx context.Context, e *Engine) error {
			_, err := e.OpenJobNetwork(ctx, engine.Network{ID: anUplink("mine").ID}, aGateway())
			return err
		}},
		"Owned": {full, func(ctx context.Context, e *Engine) error {
			_, err := e.Owned(ctx, engine.Owner{Instance: "mine"})
			return err
		}},
		"Remove": {full, func(ctx context.Context, e *Engine) error {
			return e.Remove(ctx, engine.Object{Kind: engine.KindVolume, ID: "lane", Owner: cache})
		}},
		"MakeVolume": {full, func(ctx context.Context, e *Engine) error { return e.MakeVolume(ctx, "lane", cache) }},
		"Uplink": {func() *stock { return &stock{} }, func(ctx context.Context, e *Engine) error {
			_, err := e.Uplink(ctx, "mine")
			return err
		}},
		"Copy":  {it(engine.PartCapsule, created, nil), func(ctx context.Context, e *Engine) error { return e.Copy(ctx, "it", strings.NewReader("a tar")) }},
		"Start": {it(engine.PartCapsule, created, nil), func(ctx context.Context, e *Engine) error { return e.Start(ctx, "it") }},
		"Wait":  {it(engine.PartCapsule, over, container.WaitResponse{}), func(ctx context.Context, e *Engine) error { _, err := e.Wait(ctx, "it"); return err }},
		"Stop":  {it(engine.PartCapsule, runs, nil), func(ctx context.Context, e *Engine) error { return e.Stop(ctx, "it") }},
		"Input": {it(engine.PartCapsule, runs, nil), func(ctx context.Context, e *Engine) error { return e.Input(ctx, "it", "a line") }},
		"Output": {it(engine.PartCapsule, over, http.NoBody), func(ctx context.Context, e *Engine) error {
			_, err := e.Output(ctx, "it", time.Time{}, engine.Bound{Line: 8, Bytes: 8}, func([]byte) {})
			return err
		}},
		"Run": {it(engine.PartGateway, runs, nil), func(ctx context.Context, e *Engine) error {
			_, _, _, err := e.Run(ctx, "it", []string{"/rules"}, []byte("the rules"), 8)
			return err
		}},
		"Changes":     {nil, func(ctx context.Context, e *Engine) error { return e.Changes(ctx, func() {}) }},
		"Ranges":      {nil, func(ctx context.Context, e *Engine) error { _, err := e.Ranges(ctx); return err }},
		"Digest":      {nil, func(ctx context.Context, e *Engine) error { _, err := e.Digest(ctx, "image:1", nil); return err }},
		"Images":      {nil, func(ctx context.Context, e *Engine) error { _, err := e.Images(ctx); return err }},
		"RemoveImage": {nil, func(ctx context.Context, e *Engine) error { return e.RemoveImage(ctx, imageID) }},
	}
}

// TestNoCallTakesTheLossOfDockerForAnAnswer, at any of its questions: whoever hears of a
// loss asks again, and whoever hears another thing gives a job up. A context that ends is
// told as itself, also when it ends with a cause.
func TestNoCallTakesTheLossOfDockerForAnAnswer(t *testing.T) {
	for name, one := range calls() {
		for way, c := range map[string]struct {
			breaks func(conn wire, leave context.CancelCauseFunc) (refused error)
			want   error
		}{
			"Docker is not there": {func(wire, context.CancelCauseFunc) error {
				return &net.OpError{Op: "dial", Net: "unix", Err: syscall.ECONNREFUSED}
			}, engine.ErrUnavailable},
			"its context ends": {func(conn wire, leave context.CancelCauseFunc) error {
				go func() {
					leave(errors.New("the time of this step is over"))
					drain(conn)
				}()
				return nil
			}, context.Canceled},
		} {
			t.Run(name+", and "+way, func(t *testing.T) {
				for at := 1; ; at++ {
					ctx, leave := context.WithCancelCause(t.Context())
					s, asked := &stock{}, 0
					if one.on != nil {
						s = one.on()
					}
					err := one.ask(ctx, wired(t, func(number int, conn wire) error {
						asked = number
						if number == at {
							return c.breaks(conn, leave)
						}
						go s.serve(conn)
						return nil
					}))
					leave(nil)
					if asked < at {
						if err != nil {
							t.Errorf("after %d questions with an answer it gave %v", asked, err)
						}
						return
					}
					if !errors.Is(err, c.want) || errors.Is(err, engine.ErrUnavailable) != errors.Is(c.want, engine.ErrUnavailable) {
						t.Errorf("at question %d it gave %v; want %v", at, err, c.want)
					}
					if one.on == nil {
						return
					}
				}
			})
		}
	}
}

// TestADockerThatStopsEndsNothing: it ends its answers in good order and leaves the
// containers as they are, so a job that runs would be told as done.
func TestADockerThatStopsEndsNothing(t *testing.T) {
	all := calls()
	for _, c := range []struct {
		name string
		says any
	}{{"Wait", container.WaitResponse{}}, {"Wait", http.NoBody}, {"Output", http.NoBody}, {"Run", nil}, {"Changes", http.NoBody}} {
		s := withOne(engine.PartGateway, runs)
		s.says, s.other = c.says, func(io.Reader, wire) {}
		if err := all[c.name].ask(t.Context(), wired(t, func(_ int, conn wire) error { go s.serve(conn); return nil })); !errors.Is(err, engine.ErrUnavailable) {
			t.Errorf("%s, of an answer that is %v, gave %v", c.name, c.says, err)
		}
	}
}

// TestALineThatNobodyTakesIsGivenUp after its own time, and sooner when its context ends.
func TestALineThatNobodyTakesIsGivenUp(t *testing.T) {
	for name, c := range map[string]struct {
		silent bool // Docker does not even hand the connection over
		leaves time.Duration
		after  time.Duration
	}{
		"nobody answers":                  {true, time.Hour, 10 * time.Second},
		"nobody reads, and he had enough": {false, time.Second, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := withOne(engine.PartCapsule, runs)
				s.other = func(io.Reader, wire) {
					select {
					case <-time.After(2 * time.Hour): // so that one that waits for him ends as well
					case <-t.Context().Done():
					}
				}
				e := wired(t, func(number int, conn wire) error {
					if number == 2 && c.silent {
						go drain(conn)
					} else {
						go s.serve(conn)
					}
					return nil
				})
				ctx, leave := context.WithTimeout(t.Context(), c.leaves)
				defer leave()
				start := time.Now()
				err := e.Input(ctx, "it", "a line")
				if waited := time.Since(start); err == nil || waited != c.after || errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("after %s it gave %v; want an error after %s", waited, err, c.after)
				}
			})
		})
	}
}

// TestATarThatCannotBeReadIsNoDockerThatIsAway, or whoever gave it would wait for
// Docker and give it again.
func TestATarThatCannotBeReadIsNoDockerThatIsAway(t *testing.T) {
	why := errors.New("the disk is gone")
	e := engineOf(t, withOne(engine.PartCapsule, created).answer)
	err := e.Copy(t.Context(), "it", io.MultiReader(strings.NewReader("a t"), cut{why}))
	if !errors.Is(err, why) || errors.Is(err, engine.ErrUnavailable) {
		t.Errorf("got %v", err)
	}
}

// cut is a text that ends before its end.
type cut struct{ why error }

func (c cut) Read([]byte) (int, error) { return 0, c.why }

func TestAContainerThatRanOutOfMemoryIsToldSo(t *testing.T) {
	s := withOne(engine.PartCapsule, over)
	s.says = container.WaitResponse{}
	if state, err := engineOf(t, s.answer).Wait(t.Context(), "it"); err != nil || !state.OutOfMemory || state.Code != 137 {
		t.Errorf("it ended as %+v, %v", state, err)
	}
}

// TestAnErrorKeepsItsMeaning, by a question to Docker alone and by one that it
// takes to a registry.
func TestAnErrorKeepsItsMeaning(t *testing.T) {
	refused := func(status int) daemon {
		return func(*http.Request) (int, any, error) { return said(status, "it says no") }
	}
	for name, c := range map[string]struct {
		answer        daemon
		here, further error // nil is an error of no kind
	}{
		"it is not there":     {refused(http.StatusNotFound), engine.ErrNotFound, engine.ErrNotFound},
		"Docker is not there": {func(*http.Request) (int, any, error) { return 0, nil, syscall.ECONNREFUSED }, engine.ErrUnavailable, engine.ErrUnavailable},
		"Docker went away in the middle": {func(*http.Request) (int, any, error) { return http.StatusOK, cut{io.ErrUnexpectedEOF}, nil },
			engine.ErrUnavailable, engine.ErrUnavailable},
		"the registry is away":             {refused(http.StatusServiceUnavailable), engine.ErrUnavailable, nil},
		"the registry was asked too often": {refused(http.StatusTooManyRequests), nil, engine.ErrLimited},
		"it went wrong":                    {refused(http.StatusInternalServerError), nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := engineOf(t, c.answer)
			_, here := e.Image(t.Context(), pinned)
			_, further := e.Digest(t.Context(), "registry.example/image", nil)
			for asked, one := range map[string]struct{ got, want error }{"Docker": {here, c.here}, "the registry": {further, c.further}} {
				for _, kind := range []error{engine.ErrNotFound, engine.ErrUnavailable, engine.ErrLimited} {
					if one.got == nil || errors.Is(one.got, kind) != errors.Is(one.want, kind) {
						t.Errorf("%s: got %v; want it to be %v", asked, one.got, one.want)
					}
				}
			}
		})
	}
}

// frame is how Docker writes what a container says, with the stream that it is of.
func frame(of stdcopy.StdType, text string) string {
	return string([]byte{byte(of), 0, 0, 0, 0, 0, 0, byte(len(text))}) + text
}

// TestALogThatDockerCannotReadIsAnError: it says so among what the container wrote, and
// ends in good order.
func TestALogThatDockerCannotReadIsAnError(t *testing.T) {
	s := withOne(engine.PartCapsule, over)
	s.says = strings.NewReader(frame(stdcopy.Stdout, "a line\n") + frame(stdcopy.Systemerr, "no space"))
	if err := calls()["Output"].ask(t.Context(), engineOf(t, s.answer)); err == nil || !strings.Contains(err.Error(), "no space") {
		t.Errorf("got %v", err)
	}
}
