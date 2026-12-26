// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

var ofAJob = strings.Repeat("a", 64)

// closedNetwork is one that a job of an instance has.
func closedNetwork(instance string) network.Network {
	return network.Network{
		ID: ofAJob, Name: "runpool-" + instance, Driver: "macvlan", Internal: true, EnableIPv4: true,
		Labels: engine.Owner{Instance: instance, Part: engine.PartNetwork, Runner: "runner"}.Labels(),
		IPAM:   network.IPAM{Config: subnets("10.8.0.0/24")},
	}
}

func aCapsule() engine.Container {
	return engine.Container{
		Name: "capsule", Owner: engine.Owner{Instance: "mine", Part: engine.PartCapsule, Runner: "runner"}, Image: itsImage,
		Program: []string{"/runpool/runpool-tools", "capsule"}, Network: ofAJob, Rights: engine.RightsJob, Wall: engine.WallNone, Input: true,
		Volumes: map[string]string{"/work": "", "/cache": "lane"}, Memories: []string{"/run/secrets"},
		Limits: engine.Limits{
			Processors: 2_000_000_000, Memory: 4 << 30, Swap: 1 << 30, Processes: 4096, Log: 16<<20 - 1, Stop: 90 * time.Second, Parent: "runpool7",
		},
	}
}

func aGateway() engine.Container {
	c := aProof()
	c.Name, c.Owner, c.Rights, c.ReadOnly, c.Input = "gateway", engine.Owner{Instance: "mine", Part: engine.PartGateway, Runner: "runner"}, engine.RightsGateway, true, true
	c.Settings = map[string]string{"net.ipv4.ip_forward": "1"}
	return c
}

// TestEachContainerIsAskedForWhole, by the request that Docker reads. What it does
// not say an image or the settings of a daemon would say in its place.
func TestEachContainerIsAskedForWhole(t *testing.T) {
	seconds := func(n int) *int { return &n }
	processes := func(n int64) *int64 { return &n }
	health := &container.HealthConfig{Test: []string{"NONE"}}
	log := func(size string) container.LogConfig {
		return container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": size, "max-file": "2", "compress": "false"}}
	}
	all, alone, itself := []string{"ALL"}, []string{"no-new-privileges"}, new(false) // no program of Docker before its own
	small := container.Resources{NanoCPUs: 500_000_000, Memory: 64 << 20, MemorySwap: 64 << 20, PidsLimit: processes(32)}
	for name, c := range map[string]struct {
		asks engine.Container
		want container.CreateRequest
	}{
		"a proof": {aProof(), container.CreateRequest{
			Config: &container.Config{
				Image: itsImage, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "proof"},
				Entrypoint: []string{"/runpool-tools", "prove"}, User: "0:0", WorkingDir: "/", Healthcheck: health, StopSignal: "SIGTERM", StopTimeout: seconds(3),
			},
			HostConfig: &container.HostConfig{
				NetworkMode: "none", CgroupnsMode: "private", CapDrop: all, SecurityOpt: alone, LogConfig: log("524288"), Resources: small, Init: itself,
			},
		}},
		"a gateway": {aGateway(), container.CreateRequest{
			Config: &container.Config{
				Image: itsImage, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "gateway", "io.runpool.runner": "runner"},
				Entrypoint: []string{"/runpool-tools", "prove"}, User: "0:0", WorkingDir: "/", OpenStdin: true, StdinOnce: true,
				Healthcheck: health, StopSignal: "SIGTERM", StopTimeout: seconds(3),
			},
			HostConfig: &container.HostConfig{
				NetworkMode: "none", CgroupnsMode: "private", CapDrop: all, CapAdd: []string{"CAP_NET_ADMIN"}, SecurityOpt: alone, ReadonlyRootfs: true,
				Sysctls: map[string]string{"net.ipv4.ip_forward": "1"}, LogConfig: log("524288"), Resources: small, Init: itself,
			},
		}},
		"a capsule": {aCapsule(), container.CreateRequest{
			Config: &container.Config{
				Image: itsImage, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "capsule", "io.runpool.runner": "runner"},
				Entrypoint: []string{"/runpool/runpool-tools", "capsule"}, User: "0:0", WorkingDir: "/", OpenStdin: true, StdinOnce: true,
				Healthcheck: health, StopSignal: "SIGTERM", StopTimeout: seconds(90),
			},
			HostConfig: &container.HostConfig{
				NetworkMode: container.NetworkMode(ofAJob), CgroupnsMode: "private", Privileged: true, SecurityOpt: []string{"no-new-privileges=false"},
				LogConfig: log("8388608"), Tmpfs: map[string]string{"/run/secrets": ""}, Init: itself,
				Resources: container.Resources{
					NanoCPUs: 2_000_000_000, Memory: 4 << 30, MemorySwap: 5 << 30, PidsLimit: processes(4096), CgroupParent: "runpool7.slice",
				},
				Mounts: []mount.Mount{
					{Type: mount.TypeVolume, Source: "lane", Target: "/cache"},
					{Type: mount.TypeVolume, Target: "/work", VolumeOptions: &mount.VolumeOptions{
						Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "work", "io.runpool.runner": "runner"},
					}},
				},
			},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &stock{t: t, networks: []network.Network{closedNetwork("mine")}, volumes: []volume.Volume{{Name: "lane"}}, driver: "systemd"}
			id, err := engineOf(t, s.answer).Create(t.Context(), c.asks)
			if err != nil || len(s.asked) != 1 || id != "container-1" || s.containers[0].Name != "/"+c.asks.Name {
				t.Fatalf("it made %q, %v, by %q", id, err, s.changes)
			}
			// As text, since what a request leaves out has more than one form in Go.
			got, _ := json.MarshalIndent(s.asked[0], "", " ")
			want, _ := json.MarshalIndent(c.want, "", " ")
			if string(got) != string(want) {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// TestNoContainerIsMadeOnWhatIsNotItsOwn, nor with less than it asks. The first
// ones ask Docker for nothing: it would make what is not there, or take it.
func TestNoContainerIsMadeOnWhatIsNotItsOwn(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*engine.Container, *stock)
		want   error // nil is one of no kind
		says   string
		asked  int
	}{
		"Check refuses it": {func(c *engine.Container, _ *stock) { c.Limits.Processes = 0 }, nil, "no limit of processes", 0},
		"its network is the way out": {func(_ *engine.Container, s *stock) {
			s.networks[0].Labels = engine.Owner{Instance: "mine", Part: engine.PartUplink}.Labels()
		}, engine.ErrForeignResource, "Part:uplink", 0},
		"its network is of another instance": {func(_ *engine.Container, s *stock) {
			s.networks[0].Labels = closedNetwork("other").Labels
		}, engine.ErrForeignResource, "Instance:other", 0},
		"its network is of another runner":     {func(c *engine.Container, _ *stock) { c.Owner.Runner = "another" }, engine.ErrForeignResource, "Runner:runner", 0},
		"it is a proof of no runner":           {func(c *engine.Container, _ *stock) { c.Owner = aProof().Owner }, engine.ErrForeignResource, "Runner:runner", 0},
		"its network is of a stranger":         {func(_ *engine.Container, s *stock) { s.networks[0].Labels = nil }, engine.ErrForeignResource, "runpool-mine", 0},
		"its network is not there":             {func(_ *engine.Container, s *stock) { s.networks = nil }, engine.ErrNotFound, "network", 0},
		"its volume is not there":              {func(_ *engine.Container, s *stock) { s.volumes = nil }, engine.ErrNotFound, "lane", 0},
		"nobody knows how to write its parent": {func(_ *engine.Container, s *stock) { s.driver = "none" }, nil, `"none"`, 0},
		"its name is taken": {func(c *engine.Container, s *stock) {
			s.containers = []container.InspectResponse{{Name: "/" + c.Name}}
		}, engine.ErrAlreadyExists, "name", 1},
		"the kernel has no such limit": {func(_ *engine.Container, s *stock) { s.warns = []string{"PIDs limit discarded."} }, nil, "PIDs limit discarded.", 1},
	} {
		t.Run(name, func(t *testing.T) {
			asks := aCapsule()
			s := &stock{t: t, networks: []network.Network{closedNetwork("mine")}, volumes: []volume.Volume{{Name: "lane"}}, driver: "systemd"}
			c.change(&asks, s)
			id, err := engineOf(t, s.answer).Create(t.Context(), asks)
			if err == nil || id != "" || !strings.Contains(err.Error(), c.says) || c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("got %q, %v; want an error that says %q", id, err, c.says)
			}
			if len(s.changes) != c.asked {
				t.Errorf("it asked for %q", s.changes)
			}
		})
	}
}

