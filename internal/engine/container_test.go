// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"strings"
	"testing"
	"time"
)

const someImage = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// capsule and gateway are what Check accepts, for a test to take one thing away.
func capsule() Container {
	return Container{
		Name: "runpool-1a2b3c4d-7", Owner: Owner{Instance: "1a2b3c4d", Part: PartCapsule, Runner: "runpool-1a2b3c4d-7"},
		Image: "ghcr.io/actions/actions-runner@" + someImage, Program: []string{"/runpool/helper", "capsule"},
		Rights: RightsJob, Wall: WallNone, Volumes: map[string]string{"/var/lib/docker": ""}, Input: true,
		Limits: Limits{Processors: 2 * Processor, Memory: 4 << 30, Processes: 4096, Log: 16 << 20, Stop: 10 * time.Second, Parent: "runpool1a2b3c4d7"},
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

// refused holds that Check accepts a container, and refuses it for one reason
// after a change.
func refused(t *testing.T, one Container, change func(*Container), reason string) {
	t.Helper()
	if err := one.Check(); err != nil {
		t.Fatalf("before the change: %v", err)
	}
	change(&one)
	if err := one.Check(); err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("got %v; want %q", err, reason)
	}
}

func TestAContainerHasEachLimit(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Limits)
		reason string
	}{
		{"processors", func(l *Limits) { l.Processors = 0 }, "no limit of processors"},
		{"memory", func(l *Limits) { l.Memory = 0 }, "no limit of memory"},
		{"swap", func(l *Limits) { l.Swap = -1 }, "less than none"}, // the engine takes it for no limit
		{"processes", func(l *Limits) { l.Processes = 0 }, "no limit of processes"},
		{"log", func(l *Limits) { l.Log = 0 }, "no limit of what the engine keeps"},
		{"stop", func(l *Limits) { l.Stop = time.Second - 1 }, "less than a second to stop"},
		{"a parent of one machine alone", func(l *Limits) { l.Parent = "runpool-7.slice" }, "is a path"},
		{"a parent by its path", func(l *Limits) { l.Parent = "/runpool-7" }, "is a path"},
	} {
		t.Run(test.name, func(t *testing.T) {
			refused(t, capsule(), func(c *Container) { test.change(&c.Limits) }, test.reason)
			refused(t, gateway(), func(c *Container) { test.change(&c.Limits) }, test.reason)
		})
	}
}

func TestAContainerIsFoundAgain(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Container)
		reason string
	}{
		{"no name", func(c *Container) { c.Name = "" }, "it has no name"},
		{"no owner", func(c *Container) { c.Owner = Owner{} }, `its part "" is not known`},
		{"no instance", func(c *Container) { c.Owner.Instance = "" }, "it says no instance"},
		{"a part of version 1", func(c *Container) { c.Owner.Part = "dind-data" }, `its part "dind-data" is not known`},
		{"the part of a volume", func(c *Container) { c.Owner.Part = PartCache }, `the part "cache" is of no container`},
		{"a capsule of no runner", func(c *Container) { c.Owner.Runner = "" }, "a capsule says no runner"},
		{"no program", func(c *Container) { c.Program = nil }, "it says no program"},
	} {
		t.Run(test.name, func(t *testing.T) { refused(t, capsule(), test.change, test.reason) })
	}
}

func TestAContainerMayDoWhatItsPartAsks(t *testing.T) {
	for _, test := range []struct {
		name   string
		from   func() Container
		change func(*Container)
		reason string
	}{
		{"a job with no word on its wall", capsule, func(c *Container) { c.Wall = "" }, `the wall "" is not known`},
		{"a wall that is not known", capsule, func(c *Container) { c.Wall = "vn" }, `the wall "vn" is not known`},
		{"no word on its rights", capsule, func(c *Container) { c.Rights = "" }, `the rights "" are not known`},
		{"rights that are not known", capsule, func(c *Container) { c.Rights = "root" }, `the rights "root" are not known`},
		{"a wall around no job", capsule, func(c *Container) { c.Rights = RightsNone }, "is around no job"},
		{"a capsule with the rights of a gateway", capsule, func(c *Container) { c.Rights, c.Wall = RightsGateway, "" }, "are for a gateway"},
		{"a gateway with the rights of a job", gateway, func(c *Container) { c.Rights, c.Wall = RightsJob, WallNone }, "which has no others"},
		{"a gateway that may write in its root", gateway, func(c *Container) { c.ReadOnly = false }, "may write in its root"},
		{"a setting of the whole machine", gateway, func(c *Container) { c.Settings["kernel.panic"] = "1" }, `it changes "kernel.panic"`},
		{"a setting of a capsule", capsule, func(c *Container) { c.Settings = map[string]string{"net.ipv4.ip_forward": "1"} }, "only a gateway changes a setting"},
	} {
		t.Run(test.name, func(t *testing.T) { refused(t, test.from(), test.change, test.reason) })
	}
	proof := capsule()
	proof.Owner = Owner{Instance: "1a2b3c4d", Part: PartProof}
	if err := proof.Check(); err != nil {
		t.Errorf("a proof that is as strong as a job: %v", err)
	}
}
