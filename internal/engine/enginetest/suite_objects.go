// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

func makesOneUplink(t *testing.T, h Host) {
	type answer struct {
		engine.Network
		error
	}
	both := make(chan answer)
	for range 2 {
		go func() {
			network, err := h.Engine.Uplink(t.Context(), h.Instance)
			both <- answer{network, err}
		}()
	}
	one, two := <-both, <-both
	if one.error != nil || two.error != nil || one.ID == "" || one != two {
		t.Fatalf("two who asked at once were given %+v and %+v", one, two)
	}
	if all := h.owned(t, h.Instance, engine.KindNetwork); len(all) != 1 || all[0].Owner.Part != engine.PartUplink || all[0].Range != one.Range {
		t.Errorf("the networks are %+v, and the uplink has %s", all, one.Range)
	}
	for _, instance := range []string{"", engine.AnyInstance} {
		if got, err := h.Engine.Uplink(t.Context(), instance); err == nil {
			t.Errorf("whoever asked for the uplink of %q was given %+v", instance, got)
		}
	}
	if ranges := h.ranges(t); !slices.Contains(ranges, one.Range) {
		t.Errorf("the ranges %v have not the one of the uplink, %s", ranges, one.Range)
	}
}

func (h Host) ranges(t *testing.T) []netip.Prefix {
	t.Helper()
	all, err := h.Engine.Ranges(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func opensAJobNetwork(t *testing.T, h Host) {
	uplink, err := h.Engine.Uplink(t.Context(), h.Instance)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Engine.OpenJobNetwork(t.Context(), uplink, h.proof("impostor", "waits")); err == nil {
		t.Error("a container that is no gateway was made one")
	}
	if _, err := h.Engine.OpenJobNetwork(t.Context(), engine.Network{ID: "nothing"}, h.gateway("lost")); err == nil {
		t.Error("a gateway was given an uplink that is not there")
	}
	stray := h.gateway("lost")
	stray.Owner.Instance += "-other"
	if _, err := h.Engine.OpenJobNetwork(t.Context(), uplink, stray); !errors.Is(err, engine.ErrForeignResource) {
		t.Errorf("a gateway of another instance was to leave by this uplink, and that gave %v", err)
	}
	gateway := h.gateway("runner")
	gateway.Program, gateway.Input = []string{GuestPath, "repeats"}, true
	job, err := h.Engine.OpenJobNetwork(t.Context(), uplink, gateway)
	if err != nil {
		t.Fatal(err)
	}
	if !job.Range.Contains(job.Address) || uplink.Range.Overlaps(job.Range) || !slices.Contains(h.ranges(t), job.Range) {
		t.Errorf("the gateway is at %s of %s, beside the uplink %s", job.Address, job.Range, uplink.Range)
	}
	if state, err := h.Engine.State(t.Context(), job.Gateway); err != nil || !state.Running {
		t.Errorf("the gateway is %+v, %v", state, err)
	}
	want := engine.Owner{Instance: h.Instance, Part: engine.PartNetwork, Runner: "runner"}
	// Whoever comes after a restart has nothing but this list.
	if all := h.owned(t, h.Instance, engine.KindNetwork); !slices.ContainsFunc(all, func(o engine.Object) bool {
		return o.ID == job.ID && o.Owner == want && o.Range == job.Range
	}) {
		t.Errorf("among the networks %+v is not that of the job, %s", all, job.Range)
	}
	// The one that was lost may have left a network too, which nothing keeps.
	both := slices.DeleteFunc(h.owned(t, h.Instance, engine.KindNetwork), func(o engine.Object) bool { return o.ID != uplink.ID && o.ID != job.ID })
	for _, o := range both {
		if err := h.Engine.Remove(t.Context(), o); err == nil {
			t.Errorf("the network %q was removed under its gateway", o.Name)
		}
	}
	if err := h.Engine.Input(t.Context(), job.Gateway, "a policy"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, job.Gateway)
	if said := h.said(t, job.Gateway, time.Time{}); !slices.Equal(said, []string{ready, "a policy"}) {
		t.Errorf("the gateway was given %q", said)
	}
	for _, o := range both { // what does not run is on none
		if err := h.Engine.Remove(t.Context(), o); err != nil {
			t.Error(err)
		}
	}
}

func putsEachOnItsOwn(t *testing.T, h Host) {
	uplink, err := h.Engine.Uplink(t.Context(), h.Instance)
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.Engine.OpenJobNetwork(t.Context(), uplink, h.gateway("runner"))
	if err != nil {
		t.Fatal(err)
	}
	capsule := h.proof("capsule", "says")
	capsule.Owner.Part, capsule.Owner.Runner, capsule.Network = engine.PartCapsule, "runner", job.ID
	capsule.Rights, capsule.Wall = engine.RightsJob, engine.WallNone
	proof, open := h.proof("proof", "says"), h.proof("open", "says")
	proof.Owner.Runner, proof.Network, open.Network = "runner", job.ID, uplink.ID
	for _, c := range []engine.Container{capsule, proof, open} {
		if state := h.wait(t, h.start(t, c)); state.Code != spoken {
			t.Errorf("on its own network %q ended with %+v", c.Name, state)
		}
	}
	for whose, change := range map[string]func(*engine.Container){
		"beside its gateway, on the uplink":  func(c *engine.Container) { c.Network = uplink.ID },
		"on that of another instance":        func(c *engine.Container) { c.Owner.Instance += "-other" },
		"on that of another runner":          func(c *engine.Container) { c.Owner.Runner = "another" },
		"on that of a job, and of no runner": func(c *engine.Container) { c.Owner.Part, c.Owner.Runner = engine.PartProof, "" },
	} {
		one := capsule
		one.Name += "-stray"
		change(&one)
		if _, err := h.Engine.Create(t.Context(), one); !errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("a container was to be made %s, and that gave %v", whose, err)
		}
	}
}

func tellsEachRange(t *testing.T, h Host) {
	before := h.ranges(t)
	h.Place(engine.KindNetwork, h.Instance+"-strange", map[string]string{"maintainer": "somebody"})
	if after := h.ranges(t); !slices.ContainsFunc(after, func(p netip.Prefix) bool { return !slices.Contains(before, p) }) {
		t.Errorf("with a network of somebody else the ranges are %v, and before they were %v", after, before)
	}
}

func tellsOfNetworks(t *testing.T, h Host) {
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	news, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- h.Engine.Changes(ctx, func() {
			select {
			case news <- struct{}{}:
			case <-ctx.Done():
			}
		})
	}()
	told := func(limit time.Duration) bool {
		t.Helper()
		select {
		case <-news:
			return true
		case err := <-ended:
			t.Fatalf("the news ended with %v", err)
		case <-time.After(limit):
		}
		return false
	}
	open := func() {
		t.Helper()
		if _, err := h.Engine.Uplink(t.Context(), h.Instance); err != nil {
			t.Fatal(err)
		}
	}
	// Nobody says when the engine begins to listen.
	open()
	for tries := 0; !told(time.Second); tries++ {
		if tries == 10 {
			t.Fatal("nobody told of a network")
		}
		h.clean(t)
		open()
	}
	for told(time.Second) { // what is left of that
	}
	h.clean(t)
	if !told(10 * time.Second) {
		t.Error("nobody told of a network that went")
	}
	open()
	if !told(10 * time.Second) {
		t.Error("nobody told of a network that came")
	}
	leave()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the news ended with %v", err)
	}
}

