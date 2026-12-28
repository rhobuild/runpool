// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	tag     = "registry.test/guest:1"
	private = "private.test/guest:1"
	arch    = "amd64"
)

var guest = map[string]Program{GuestPath: Guest}

// bubble runs a test beside an engine that has the guest.
func bubble(t *testing.T, machine engine.Facts, body func(t *testing.T, e *Engine, h Host)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		e := New(t, machine)
		h := Host{
			Engine: e, Instance: "suite", Tag: tag, Private: private, Architecture: arch,
			Image:    e.Publish(tag, engine.Image{Architecture: arch, Names: []string{tag}}, guest, nil),
			Untagged: e.Add(engine.Image{Architecture: arch}, guest),
			Place:    e.Place,
			Lost:     func(*testing.T) (engine.Engine, func() func()) { return e, func() func() { return e.Down(true) } },
		}
		e.Publish(private, engine.Image{Architecture: arch}, guest, &engine.Login{
			Registry: "private.test", User: secret.Hide(PrivateUser), Password: secret.Hide(PrivatePassword),
		})
		if _, err := e.Pull(t.Context(), h.Image, arch, nil); err != nil {
			t.Fatal(err)
		}
		body(t, e, h)
	})
}

func TestTheFakeKeepsThePort(t *testing.T) {
	Suite(t, func(t *testing.T, judge func(*testing.T, Host)) {
		bubble(t, Machine(), func(t *testing.T, _ *Engine, h Host) { judge(t, h) })
	})
}

func TestTheFakeHasRegistries(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		ctx := t.Context()
		first, err := e.Digest(ctx, tag, nil)
		if err != nil {
			t.Fatal(err)
		}
		if have, err := e.Image(ctx, h.Image); err != nil || len(have.Names) > 0 {
			t.Errorf("an image that was pulled by its digest has the tags %q, %v", have.Names, err)
		}
		login := &engine.Login{Registry: "registry.test", User: secret.Hide("somebody"), Password: secret.Hide("a word of this test")}
		second := e.Publish(tag, engine.Image{Architecture: arch}, guest, login)
		if _, err := e.Digest(ctx, tag, nil); err == nil {
			t.Error("a registry with a login answered with none")
		}
		for what, wrong := range map[string]*engine.Login{
			"user":     {Registry: login.Registry, User: secret.Hide("nobody"), Password: login.Password},
			"password": {Registry: login.Registry, User: login.User, Password: secret.Hide("another word")},
		} {
			if _, err := e.Pull(ctx, second, arch, wrong); err == nil {
				t.Errorf("a registry took a wrong %s", what)
			}
		}
		if moved, err := e.Digest(ctx, tag, login); err != nil || moved == first {
			t.Errorf("the tag has %s, %v, and before it had %s", moved, err, first)
		}
		e.Retag(tag, h.Image)
		if back, err := e.Digest(ctx, tag, nil); err != nil || back != first {
			t.Errorf("a tag that went back has %s, %v, want %s", back, err, first)
		}
		if err := e.RemoveImage(ctx, h.Image); err != nil {
			t.Fatal(err)
		}
		for range 2 { // the tag left it, and its digest did not
			if _, err := e.Pull(ctx, h.Image, arch, nil); err != nil {
				t.Error(err)
			}
		}
		if all, err := e.Images(ctx); err != nil || len(all) != 2 {
			t.Errorf("the images are %+v, %v", all, err)
		}
		id := e.Add(engine.Image{Names: []string{"runpool:dev"}}, guest)
		if got, err := e.Image(ctx, "runpool:dev"); err != nil || got.ID != id {
			t.Errorf("a tag of this machine gave %+v, %v", got, err)
		}
	})
}

func TestTheFakeTellsATestWhatWasAsked(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		h.start(t, h.proof("one", "waits"))
		h.clean(t)
		h.start(t, h.proof("two", "waits"))
		h.Place(engine.KindVolume, "strange", nil)
		var made, left []string
		for _, c := range e.Made() {
			made = append(made, c.Name)
		}
		for _, o := range e.Left() {
			left = append(left, o.Name)
		}
		if !slices.Equal(made, []string{"suite-one", "suite-two"}) || !slices.Equal(left, []string{"suite-two", "strange"}) {
			t.Errorf("it made %q, and there is %q", made, left)
		}
		if create, all := e.Calls(Create), e.Calls(Everything); create != 2 || all <= create {
			t.Errorf("Create was asked %d times, and there were %d calls", create, all)
		}
	})
}