// TestAProofIsMadeWhereItProves: on the network of its runner, as a capsule is, or
// with no runner on the uplink, where the same tries have no gateway between.
func TestAProofIsMadeWhereItProves(t *testing.T) {
	for runner, on := range map[string]network.Network{"runner": closedNetwork("mine"), "": anUplink("mine")} {
		on.ID = ofAJob // each has one of this form
		s := &stock{t: t, networks: []network.Network{on}}
		asks := aProof()
		asks.Owner.Runner, asks.Network = runner, on.ID
		if _, err := engineOf(t, s.answer).Create(t.Context(), asks); err != nil || string(s.asked[0].HostConfig.NetworkMode) != on.ID {
			t.Errorf("of the runner %q on %q: %v", runner, on.Name, err)
		}
	}
}

// TestALogIsNotOfTheKindOfTheDaemon, whose options Docker would add to it.
func TestALogIsNotOfTheKindOfTheDaemon(t *testing.T) {
	for itsKind, want := range map[string]string{"json-file": "local", "local": "json-file", "journald": "json-file"} {
		s := &stock{t: t, logs: itsKind}
		if _, err := engineOf(t, s.answer).Create(t.Context(), aProof()); err != nil || s.asked[0].HostConfig.LogConfig.Type != want {
			t.Errorf("beside %q: %+v, %v", itsKind, s.asked, err)
		}
	}
}

// TestAParentIsNamedAsTheMachineWantsIt, and one that has none is made where nobody
// knows how to name it.
func TestAParentIsNamedAsTheMachineWantsIt(t *testing.T) {
	for _, c := range []struct{ driver, parent, want string }{
		{"systemd", "runpool7", "runpool7.slice"}, {"cgroupfs", "runpool7", "/runpool7"}, {"none", "", ""},
	} {
		s := &stock{t: t, driver: c.driver}
		asks := aProof()
		asks.Limits.Parent = c.parent
		if _, err := engineOf(t, s.answer).Create(t.Context(), asks); err != nil {
			t.Errorf("by %q: %v", c.driver, err)
		} else if got := s.asked[0].HostConfig.CgroupParent; got != c.want {
			t.Errorf("by %q the parent %q is %q; want %q", c.driver, c.parent, got, c.want)
		}
	}
}
