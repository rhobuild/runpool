// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// engineOf speaks the version of the API that the floor has.
func engineOf(t *testing.T, d daemon) *Engine {
	t.Helper()
	return &Engine{cli: speaking(t, d, "1.57")}
}

// said is an answer with an error, as Docker writes one.
func said(status int, text string) (int, any, error) {
	return status, map[string]any{"message": text}, nil
}

// TestADockerThatIsOfNoUseIsToldFromOneThatIsNotThere, since one is started and
// the other is updated.
func TestADockerThatIsOfNoUseIsToldFromOneThatIsNotThere(t *testing.T) {
	speaks := func(version string) (host string) {
		of := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", version) }))
		t.Cleanup(of.Close)
		return strings.Replace(of.URL, "http", "tcp", 1)
	}
	for name, c := range map[string]struct {
		host, says string // nothing when it connects
		away       bool
	}{
		"nobody is there":                 {"unix:///nowhere/docker.sock", "daemon unreachable", true},
		"it speaks an API that is old":    {speaks("1.12"), "API version is unusable", false},
		"it speaks the API of this floor": {speaks("1.57"), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(client.EnvOverrideHost, c.host)
			t.Setenv(client.EnvOverrideAPIVersion, "") // one that is set is taken with no question
			t.Setenv(client.EnvOverrideCertPath, "")
			e, err := NewEngine(t.Context())
			if err == nil {
				err = e.Close()
			}
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("got %v; want an error that says %q", err, c.says)
			}
			if errors.Is(err, engine.ErrUnavailable) != c.away {
				t.Errorf("got %v; want it to say that Docker is away: %v", err, c.away)
			}
		})
	}
}

// TestAnOlderDockerInThePlaceOfAnotherSaysWhatItIs, though it refuses the API of the one before: taken
// for one that is away, nobody would begin again with it.
func TestAnOlderDockerInThePlaceOfAnotherSaysWhatItIs(t *testing.T) {
	version, speaks := "29.11.0", "1.57"
	of := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", speaks)
		w.Header().Set("Content-Type", "application/json")
		if asked, _, is := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v"), "/"); is && asked > speaks {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"message":"client version %s is too new. Maximum supported API version is %s"}`, asked, speaks)
			return
		}
		fmt.Fprintf(w, `{"Version":%q,"Arch":"arm64","CgroupVersion":"2"}`, version)
	}))
	t.Cleanup(of.Close)
	t.Setenv(client.EnvOverrideHost, strings.Replace(of.URL, "http", "tcp", 1))
	t.Setenv(client.EnvOverrideAPIVersion, "")
	t.Setenv(client.EnvOverrideCertPath, "")
	e, err := NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for range 2 {
		if facts, err := e.Facts(t.Context()); err != nil || facts.Version != version {
			t.Errorf("got %+v, %v; want the version %s", facts, err, version)
		}
		version, speaks = "29.10.1", "1.55"
	}
}

// TestAnErrorKeepsItsMeaning, by a question to Docker alone and by one that it
// takes to a registry.
func TestAnErrorKeepsItsMeaning(t *testing.T) {
	const pinned = "registry.example/image@sha256:" + sixtyFour
	for name, c := range map[string]struct {
		answer        daemon
		here, further error // nil is an error of no kind
	}{
		"it is not there": {func(*http.Request) (int, any, error) { return said(http.StatusNotFound, "no such image") },
			engine.ErrNotFound, engine.ErrNotFound},
		"Docker is not there": {func(*http.Request) (int, any, error) { return 0, nil, syscall.ECONNREFUSED },
			engine.ErrUnavailable, engine.ErrUnavailable},
		"Docker went away in the middle": {func(*http.Request) (int, any, error) { return http.StatusOK, cut{io.ErrUnexpectedEOF}, nil },
			engine.ErrUnavailable, engine.ErrUnavailable},
		"Docker hung up in the middle": {func(*http.Request) (int, any, error) { return http.StatusOK, cut{syscall.ECONNRESET}, nil },
			engine.ErrUnavailable, engine.ErrUnavailable},
		"the name is taken": {func(*http.Request) (int, any, error) { return said(http.StatusConflict, "in use by another") },
			engine.ErrAlreadyExists, engine.ErrAlreadyExists},
		"the registry is away": {func(*http.Request) (int, any, error) { return said(http.StatusServiceUnavailable, "try later") },
			engine.ErrUnavailable, nil},
		"the registry was asked too often": {func(*http.Request) (int, any, error) { return said(http.StatusTooManyRequests, "slow down") },
			nil, engine.ErrLimited},
		"it went wrong": {func(*http.Request) (int, any, error) { return said(http.StatusInternalServerError, "no space") }, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := engineOf(t, c.answer)
			_, here := e.Image(t.Context(), pinned)
			_, further := e.Digest(t.Context(), "registry.example/image", nil)
			for asked, one := range map[string]struct{ got, want error }{"Docker": {here, c.here}, "the registry": {further, c.further}} {
				if one.got == nil {
					t.Errorf("%s: no error", asked)
				}
				for _, kind := range []error{engine.ErrNotFound, engine.ErrUnavailable, engine.ErrAlreadyExists, engine.ErrLimited} {
					if errors.Is(one.got, kind) != errors.Is(one.want, kind) {
						t.Errorf("%s: got %v; want it to be %v", asked, one.got, one.want)
					}
				}
			}
		})
	}
}

