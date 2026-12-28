// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	imageID = "sha256:" + sixtyFour
	pinned  = "registry.example/image@sha256:" + ours
)

// aProof is a container with no more than each has to say.
func aProof() engine.Container {
	return engine.Container{
		Name: "proof", Owner: engine.Owner{Instance: "mine", Part: engine.PartProof}, Image: pinned, Program: []string{"/runpool-tools", "prove"},
		Rights: engine.RightsNone, Limits: engine.Limits{Processors: 500_000_000, Memory: 64 << 20, Processes: 32, Log: 1 << 20, Stop: 2_500_000_000},
	}
}

func aCapsule() engine.Container {
	return engine.Container{
		Name: "capsule", Owner: engine.Owner{Instance: "mine", Part: engine.PartCapsule, Runner: "runner"}, Image: pinned,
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
				Image: pinned, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "proof"},
				Entrypoint: []string{"/runpool-tools", "prove"}, User: "0:0", WorkingDir: "/", Healthcheck: health, StopSignal: "SIGTERM", StopTimeout: seconds(3),
			},
			HostConfig: &container.HostConfig{
				NetworkMode: "none", CgroupnsMode: "private", CapDrop: all, SecurityOpt: alone, LogConfig: log("524288"), Resources: small, Init: itself,
			},
		}},
		"a gateway": {aGateway(), container.CreateRequest{
			Config: &container.Config{
				Image: pinned, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "gateway", "io.runpool.runner": "runner"},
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
				Image: pinned, Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "capsule", "io.runpool.runner": "runner"},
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
			s := &stock{networks: []network.Network{aNetwork("mine")}, volumes: []volume.Volume{{Name: "lane"}}, info: map[string]any{"CgroupDriver": "systemd"}}
			if _, err := engineOf(t, s.answer).Create(t.Context(), c.asks); err != nil {
				t.Fatal(err)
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

// TestAContainerWithoutItsLimitsIsAnError: Docker makes one also where the kernel has no
// such limit, and only warns.
func TestAContainerWithoutItsLimitsIsAnError(t *testing.T) {
	asks := aProof()
	asks.Limits.Parent = "runpool7"
	for says, s := range map[string]*stock{
		"PIDs limit discarded.": {info: map[string]any{"CgroupDriver": "systemd"}, warns: []string{"PIDs limit discarded."}},
		`"none"`:                {info: map[string]any{"CgroupDriver": "none"}}, // nobody knows how a parent is named there
	} {
		if id, err := engineOf(t, s.answer).Create(t.Context(), asks); err == nil || id != "" || !strings.Contains(err.Error(), says) {
			t.Errorf("got %q, %v; want an error that says %s", id, err, says)
		}
	}
}

// TestAContainerIsAskedForAsTheDaemonIsSet: its parent has a name for each way of cgroups,
// and its log is of another kind than the one whose options Docker would add to it.
func TestAContainerIsAskedForAsTheDaemonIsSet(t *testing.T) {
	for _, c := range []struct{ driver, logs, parent, kind string }{
		{"systemd", "json-file", "runpool7.slice", "local"}, {"cgroupfs", "local", "/runpool7", "json-file"},
	} {
		s, asks := &stock{info: map[string]any{"CgroupDriver": c.driver, "LoggingDriver": c.logs}}, aProof()
		asks.Limits.Parent = "runpool7"
		if _, err := engineOf(t, s.answer).Create(t.Context(), asks); err != nil {
			t.Fatal(err)
		}
		if got := s.asked[0].HostConfig; got.CgroupParent != c.parent || got.LogConfig.Type != c.kind {
			t.Errorf("by %q and %q it has the parent %q and the log %q", c.driver, c.logs, got.CgroupParent, got.LogConfig.Type)
		}
	}
}
