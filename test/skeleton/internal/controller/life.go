// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/gateway"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
)

// uplinkName is the network that every gateway leaves the machine by.
const uplinkName = "runpool-skeleton-uplink"

// The size of a job of this trial: it fits twice in the smallest machine
// that GitHub gives, and is more than the steps ask for.
const (
	capsuleMemory    = 6 << 30
	capsuleProcesses = 8192
	gatewayMemory    = 128 << 20
	gatewayProcesses = 128
	connections      = 1024
)

// readyTime is how long a gateway and a capsule have to say that they are
// ready.
const readyTime = 3 * time.Minute

// The settings of the kernel in a gateway. The last one is the kernel's own
// value without the bit of "destination unreachable": with that bit, most
// refusals would be a silence.
var gatewaySettings = map[string]string{
	"net.ipv4.ip_forward":                 "1",
	"net.ipv6.conf.all.disable_ipv6":      "1",
	"net.ipv4.icmp_ratemask":              "6160",
	"net.ipv4.ip_unprivileged_port_start": "0",
}

func (c *Controller) name(part string) string { return Name(c.task.Name, part) }

func (c *Controller) labels() map[string]string { return map[string]string{jobLabel: c.task.Name} }

// life makes one job run and gives the exit code of its capsule.
func (c *Controller) life(ctx context.Context) (int, error) {
	image, err := c.engine.Image(ctx, c.task.Image)
	if err != nil {
		return 0, fmt.Errorf("the image of the job: %w", err)
	}
	// A program of another architecture would start in silence, under
	// emulation. It is refused before anything is made.
	if image.Architecture != runtime.GOARCH {
		return 0, fmt.Errorf("the image of the job is for %s, and this machine is %s", image.Architecture, runtime.GOARCH)
	}
	if err := c.engine.Volume(ctx, c.task.Lane, map[string]string{Kept: "lane"}); err != nil {
		return 0, fmt.Errorf("the lane of the cache: %w", err)
	}
	uplink, err := c.engine.Uplink(ctx, uplinkName, map[string]string{Kept: "uplink"})
	if err != nil {
		return 0, err
	}
	if c.task.Watch {
		if c.stand, err = c.listen(ctx); err != nil {
			return 0, err
		}
		c.task.Plan.Tries = c.stand.job
	}
	closed, err := c.engine.ClosedNetwork(ctx, c.name("network"), c.labels())
	if err != nil {
		return 0, err
	}
	address, err := c.gateway(ctx, closed, uplink)
	if err != nil {
		return 0, fmt.Errorf("the gateway: %w", err)
	}
	return c.capsule(ctx, image, address)
}

// gateway starts the one neighbour of the capsule and gives its address,
// once it said that its rules are in force.
func (c *Controller) gateway(ctx context.Context, closed, uplink netip.Prefix) (netip.Addr, error) {
	policy, err := c.policy(ctx, closed, uplink)
	if err != nil {
		return netip.Addr{}, err
	}
	id, err := c.engine.Create(ctx, engine.Spec{
		Name: c.name("gateway"), Image: c.own.Image, Labels: c.labels(), Network: uplinkName, Input: true,
		Entrypoint: []string{GatewayPath}, Arguments: []string{"serve", ToolsPath},
		Capabilities: []string{"NET_ADMIN"}, ReadOnly: true, Settings: gatewaySettings,
		Memory: gatewayMemory, Processes: gatewayProcesses,
	})
	if err != nil {
		return netip.Addr{}, err
	}
	if err := c.engine.Join(ctx, c.name("network"), id); err != nil {
		return netip.Addr{}, err
	}
	since := time.Now()
	if err := c.engine.Start(ctx, id); err != nil {
		return netip.Addr{}, err
	}
	if err := c.engine.Input(ctx, id, policy); err != nil {
		return netip.Addr{}, fmt.Errorf("give it its policy: %w", err)
	}
	ended, err := c.ready(ctx, id, c.follow(ctx, id, since, false))
	if err != nil {
		return netip.Addr{}, err
	}
	if ended != nil {
		return netip.Addr{}, fmt.Errorf("it ended with %d and never was ready", *ended)
	}
	found, err := c.engine.Container(ctx, id)
	if err != nil {
		return netip.Addr{}, err
	}
	address, ok := found.Networks[c.name("network")]
	if !ok {
		return netip.Addr{}, errors.New("it has no address on the job's network")
	}
	return address.Addr(), c.journal.Write(Event{What: Routes, Container: id, Image: found.Image})
}

