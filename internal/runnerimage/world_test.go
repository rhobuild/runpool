// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

const (
	java    = "registry.test/ci-java:21"
	node    = "other.test/ci-node:24"
	version = "2.339.1"
	arch    = "arm64"

	day = 24 * time.Hour // for which an image that failed is left
)

// world is a machine with its store and its engine, and the registries that this one asks.
type world struct {
	*testing.T
	engine *enginetest.Engine
	book   *book
	parts  Parts
	keeper *Keeper
	stop   func() // the controller, whatever it does
	kill   func() // is stop that waits for nothing
	dead   atomic.Bool

	mu     sync.Mutex
	log    bytes.Buffer
	names  map[string]string // what a test calls each digest
	checks []string          // those that began: which image, and for which profile
	given  []Image           // to each of them
	logins []string          // that were asked for: the credential and the registry
	passes []error
	low    bool
	// before is called ahead of each call to the engine, and gives an error in its place.
	before func(ctx context.Context, call enginetest.Call, name string) error
	// named has the tags that somebody gave on this machine to an image, by its name.
	named sync.Map
	// foreign has the names by which the machine has an image for another architecture.
	foreign sync.Map
	// takes does each step that changes something: a call to the engine, a check, or a change of
	// the book.
	takes func(ctx context.Context, step func(ctx context.Context) error) error
	// check is what the runner of an image says, begun as a profile, by what the test calls it.
	check func(ctx context.Context, profile, image string) (string, error)
}

func play(t *testing.T, body func(w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &world{T: t, engine: enginetest.New(t, enginetest.Machine()), book: &book{Store: statetest.New(t)}, names: map[string]string{},
			before: func(context.Context, enginetest.Call, string) error { return nil },
			takes:  func(ctx context.Context, step func(ctx context.Context) error) error { return step(ctx) },
			check:  func(context.Context, string, string) (string, error) { return version, nil }}
		w.book.w = w
		w.parts = Parts{
			Architecture: arch, Engine: asked{w}, Book: w.book, Login: w.login, Check: w.checked,
			Heard: func(credential string, err error) error { return err },
			May:   func() bool { w.mu.Lock(); defer w.mu.Unlock(); return !w.low },
			Passed: func(err error) {
				w.mu.Lock()
				defer w.mu.Unlock()
				w.passes = append(w.passes, err)
			},
			Log: slog.New(slog.NewTextHandler(w, nil)),
		}
		defer func() {
			if w.stop != nil {
				w.stop()
			}
		}()
		body(w)
	})
}

func (w *world) Write(line []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.log.Write(line)
}

func (w *world) logged(what string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Count(w.log.String(), what)
}

// asked is the engine as the keeper reaches it.
type asked struct{ w *world }

// step does one that a test may refuse, hold up or cut.
func (a asked) step(ctx context.Context, call enginetest.Call, name string, do func(ctx context.Context) error) error {
	if err := a.w.ahead(ctx, call, name); err != nil {
		return err
	}
	return a.w.take(ctx, do)
}

func (a asked) Digest(ctx context.Context, tag string, login *engine.Login) (digest string, err error) {
	err = a.step(ctx, enginetest.Digest, tag, func(ctx context.Context) error {
		digest, err = a.w.engine.Digest(ctx, tag, login)
		return err
	})
	return digest, err
}

func (a asked) Image(ctx context.Context, name string) (engine.Image, error) {
	if err := a.w.ahead(ctx, enginetest.Image, name); err != nil {
		return engine.Image{}, err
	}
	found, err := a.w.engine.Image(ctx, name)
	if tags, is := a.w.named.Load(name); is {
		found.Names = tags.([]string)
	}
	if _, is := a.w.foreign.Load(name); is {
		found.Architecture = "amd64"
	}
	return found, err
}

func (a asked) Pull(ctx context.Context, name, architecture string, login *engine.Login) (found engine.Image, err error) {
	err = a.step(ctx, enginetest.Pull, name, func(ctx context.Context) error {
		found, err = a.w.engine.Pull(ctx, name, architecture, login)
		if err == nil {
			a.w.foreign.Delete(name)
		}
		return err
	})
	return found, err
}

func (a asked) RemoveImage(ctx context.Context, name string) error {
	return a.step(ctx, enginetest.RemoveImage, name, func(ctx context.Context) error { return a.w.engine.RemoveImage(ctx, name) })
}

func (w *world) lower(low bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.low = low
}

// checking changes what the checks do that begin from now on, whichever the profile is, and
// asking what comes ahead of each call to the engine.
func (w *world) checking(check func(ctx context.Context, image string) (string, error)) {
	w.checkingAs(func(ctx context.Context, _, image string) (string, error) { return check(ctx, image) })
}

func (w *world) checkingAs(check func(ctx context.Context, profile, image string) (string, error)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.check = check
}