func keepsAVolume(t *testing.T, h Host) {
	name, owner := h.Instance+"-cache", engine.Owner{Instance: h.Instance, Part: engine.PartCache}
	for range 2 {
		if err := h.Engine.MakeVolume(t.Context(), name, owner); err != nil {
			t.Fatal(err)
		}
	}
	other := owner
	other.Instance += "-other"
	if err := h.Engine.MakeVolume(t.Context(), name, other); !errors.Is(err, engine.ErrForeignResource) {
		t.Errorf("the volume of another instance gave %v", err)
	}
	for _, instance := range []string{"", engine.AnyInstance} {
		if err := h.Engine.MakeVolume(t.Context(), name+"-lost", engine.Owner{Instance: instance, Part: engine.PartCache}); err == nil {
			t.Errorf("a volume of the instance %q was made", instance)
		}
	}
	if err := h.Engine.MakeVolume(t.Context(), "", owner); err == nil {
		t.Error("a volume with no name was made, and nobody knows which")
	}
	c := h.proof("user", "says")
	c.Volumes = map[string]string{"/cache": name}
	h.wait(t, h.start(t, c))
	volumes := h.owned(t, h.Instance, engine.KindVolume)
	if len(volumes) != 1 || volumes[0].Name != name || volumes[0].ID != name || volumes[0].Owner != owner {
		t.Fatalf("the volumes are %+v", volumes)
	}
	if err := h.Engine.Remove(t.Context(), volumes[0]); err == nil {
		t.Error("the volume was removed under its container")
	}
	for _, o := range h.owned(t, h.Instance, engine.KindContainer) {
		if err := h.Engine.Remove(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	if volumes := h.owned(t, h.Instance, engine.KindVolume); len(volumes) != 1 {
		t.Errorf("without its container the volumes are %+v", volumes)
	}
}

func removesItsWork(t *testing.T, h Host) {
	c := h.proof("worker", "waits")
	c.Owner.Runner, c.Volumes = "runner", map[string]string{"/work": ""}
	h.start(t, c)
	want := engine.Owner{Instance: h.Instance, Part: engine.PartWork, Runner: "runner"}
	volumes := h.owned(t, h.Instance, engine.KindVolume)
	if len(volumes) != 1 || volumes[0].Owner != want {
		t.Fatalf("the volumes are %+v", volumes)
	}
	if err := h.Engine.Remove(t.Context(), volumes[0]); err == nil {
		t.Error("the volume was removed under its container")
	}
	for _, o := range h.owned(t, h.Instance, engine.KindContainer) {
		if err := h.Engine.Remove(t.Context(), o); err != nil { // while it runs
			t.Fatal(err)
		}
	}
	if left := append(h.owned(t, h.Instance, engine.KindContainer), h.owned(t, h.Instance, engine.KindVolume)...); len(left) > 0 {
		t.Errorf("there is still %+v", left)
	}
}

func listsWhatIsOwned(t *testing.T, h Host) {
	old, strange := h.Instance+"-old", h.Instance+"-strange"
	labels := engine.Owner{Instance: h.Instance}.Labels() // and no part
	labels["maintainer"] = "somebody"
	h.Place(engine.KindVolume, old, labels)
	h.Place(engine.KindVolume, strange, map[string]string{"maintainer": "somebody"})
	h.start(t, h.proof("waiter", "waits"))
	for _, instance := range []string{h.Instance, engine.AnyInstance} {
		volumes := h.owned(t, instance, engine.KindVolume)
		found := slices.IndexFunc(volumes, func(o engine.Object) bool { return o.Name == old })
		if found < 0 {
			t.Fatalf("of the instance %q the one with no part is not in %+v", instance, volumes)
		}
		if !maps.Equal(volumes[found].Labels, labels) {
			t.Errorf("of its labels %v it tells %v", labels, volumes[found].Labels)
		}
		clear(volumes[found].Labels) // an answer is of whoever asked
		if slices.ContainsFunc(volumes, func(o engine.Object) bool { return o.Name == strange }) {
			t.Errorf("of the instance %q there is a volume that nobody marked", instance)
		}
		if err := h.Engine.Remove(t.Context(), volumes[found]); !errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("to remove what has no part gave %v", err)
		}
		if all := h.owned(t, instance, engine.KindContainer); !slices.ContainsFunc(all, func(o engine.Object) bool {
			return o.Name == h.Instance+"-waiter" && o.Owner.Part == engine.PartProof && o.State.Running && !o.Made.IsZero()
		}) {
			t.Errorf("of the instance %q the container is not in %+v", instance, all)
		}
	}
	if all := h.owned(t, h.Instance+"-other", engine.KindContainer); len(all) > 0 {
		t.Errorf("another instance has %+v", all)
	}
	if all, err := h.Engine.Owned(t.Context(), ""); err == nil {
		t.Errorf("nobody said whose he asks, and was given %+v", all)
	}
}

func leavesAnotherOwners(t *testing.T, h Host) {
	h.start(t, h.proof("waiter", "waits"))
	all := h.owned(t, h.Instance, engine.KindContainer)
	if len(all) != 1 {
		t.Fatalf("the containers are %+v", all)
	}
	ours := all[0]
	claimed := ours
	claimed.Owner.Runner = "another"
	if err := h.Engine.Remove(t.Context(), claimed); !errors.Is(err, engine.ErrForeignResource) {
		t.Errorf("the container of another runner gave %v", err)
	}
	if state, err := h.Engine.State(t.Context(), ours.ID); err != nil || !state.Running {
		t.Errorf("it is %+v, %v", state, err)
	}
	for range 2 { // the second time it is there no more
		if err := h.Engine.Remove(t.Context(), ours); err != nil {
			t.Error(err)
		}
	}
}

func pullsWhatWasNamed(t *testing.T, h Host) {
	ctx, e := t.Context(), h.Engine
	have, err := e.Image(ctx, h.Image)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RemoveImage(ctx, have.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Image(ctx, h.Image); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("an image that was removed gave %v", err)
	}
	for range 2 { // what is there already is no error
		if got, err := e.Pull(ctx, h.Image, h.Architecture, nil); err != nil || got.ID != have.ID || got.Architecture != h.Architecture {
			t.Errorf("Pull gave %+v, %v, want the image %s", got, err, have.ID)
		}
	}
	if _, err := e.Image(ctx, h.Image); err != nil {
		t.Errorf("an image that was pulled gave %v", err)
	}
	if digest, err := e.Digest(ctx, h.Tag, nil); err != nil || digest != have.Digest {
		t.Errorf("the tag has the digest %q, %v, want %q", digest, err, have.Digest)
	}
	if _, err := e.Pull(ctx, h.Tag, h.Architecture, nil); err == nil {
		t.Error("a tag was pulled")
	}
	if _, err := e.Pull(ctx, h.Image, "s390x", nil); err == nil {
		t.Error("an image for another architecture was pulled")
	}
	elsewhere := &engine.Login{Registry: "elsewhere.invalid", User: secret.Hide("somebody"), Password: secret.Hide("of no use")}
	if _, err := e.Pull(ctx, h.Image, h.Architecture, elsewhere); err == nil {
		t.Error("the login of one registry was used for another")
	}
	if _, err := e.Digest(ctx, h.Tag, elsewhere); err == nil {
		t.Error("the login of one registry was used to ask another")
	}
}

func keepsAUsedImage(t *testing.T, h Host) {
	c := h.proof("speaker", "says")
	c.Image = h.Untagged
	h.wait(t, h.start(t, c))
	if err := h.Engine.RemoveImage(t.Context(), h.Untagged); err == nil {
		t.Error("the image of a container was removed")
	}
	all, err := h.Engine.Images(t.Context())
	if err != nil || !slices.ContainsFunc(all, func(i engine.Image) bool { return i.ID == h.Untagged && i.Digest == "" }) {
		t.Errorf("the images are %+v, %v", all, err)
	}
}
