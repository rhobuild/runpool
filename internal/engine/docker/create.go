// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Create reads the network first. Docker puts a container on any that has the ID:
// on the uplink a job would leave the machine by no gateway, and on the network of
// another it would reach that one's containers.
func (e *Engine) Create(ctx context.Context, c engine.Container) (id string, err error) {
	if err := c.Check(); err != nil {
		return "", err
	}
	if c.Network != "" {
		on, err := e.object(ctx, engine.KindNetwork, c.Network)
		if err == nil && on.Owner != c.NetworkOwner() {
			err = fmt.Errorf("the network %q is of %+v: %w", on.Name, on.Owner, engine.ErrForeignResource)
		}
		if err != nil {
			return "", fmt.Errorf("make the container %q: %w", c.Name, err)
		}
	}
	return e.create(ctx, c, c.Network)
}

// create makes a container that was checked, on one network or on none. It reads
// each volume first, since Docker makes one that is not there, with no owner.
func (e *Engine) create(ctx context.Context, c engine.Container, on string) (id string, err error) {
	failed := func(err error) (string, error) { return "", fmt.Errorf("make the container %q: %w", c.Name, err) }
	for _, name := range slices.Sorted(maps.Values(c.Volumes)) {
		if name == "" {
			continue
		}
		if _, err := e.object(ctx, engine.KindVolume, name); err != nil {
			return failed(err)
		}
	}
	info, err := e.info(ctx)
	if err != nil {
		return failed(err)
	}
	host := hostOf(c, on, info.LoggingDriver)
	if host.CgroupParent, err = parentOf(c.Limits.Parent, info.CgroupDriver); err != nil {
		return failed(err)
	}
	made, err := e.cli.ContainerCreate(ctx, client.ContainerCreateOptions{Name: c.Name, Config: configOf(c), HostConfig: host})
	if err != nil {
		return failed(ofDocker(ctx, err))
	}
	// Docker makes it also where the kernel has no such limit, and only warns.
	if len(made.Warnings) > 0 {
		return failed(fmt.Errorf("docker made it without all that was asked: %s", strings.Join(made.Warnings, " ")))
	}
	return made.ID, nil
}

// parentOf writes the name that containers are counted under as the kernel's groups
// are named on this machine.
func parentOf(name, driver string) (string, error) {
	if name == "" {
		return "", nil
	}
	switch driver {
	case "systemd":
		return name + ".slice", nil
	case "cgroupfs":
		return "/" + name, nil
	default:
		return "", fmt.Errorf("docker makes its cgroups by %q, and nothing says how a parent is named there", driver)
	}
}

// configOf leaves to the image no more than its variables, its volumes and the
// ports that it names.
func configOf(c engine.Container) *container.Config {
	stop := int((c.Limits.Stop + time.Second - 1) / time.Second) // Docker counts whole seconds
	return &container.Config{
		Image: c.Image, Labels: c.Owner.Labels(), Entrypoint: c.Program, User: "0:0", WorkingDir: "/",
		OpenStdin: c.Input, StdinOnce: c.Input, StopSignal: "SIGTERM", StopTimeout: &stop,
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}
}

// hostOf says also what Docker does by itself where a daemon may be set to do
// another thing for every container: to put a program of its own before the one
// that was asked, or to give no step of a job the sudo that it may use.
func hostOf(c engine.Container, on, itsLogs string) *container.HostConfig {
	host := &container.HostConfig{
		NetworkMode: container.NetworkMode(cmp.Or(on, "none")), CgroupnsMode: container.CgroupnsModePrivate,
		ReadonlyRootfs: c.ReadOnly, Sysctls: c.Settings, Tmpfs: map[string]string{}, Init: new(false),
		LogConfig: logsOf(c.Limits.Log, itsLogs),
		Resources: container.Resources{
			NanoCPUs: c.Limits.Processors, PidsLimit: &c.Limits.Processes,
			Memory: c.Limits.Memory, MemorySwap: c.Limits.Memory + c.Limits.Swap, // Docker counts both together
		},
	}
	if c.Wall == engine.WallNone { // around a job alone
		host.Privileged, host.SecurityOpt = true, []string{"no-new-privileges=false"}
	} else {
		host.CapDrop, host.SecurityOpt = []string{"ALL"}, []string{"no-new-privileges"}
	}
	if c.Rights == engine.RightsGateway {
		host.CapAdd = []string{"CAP_NET_ADMIN"}
	}
	for _, folder := range c.Memories {
		host.Tmpfs[folder] = ""
	}
	for _, folder := range slices.Sorted(maps.Keys(c.Volumes)) {
		one := mount.Mount{Type: mount.TypeVolume, Source: c.Volumes[folder], Target: folder}
		if one.Source == "" {
			work := engine.Owner{Instance: c.Owner.Instance, Part: engine.PartWork, Runner: c.Owner.Runner}
			one.VolumeOptions = &mount.VolumeOptions{Labels: work.Labels()}
		}
		host.Mounts = append(host.Mounts, one)
	}
	return host
}

// logsOf keeps two files. The older goes when the newer is full, so the last lines
// are always there. To a log of the daemon's own kind Docker adds the options that
// the daemon has: one loses what comes too fast, and beside another it makes no
// container that waits. So this one is of another kind.
func logsOf(limit int64, itsKind string) container.LogConfig {
	kind := "json-file"
	if itsKind == kind {
		kind = "local"
	}
	return container.LogConfig{Type: kind, Config: map[string]string{
		"max-size": strconv.FormatInt((limit+1)/2, 10), "max-file": "2", "compress": "false",
	}}
}