// taking changes how each step goes from now on.
func (w *world) taking(takes func(ctx context.Context, step func(ctx context.Context) error) error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.takes = takes
}

func (w *world) take(ctx context.Context, step func(ctx context.Context) error) error {
	w.mu.Lock()
	takes := w.takes
	w.mu.Unlock()
	return takes(ctx, step)
}

func (w *world) asking(before func(ctx context.Context, call enginetest.Call, name string) error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.before = before
}

func (w *world) ahead(ctx context.Context, call enginetest.Call, name string) error {
	w.mu.Lock()
	before := w.before
	w.mu.Unlock()
	return before(ctx, call, name)
}

// passed gives what each pass said.
func (w *world) passed() []error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.passes)
}

func (w *world) login(_ context.Context, credential, registry string) (*engine.Login, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.logins = append(w.logins, credential+" for "+registry)
	return &engine.Login{Registry: registry, User: secret.Hide("user-of-" + credential), Password: secret.Hide("password-of-" + credential)}, nil
}

func (w *world) checked(ctx context.Context, profile string, of Image, found engine.Image) (says string, err error) {
	called := w.called(found.Digest)
	w.mu.Lock()
	w.checks, w.given = append(w.checks, called+" for "+profile), append(w.given, of)
	check := w.check
	w.mu.Unlock()
	if of.Digest == "" || of.Digest != found.Digest {
		w.Errorf("a check was asked of %+v, with %+v", of, found)
	}
	err = w.take(ctx, func(ctx context.Context) error {
		says, err = check(ctx, profile, called)
		return err
	})
	return says, err
}

// publish puts an image in its registry under a tag, and calls it by a word.
func (w *world) publish(tag, called string, login ...*engine.Login) (pinned string) {
	w.Helper()
	pinned = w.engine.Publish(tag, engine.Image{Architecture: arch}, nil, append(login, nil)[0])
	w.calls(pinned, called)
	return pinned
}

func (w *world) calls(pinned, called string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.names[digestOf(pinned)] = called
}

func (w *world) called(digest string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.names[digest]
}

func digestOf(pinned string) string {
	_, digest, _ := strings.Cut(pinned, "@")
	return digest
}

// serve starts a controller with some profiles. The one of before has to be stopped.
func (w *world) serve(profiles ...Profile) {
	w.parts.Profiles = profiles
	w.keeper = New(w.parts)
	ctx, cancel := context.WithCancel(w.Context())
	w.kill = cancel
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		w.keeper.Run(ctx)
	}()
	w.stop = func() {
		cancel()
		<-ended
		w.stop = nil
	}
	synctest.Wait()
}

// restart is the end of a controller at any moment, and the start of the next one, which has what
// the file says by then.
func (w *world) restart(profiles ...Profile) {
	w.Helper()
	w.stop()
	w.book.Store = w.book.Restart()
	w.serve(profiles...)
}

func (w *world) wait(long time.Duration) {
	time.Sleep(long) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
	synctest.Wait()
}

// has compares the rows with what a test expects: what it calls each image, its state and its code.
func (w *world) has(want ...string) {
	w.Helper()
	rows, err := w.book.Images(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s", w.called(r.Digest), r.State, r.Code)))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.Errorf("the book has %q, want %q", got, want)
	}
}

// gives compares the image of a profile with what a test expects, or with none.
func (w *world) gives(profile, want string) {
	w.Helper()
	got := ""
	if image, is := w.keeper.Of(profile); is {
		got = w.called(image.Digest)
	}
	if got != want {
		w.Errorf("%s has the image %q, want %q", profile, got, want)
	}
	if why := w.keeper.Missing(profile); got != "" && why != (ErrorInfo{}) {
		w.Errorf("%s has an image, and it says that it has none for %+v", profile, why)
	}
}

func (w *world) checkedWere(want ...string) {
	w.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.checks, want) {
		w.Errorf("the checks were %q, want %q", w.checks, want)
	}
}

func (w *world) checkedTimes(what string) (times int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, one := range w.checks {
		if one == what {
			times++
		}
	}
	return times
}

// machine compares the images that the machine has with what a test expects.
func (w *world) machine(want ...string) {
	w.Helper()
	all, err := w.engine.Images(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	var got []string
	for _, i := range all {
		got = append(got, w.called(i.Digest))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.Errorf("the machine has the images %q, want %q", got, want)
	}
}

func (w *world) prune(pinned string) {
	w.Helper()
	if err := w.engine.RemoveImage(w.Context(), pinned); err != nil {
		w.Fatal(err)
	}
}

func (w *world) must(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

// slow holds up each call of a kind.
func slow(call enginetest.Call, long time.Duration) func(context.Context, enginetest.Call, string) error {
	return func(ctx context.Context, asked enginetest.Call, _ string) error {
		if asked != call {
			return nil
		}
		return after(ctx, long)
	}
}

// after waits, or gives why the context ended first.
func after(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}