// policy closes what a job must not reach: what is private to anybody, and
// every network of this machine and of its engine.
func (c *Controller) policy(ctx context.Context, closed, uplink netip.Prefix) (string, error) {
	links, err := hostnet.Links()
	if err != nil {
		return "", err
	}
	var host, engines []string
	for _, link := range links {
		for _, prefix := range link.Addresses {
			host = append(host, prefix.Masked().String())
		}
	}
	ranges, err := c.engine.Ranges(ctx)
	if err != nil {
		return "", err
	}
	for _, prefix := range ranges {
		engines = append(engines, prefix.String())
	}
	policy := gateway.Policy{Version: gateway.PolicyVersion, Job: closed, Uplink: uplink, Connections: connections}
	for _, text := range egress.BuildDeny(uplink.String(), host, engines) {
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return "", err
		}
		policy.Closed = append(policy.Closed, prefix)
	}
	line, err := json.Marshal(policy)
	return string(line), err
}

// capsule makes the container of the job, gives it all it needs before it
// starts, and stays with it until it ends.
func (c *Controller) capsule(ctx context.Context, image engine.Image, neighbour netip.Addr) (int, error) {
	tar, err := delivery(c.root, protocol.Order{
		Version: protocol.Version, Gateway: neighbour,
		User: image.User, Folder: image.Folder, Variables: image.Variables,
		Runner: []string{job.StandInPath, "run"}, Listener: image.Folder + "/bin/" + helper.ListenerName,
		Cache: job.Folder, Wait: c.task.Patience,
	}, c.task.Aside)
	if err != nil {
		return 0, err
	}
	id, err := c.engine.Create(ctx, engine.Spec{
		Name: c.name("capsule"), Image: c.task.Image, Labels: c.labels(), Network: c.name("network"), Input: true,
		Entrypoint: []string{protocol.HelperPath}, Arguments: []string{"capsule"}, AsRoot: true,
		Volumes: map[string]string{"/var/lib/docker": "", job.Folder: c.task.Lane},
		Memory:  capsuleMemory, Processes: capsuleProcesses,
	})
	if err != nil {
		return 0, err
	}
	if err := c.journal.Write(Event{What: Made, Container: id, Image: c.task.Image}); err != nil {
		return 0, err
	}
	if err := c.engine.Copy(ctx, id, tar); err != nil {
		return 0, fmt.Errorf("give the capsule its files: %w", err)
	}
	since := time.Now()
	if err := c.engine.Start(ctx, id); err != nil {
		return 0, err
	}
	said := c.follow(ctx, id, since, false)
	if c.task.Silent {
		return c.end(ctx, id, said)
	}
	if ended, err := c.ready(ctx, id, said); err != nil || ended != nil {
		if ended != nil {
			return *ended, nil
		}
		return 0, fmt.Errorf("the capsule: %w", err)
	}
	return c.send(ctx, id, said)
}

// send gives the credential to a capsule that is ready. That it is sent is
// written before: after a restart, a capsule that may have it is not one to
// throw away.
func (c *Controller) send(ctx context.Context, id string, said voice) (int, error) {
	credential, err := c.task.Plan.Credential()
	if err != nil {
		return 0, err
	}
	if err := c.journal.Write(Event{What: Sent, Container: id}); err != nil {
		return 0, err
	}
	if err := c.engine.Input(ctx, id, credential); err != nil {
		return 0, fmt.Errorf("send the credential: %w", err)
	}
	return c.end(ctx, id, said)
}
