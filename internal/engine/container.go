// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Wall is what stands between a job and the machine, in the words of the
// configuration. The adapter alone knows what gives each one.
type Wall string

// WallNone is none: a job is as strong as root on the machine.
const WallNone Wall = "none"

// Rights are what a container may do.
type Rights string

const (
	RightsNone    Rights = "none"
	RightsGateway Rights = "gateway" // the rules and the routes of its own networks
	RightsJob     Rights = "job"     // all that its wall lets through
)

// Container is one to be made. Each starts as root in the folder /, whatever its
// image names, so it says neither a user nor a folder; and what its program has
// to know comes by its arguments, its files or its input, and by no variable.
// Whatever the engine does by itself, it sees its own cgroups alone, and no
// health check of its image runs in it.
type Container struct {
	Name     string
	Owner    Owner
	Image    string   // Pinned
	Program  []string // with its arguments
	Network  string   // the ID of one that NetworkOwner has; empty is none, and so for a gateway, which OpenJobNetwork puts on its two
	Rights   Rights
	Wall     Wall              // around a job alone
	Settings map[string]string // of the kernel, for the network of a gateway
	Volumes  map[string]string // by the folder; one with no name goes with the container, and has its owner with PartWork
	Memories []string          // folders that are in memory
	ReadOnly bool              // the root
	Input    bool              // it takes one line
	Limits   Limits
}

// Limits are what a container may use. Each has to be said, but for the swap and
// the parent.
type Limits struct {
	Processors int64 // in billionths of one
	Memory     int64
	Swap       int64 // beside the memory; zero is none, and not what an engine gives by itself
	Processes  int64
	Log        int64         // bytes of its output that the engine keeps
	Stop       time.Duration // from the word to end until it is ended
	// Parent is one name for the containers that the kernel counts together. The
	// adapter writes it as the machine wants it.
	Parent string
}

// networkID is the form of an ID. An engine may take a name for more than one of
// its networks, such as that of the machine itself.
var networkID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// State is how a container is, or how it ended. One that never started has no
// time in Started. OutOfMemory says that the kernel ended a process of it for want
// of memory, in its own limit or in the whole machine. When it is false nobody
// knows: the engine may lose that notice when the container ends whole.
type State struct {
	Running        bool
	Code           int
	OutOfMemory    bool
	Started, Ended time.Time
}

// NetworkOwner is whose network a container may be on: the one that the job of its
// own runner opened, in its own instance. One that names no runner, which Check
// allows to a proof alone, may be on the uplink of its instance: from there it
// shows what a job would reach with no gateway.
func (c Container) NetworkOwner() Owner {
	owner := Owner{Instance: c.Owner.Instance, Part: PartNetwork, Runner: c.Owner.Runner}
	if owner.Runner == "" {
		owner.Part = PartUplink
	}
	return owner
}

// Check refuses a container that nobody would find again, that has no limit, or
// that may do or reach more than its part asks. Whoever makes one asks it first.
func (c Container) Check() error {
	for _, judge := range []func() error{c.named, c.allowed, c.placed, c.Limits.said} {
		if err := judge(); err != nil {
			return fmt.Errorf("the container %q: %w", c.Name, err)
		}
	}
	return nil
}

func (c Container) named() error {
	switch c.Owner.Part {
	case PartCapsule, PartGateway:
		if c.Owner.Runner == "" {
			return fmt.Errorf("a %s says no runner, so a restart would take it for nobody's", c.Owner.Part)
		}
	case PartProof:
	case PartNetwork, PartUplink, PartWork, PartCache:
		return fmt.Errorf("the part %q is of no container", c.Owner.Part)
	default:
		return fmt.Errorf("its part %q is not known", c.Owner.Part)
	}
	switch {
	case c.Name == "":
		return errors.New("it has no name")
	case !OneInstance(c.Owner.Instance):
		return fmt.Errorf("its instance is %q, which is none, so nobody would remove it", c.Owner.Instance)
	case !Pinned(c.Image):
		return fmt.Errorf("the image %q is named by neither a digest nor an ID", c.Image)
	case len(c.Program) == 0:
		return errors.New("it says no program, and its image may name any")
	}
	return nil
}

func (c Container) allowed() error {
	if (c.Rights == RightsGateway) != (c.Owner.Part == PartGateway) {
		return fmt.Errorf("the part %q has the rights %q; those of a gateway are for a gateway, which has no others", c.Owner.Part, c.Rights)
	}
	switch c.Rights {
	case RightsNone, RightsGateway:
		if c.Wall != "" {
			return fmt.Errorf("the wall %q is around no job", c.Wall)
		}
	case RightsJob:
		switch c.Wall {
		case WallNone:
		default:
			return fmt.Errorf("the wall %q is not known", c.Wall)
		}
	default:
		return fmt.Errorf("the rights %q are not known", c.Rights)
	}
	if c.Rights == RightsGateway && !c.ReadOnly {
		return errors.New("a gateway may write in its root")
	}
	for _, name := range slices.Sorted(maps.Keys(c.Settings)) {
		if c.Rights != RightsGateway || !strings.HasPrefix(name, "net.") {
			return fmt.Errorf("it changes %q; only a gateway changes a setting, and only of its network", name)
		}
	}
	return nil
}

func (c Container) placed() error {
	switch {
	case c.Owner.Part == PartGateway && c.Network != "":
		return errors.New("a gateway says a network, and OpenJobNetwork gives it its two")
	case c.Owner.Part == PartCapsule && c.Network == "":
		return errors.New("a capsule says no network")
	case c.Network != "" && !networkID.MatchString(c.Network):
		return fmt.Errorf("the network %q is no ID, and a name may be that of the machine", c.Network)
	}
	for _, folder := range slices.Sorted(maps.Keys(c.Volumes)) {
		if name := c.Volumes[folder]; strings.Contains(name, "/") {
			return fmt.Errorf("the volume %q is a path, and may be a folder of the machine", name)
		}
	}
	return nil
}

func (l Limits) said() error {
	switch {
	case l.Processors <= 0:
		return errors.New("it has no limit of processors")
	case l.Memory <= 0:
		return errors.New("it has no limit of memory")
	case l.Swap < 0:
		return errors.New("its swap is less than none")
	case l.Processes <= 0:
		return errors.New("it has no limit of processes")
	case l.Log <= 0:
		return errors.New("it has no limit of what the engine keeps of its output")
	case l.Stop < time.Second:
		return errors.New("it has less than a second to stop")
	case strings.ContainsAny(l.Parent, "/."):
		return fmt.Errorf("the parent %q is a path, and only a name serves on each machine", l.Parent)
	}
	return nil
}
