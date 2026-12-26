// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// given is a tar that can be closed.
type given struct {
	io.Reader
	closed bool
}

func (g *given) Close() error { g.closed = true; return nil }

// TestNothingIsCopiedAfterTheStart, and before it the tar goes as it came, from the
// root on. It is closed also when it is refused.
func TestNothingIsCopiedAfterTheStart(t *testing.T) {
	for name, c := range map[string]struct {
		state container.State
		goes  bool
	}{"it was made": {created, true}, "it runs": {runs, false}, "it ended": {over, false}} {
		t.Run(name, func(t *testing.T) {
			s, files := withOne(t, engine.PartCapsule, c.state), &given{Reader: strings.NewReader("a tar")}
			if err := s.wired(t).Copy(t.Context(), "it", files); (err == nil) != c.goes || !files.closed {
				t.Errorf("got %v, and the tar was closed: %v", err, files.closed)
			}
			if want := []string{"PUT containers/it/archive?noOverwriteDirNonDir=true&path=%2F"}; c.goes && (string(s.files) != "a tar" || !slices.Equal(s.changes, want)) {
				t.Errorf("Docker was given %q by %q", s.files, s.changes)
			}
			if !c.goes && len(s.changes) > 0 {
				t.Errorf("it asked for %q", s.changes)
			}
		})
	}
}

// leaves makes a call whose context ends after a minute, and holds it to end then.
// What it waits for comes after an hour, so that one that goes on ends as well.
func leaves(t *testing.T, comes func(), call func(ctx context.Context) error) {
	t.Helper()
	defer time.AfterFunc(time.Hour, comes).Stop()
	defer comes()
	ctx, leave := context.WithTimeout(t.Context(), time.Minute)
	defer leave()
	began := time.Now()
	err := call(ctx)
	if waited := time.Since(began); waited != time.Minute || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, engine.ErrUnavailable) {
		t.Errorf("after %s it gave %v; want the error of its context after a minute", waited, err)
	}
}

// TestACopyEndsWithItsContext also while nobody writes the tar, and whether or not
// that one can be closed.
func TestACopyEndsWithItsContext(t *testing.T) {
	for name, given := range map[string]func(files *io.PipeReader) io.Reader{
		"it can be closed":    func(files *io.PipeReader) io.Reader { return files },
		"it cannot be closed": func(files *io.PipeReader) io.Reader { return struct{ io.Reader }{files} },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				files, w := io.Pipe()
				e := withOne(t, engine.PartCapsule, created).wired(t)
				leaves(t, func() { w.Close() }, func(ctx context.Context) error { return e.Copy(ctx, "it", given(files)) })
			})
		})
	}
}

// TestATarThatCannotBeReadIsNoDockerThatIsAway, or whoever gave it would wait for
// Docker and give it again.
func TestATarThatCannotBeReadIsNoDockerThatIsAway(t *testing.T) {
	why := errors.New("the disk is gone")
	err := withOne(t, engine.PartCapsule, created).wired(t).Copy(t.Context(), "it", io.MultiReader(strings.NewReader("a t"), cut{why}))
	if !errors.Is(err, why) || errors.Is(err, engine.ErrUnavailable) {
		t.Errorf("got %v", err)
	}
}

// TestAContainerStartsOnce: Docker would start again one that ended.
func TestAContainerStartsOnce(t *testing.T) {
	for name, c := range map[string]struct {
		state container.State
		asks  []string
		fails bool
	}{
		"it was made": {created, []string{"POST containers/it/start"}, false},
		"it runs":     {runs, nil, false},
		"it ended":    {over, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := withOne(t, engine.PartCapsule, c.state)
			if err := engineOf(t, s.answer).Start(t.Context(), "it"); (err != nil) != c.fails || !slices.Equal(s.changes, c.asks) {
				t.Errorf("got %v, by %q", err, s.changes)
			}
		})
	}
}

