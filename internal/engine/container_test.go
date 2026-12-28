// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"testing"
	"time"
)

const (
	someID    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	someImage = "sha256:" + someID
)

// capsule and gateway are what Check accepts, for a test to take one thing away.
func capsule() Container {
	return Container{
		Name: "runpool-1a2b3c4d-7", Owner: Owner{Instance: "1a2b3c4d", Part: PartCapsule, Runner: "runpool-1a2b3c4d-7"},
		Image: "ghcr.io/actions/actions-runner@" + someImage, Program: []string{"/runpool/helper", "capsule"},
		Network: someID, Rights: RightsJob, Wall: WallNone, Input: true,
		Volumes: map[string]string{"/var/lib/docker": "", "/cache": "runpool-1a2b3c4d-cache-3"},
		Limits:  Limits{Processors: 2 * Processor, Memory: 4 << 30, Processes: 4096, Log: 16 << 20, Stop: 10 * time.Second, Parent: "runpool1a2b3c4d7"},
	}
}

func gateway() Container {
	return Container{
		Name: "runpool-1a2b3c4d-7-gateway", Owner: Owner{Instance: "1a2b3c4d", Part: PartGateway, Runner: "runpool-1a2b3c4d-7"},
		Image: someImage, Program: []string{"/runpool-helper", "gateway"},
		Rights: RightsGateway, Settings: map[string]string{"net.ipv4.ip_forward": "1"}, ReadOnly: true, Input: true,
		Limits: Limits{Processors: Processor / 2, Memory: 128 << 20, Processes: 64, Log: 1 << 20, Stop: time.Second},
	}
}

// TestAContainerThatOpensTheMachineIsRefused, or that has no limit, or that nobody would
// find again. Each case changes one thing of a container that is accepted.
func TestAContainerThatOpensTheMachineIsRefused(t *testing.T) {
	for name, one := range map[string]Container{"a capsule": capsule(), "a gateway": gateway()} {
		if err := one.Check(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, test := range []struct {
		name   string
		from   func() Container
		change func(*Container)
	}{
		{"no limit of processors", capsule, func(c *Container) { c.Limits.Processors = 0 }},
		{"no limit of memory", capsule, func(c *Container) { c.Limits.Memory = 0 }},
		{"a swap that the engine takes for no limit", capsule, func(c *Container) { c.Limits.Swap = -1 }},
		{"no limit of processes", capsule, func(c *Container) { c.Limits.Processes = 0 }},
		{"no limit of its log", capsule, func(c *Container) { c.Limits.Log = 0 }},
		{"less than a second to stop", capsule, func(c *Container) { c.Limits.Stop = time.Second - 1 }},
		{"a parent by its path", capsule, func(c *Container) { c.Limits.Parent = "/runpool-7" }},
		{"no name", capsule, func(c *Container) { c.Name = "" }},
		{"the instance of all", capsule, func(c *Container) { c.Owner.Instance = AnyInstance }},
		{"the part of a volume", capsule, func(c *Container) { c.Owner.Part = PartCache }},
		{"a capsule of no runner", capsule, func(c *Container) { c.Owner.Runner = "" }},
		{"an image that a tag names", capsule, func(c *Container) { c.Image = "ghcr.io/acme/runner:latest" }},
		{"no program", capsule, func(c *Container) { c.Program = nil }},
		{"a capsule with no network", capsule, func(c *Container) { c.Network = "" }},
		{"the network of the machine", capsule, func(c *Container) { c.Network = "host" }},
		{"the network of another container", capsule, func(c *Container) { c.Network = "container:" + someID }},
		{"a gateway that chooses its network", gateway, func(c *Container) { c.Network = someID }},
		{"a folder of the machine", capsule, func(c *Container) { c.Volumes["/cache"] = "/srv" }},
		{"no word on its wall", capsule, func(c *Container) { c.Wall = "" }},
		{"rights that are not known", capsule, func(c *Container) { c.Rights = "root" }},
		{"a wall around no job", capsule, func(c *Container) { c.Rights = RightsNone }},
		{"a capsule with the rights of a gateway", capsule, func(c *Container) { c.Rights, c.Wall, c.ReadOnly = RightsGateway, "", true }},
		{"a gateway with the rights of a job", gateway, func(c *Container) { c.Rights, c.Wall, c.Settings = RightsJob, WallNone, nil }},
		{"a gateway that may write in its root", gateway, func(c *Container) { c.ReadOnly = false }},
		{"a setting of the whole machine", gateway, func(c *Container) { c.Settings["kernel.panic"] = "1" }},
		{"a setting of a capsule", capsule, func(c *Container) { c.Settings = map[string]string{"net.ipv4.ip_forward": "1"} }},
	} {
		one := test.from()
		test.change(&one)
		if err := one.Check(); err == nil {
			t.Errorf("%s is taken", test.name)
		}
	}
}