func TestTheFakeGivesNobodysNetworkForAnUplink(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		h.Place(engine.KindNetwork, "runpool-"+h.Instance+"-uplink", map[string]string{"maintainer": "somebody"})
		if got, err := e.Uplink(t.Context(), h.Instance); !errors.Is(err, engine.ErrForeignResource) || errors.Is(err, engine.ErrAlreadyExists) {
			t.Errorf("with its name on the network of somebody else it gave %+v, %v", got, err)
		}
	})
}

// TestTheFakeListsANetworkThatIsBeingRemoved, whose range is nobody's by then.
func TestTheFakeListsANetworkThatIsBeingRemoved(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
		uplink, err := e.Uplink(t.Context(), h.Instance)
		if err != nil {
			t.Fatal(err)
		}
		e.LoseRange(uplink.ID)
		all := h.owned(t, h.Instance, engine.KindNetwork)
		if ranges := h.ranges(t); len(ranges) > 0 || len(all) != 1 || all[0].ID != uplink.ID || all[0].Range.IsValid() {
			t.Fatalf("the networks are %+v, and the ranges %s", all, ranges)
		}
		if got, err := e.Uplink(t.Context(), h.Instance); err == nil || errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("it is ours and no good one, and that gave %+v, %v", got, err)
		}
		if err := e.Remove(t.Context(), all[0]); err != nil {
			t.Error(err)
		}
	})
}

func TestTheFakeTellsEachChange(t *testing.T) {
	bubble(t, Machine(), func(t *testing.T, e *Engine, _ Host) {
		ctx, leave := context.WithCancel(t.Context())
		told, ended := 0, make(chan error, 1)
		go func() { ended <- e.Changes(ctx, func() { told++ }) }()
		synctest.Wait()
		e.Place(engine.KindNetwork, "one", nil)
		e.Place(engine.KindNetwork, "two", nil)
		if synctest.Wait(); told != 2 {
			t.Errorf("of two networks at once it told %d times", told)
		}
		leave()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("the news ended with %v", err)
		}
	})
}

func TestTheFakeEndsAProgramWithItsContainer(t *testing.T) {
	for name, end := range map[string]func(ctx context.Context, e *Engine, o engine.Object) error{
		"stopped": func(ctx context.Context, e *Engine, o engine.Object) error { return e.Stop(ctx, o.ID) },
		"removed": func(ctx context.Context, e *Engine, o engine.Object) error { return e.Remove(ctx, o) },
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
				ended := false
				c := h.proof("stubborn")
				c.Image = e.Add(engine.Image{}, map[string]Program{GuestPath: func(ctx context.Context, _ Process) int {
					<-ctx.Done()
					ended = true
					return 0
				}})
				id := h.start(t, c)
				if err := end(t.Context(), e, h.owned(t, h.Instance, engine.KindContainer)[0]); err != nil {
					t.Fatal(err)
				}
				if synctest.Wait(); !ended {
					t.Error("its program goes on")
				}
				if err := e.Start(t.Context(), id); err == nil {
					t.Error("a container that ended started again")
				}
			})
		})
	}
}

func TestTheFakeIsTheMachineThatItIsGiven(t *testing.T) {
	machine := Machine()
	machine.Walls = nil
	bubble(t, machine, func(t *testing.T, e *Engine, h Host) {
		if facts, err := e.Facts(t.Context()); err != nil || facts.ID != machine.ID || len(facts.Walls) != 0 {
			t.Errorf("it says %+v, %v", facts, err)
		}
		c := h.proof("job", "waits")
		c.Rights, c.Wall = engine.RightsJob, engine.WallNone
		if _, err := e.Create(t.Context(), c); err == nil {
			t.Error("a job was made with a wall that the machine has not")
		}
		c = h.proof("large", "waits")
		c.Limits.Processors = machine.Processors + 1
		if _, err := e.Create(t.Context(), c); err == nil {
			t.Error("a container was made with more processors than the machine has")
		}
		if _, err := e.Self(t.Context()); err == nil {
			t.Error("a program that is in no container was found in one")
		}
		e.Inside(engine.Self{Container: "controller", Returns: true})
		if self, err := e.Self(t.Context()); err != nil || self.Container != "controller" || !self.Returns {
			t.Errorf("it is in %+v, %v", self, err)
		}
	})
}