// TestTheEndOfAContainerIsItsOwn, and not that of Docker, which ends an answer in
// good order when it stops and leaves the container as it is.
func TestTheEndOfAContainerIsItsOwn(t *testing.T) {
	waits := func(ctx context.Context, e *Engine) (engine.State, error) { return e.Wait(ctx, "it") }
	reads := func(ctx context.Context, e *Engine) (engine.State, error) {
		_, err := e.Output(ctx, "it", time.Time{}, engine.Bound{Line: 1, Bytes: 1}, func([]byte) {})
		return engine.State{}, err
	}
	for name, c := range map[string]struct {
		call  func(context.Context, *Engine) (engine.State, error)
		says  any
		state container.State
		want  engine.State
		away  bool
	}{
		"Wait, and it ended":                 {waits, container.WaitResponse{}, over, engine.State{Code: 3, Started: at(t, began), Ended: at(t, ended)}, false},
		"Wait, and it runs":                  {waits, container.WaitResponse{}, runs, engine.State{}, true},
		"Wait, and Docker says nothing":      {waits, http.NoBody, runs, engine.State{}, true},
		"Output, and it ended":               {reads, http.NoBody, over, engine.State{}, false},
		"Output, and it runs":                {reads, http.NoBody, runs, engine.State{}, true},
		"Output, and it has not started yet": {reads, http.NoBody, created, engine.State{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := withOne(t, engine.PartCapsule, c.state)
			s.says = c.says
			got, err := c.call(t.Context(), engineOf(t, s.answer))
			if fails := c.away || c.state == created; got != c.want || (err != nil) != fails || errors.Is(err, engine.ErrUnavailable) != c.away {
				t.Errorf("got %+v, %v; want %+v, and Docker away: %v", got, err, c.want, c.away)
			}
		})
	}
}

// TestAQuietContainerIsLeftWhenAContextEnds, though Docker says no more of it.
func TestAQuietContainerIsLeftWhenAContextEnds(t *testing.T) {
	calls := steps()
	for _, name := range []string{"Wait", "Output"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				quiet, w := io.Pipe()
				s := withOne(t, engine.PartCapsule, runs)
				s.says = quiet
				e := s.wired(t)
				leaves(t, func() { w.Close() }, func(ctx context.Context) error { return calls[name].call(ctx, e) })
			})
		})
	}
}

// TestAWaitIsAlsoForOneThatEnded: Docker can wait for the next end too, and of
// that container none comes.
func TestAWaitIsAlsoForOneThatEnded(t *testing.T) {
	s := withOne(t, engine.PartCapsule, over)
	s.says = container.WaitResponse{}
	_, err := engineOf(t, s.answer).Wait(t.Context(), "it")
	if want := []string{"POST containers/it/wait?condition=not-running"}; err != nil || !slices.Equal(s.changes, want) {
		t.Errorf("got %v, by %q; want %q", err, s.changes, want)
	}
}

// TestAContainerIsStoppedByWhatItWasMadeWith: the request names no signal and no
// time of its own.
func TestAContainerIsStoppedByWhatItWasMadeWith(t *testing.T) {
	s := withOne(t, engine.PartCapsule, runs)
	if err := engineOf(t, s.answer).Stop(t.Context(), "it"); err != nil || !slices.Equal(s.changes, []string{"POST containers/it/stop"}) {
		t.Errorf("got %v, by %q", err, s.changes)
	}
}

// TestHowAContainerIsIsNoNameThatIsTaken: Docker has one answer for both.
func TestHowAContainerIsIsNoNameThatIsTaken(t *testing.T) {
	bound := engine.Bound{Line: 1, Bytes: 1}
	for name, c := range map[string]struct {
		state container.State
		call  func(context.Context, *Engine) error
	}{
		"Copy":  {created, func(ctx context.Context, e *Engine) error { return e.Copy(ctx, "it", strings.NewReader("a tar")) }},
		"Start": {created, func(ctx context.Context, e *Engine) error { return e.Start(ctx, "it") }},
		"Wait":  {runs, func(ctx context.Context, e *Engine) error { _, err := e.Wait(ctx, "it"); return err }},
		"Stop":  {runs, func(ctx context.Context, e *Engine) error { return e.Stop(ctx, "it") }},
		"Input": {runs, func(ctx context.Context, e *Engine) error { return e.Input(ctx, "it", "a line") }},
		"Output": {runs, func(ctx context.Context, e *Engine) error {
			_, err := e.Output(ctx, "it", time.Time{}, bound, func([]byte) {})
			return err
		}},
		"Run": {runs, func(ctx context.Context, e *Engine) error {
			_, _, _, err := e.Run(ctx, "it", []string{"/rules"}, nil, 1)
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := withOne(t, engine.PartGateway, c.state)
			s.refuses = func(r *http.Request) int {
				if strings.HasSuffix(r.URL.Path, "/it/json") {
					return 0
				}
				return http.StatusConflict
			}
			if err := c.call(t.Context(), s.wired(t)); err == nil || errors.Is(err, engine.ErrAlreadyExists) || !strings.Contains(err.Error(), "it says no") {
				t.Errorf("got %v", err)
			}
		})
	}
}