// cut is an answer that ends before its end.
type cut struct{ why error }

func (c cut) Read([]byte) (int, error) { return 0, c.why }

// TestACallEndsWithItsContext, and with the error of that context, also when an
// answer had begun, and when the context ended with a cause: that one is what the
// library of Go gives in its place.
func TestACallEndsWithItsContext(t *testing.T) {
	cache := engine.Owner{Instance: "mine", Part: engine.PartCache}
	calls := map[string]func(context.Context, *Engine) error{
		"Facts":  func(ctx context.Context, e *Engine) error { _, err := e.Facts(ctx); return err },
		"Self":   func(ctx context.Context, e *Engine) error { _, err := e.Self(ctx); return err },
		"Digest": func(ctx context.Context, e *Engine) error { _, err := e.Digest(ctx, "image:1", nil); return err },
		"Image":  func(ctx context.Context, e *Engine) error { _, err := e.Image(ctx, "image:1"); return err },
		"Pull": func(ctx context.Context, e *Engine) error {
			_, err := e.Pull(ctx, "image@sha256:"+sixtyFour, "arm64", nil)
			return err
		},
		"Images":      func(ctx context.Context, e *Engine) error { _, err := e.Images(ctx); return err },
		"RemoveImage": func(ctx context.Context, e *Engine) error { return e.RemoveImage(ctx, "sha256:"+sixtyFour) },
		"Uplink":      func(ctx context.Context, e *Engine) error { _, err := e.Uplink(ctx, "mine"); return err },
		"Ranges":      func(ctx context.Context, e *Engine) error { _, err := e.Ranges(ctx); return err },
		"Changes":     func(ctx context.Context, e *Engine) error { return e.Changes(ctx, func() {}) },
		"MakeVolume":  func(ctx context.Context, e *Engine) error { return e.MakeVolume(ctx, "lane", cache) },
		"Owned": func(ctx context.Context, e *Engine) error {
			_, err := e.Owned(ctx, engine.Owner{Instance: "mine"})
			return err
		},
		"Remove": func(ctx context.Context, e *Engine) error {
			return e.Remove(ctx, engine.Object{Kind: engine.KindVolume, ID: "lane", Owner: cache})
		},
	}
	for name, one := range steps() {
		calls[name] = one.call
	}
	for name, call := range calls {
		for moment, c := range map[string]struct {
			begun bool
			cause error
		}{
			"before the answer":                 {false, nil},
			"in the middle of it":               {true, nil},
			"before the answer, with a cause":   {false, errors.New("the time of this step is over")},
			"in the middle of it, with a cause": {true, errors.New("the time of this step is over")},
		} {
			if name == "Stop" && c.begun {
				continue // its answer is a status alone, which has no middle
			}
			t.Run(name+" "+moment, func(t *testing.T) {
				ctx, cancel := context.WithCancelCause(t.Context())
				e := engineOf(t, func(*http.Request) (int, any, error) {
					cancel(c.cause)
					if c.begun {
						return http.StatusOK, cut{context.Cause(ctx)}, nil
					}
					return 0, nil, context.Cause(ctx)
				})
				e.mounts = mounted(t, ownMount(ours, "/etc/hosts"))
				if err := call(ctx, e); !errors.Is(err, context.Canceled) || errors.Is(err, engine.ErrUnavailable) {
					t.Errorf("got %v; want the error of its context", err)
				}
			})
		}
	}
}

// TestAListThatItsContextCutsIsAnError, also when the last question before that was answered.
func TestAListThatItsContextCutsIsAnError(t *testing.T) {
	ctx, leave := context.WithCancel(t.Context())
	s, _ := everyKind(t, engine.Owner{Instance: "mine"})
	e := engineOf(t, func(r *http.Request) (int, any, error) {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		if strings.HasSuffix(r.URL.Path, "/c/json") { // the last of the containers
			defer leave()
		}
		return s.answer(r)
	})
	if got, err := e.Owned(ctx, engine.Owner{Instance: "mine"}); !errors.Is(err, context.Canceled) {
		t.Errorf("it lists %+v, %v", got, err)
	}
}
