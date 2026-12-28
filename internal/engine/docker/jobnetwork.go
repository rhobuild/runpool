// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	// lone is the driver whose networks hang from an interface that is named to it.
	// With none it makes one that sends nothing anywhere.
	lone = "macvlan"

	from = "parent" // its option that names that interface
)

// OpenJobNetwork leaves what it had made when it fails in the middle. The port
// says how that is found and removed.
func (e *Engine) OpenJobNetwork(ctx context.Context, uplink engine.Network, gateway engine.Container) (engine.JobNetwork, error) {
	if err := gateway.Check(); err != nil {
		return engine.JobNetwork{}, err
	}
	if gateway.Owner.Part != engine.PartGateway {
		return engine.JobNetwork{}, fmt.Errorf("the container %q is no gateway", gateway.Name)
	}
	opened, err := e.open(ctx, uplink, gateway)
	if err != nil {
		return engine.JobNetwork{}, fmt.Errorf("open the network of the gateway %q: %w", gateway.Name, err)
	}
	return opened, nil
}

func (e *Engine) open(ctx context.Context, uplink engine.Network, gateway engine.Container) (opened engine.JobNetwork, err error) {
	// Docker joins a container that does not run to a network that is not there, and
	// says so only when it starts.
	out, err := e.object(ctx, engine.KindNetwork, uplink.ID)
	if err != nil {
		return opened, err
	}
	if out.Owner != (engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartUplink}) {
		return opened, fmt.Errorf("the network %q is not the uplink of %s: %w", out.Name, gateway.Owner.Instance, engine.ErrForeignResource)
	}
	owner := engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartNetwork, Runner: gateway.Owner.Runner}
	if opened.Network, err = e.closed(ctx, gateway.Name, owner); err != nil {
		return opened, err
	}
	if opened.Gateway, err = e.create(ctx, gateway, opened.ID); err != nil {
		return opened, err
	}
	if _, err = e.cli.NetworkConnect(ctx, out.ID, client.NetworkConnectOptions{Container: opened.Gateway}); err != nil {
		return opened, fmt.Errorf("join it to the uplink: %w", ofObject(ctx, err))
	}
	if err = e.Start(ctx, opened.Gateway); err != nil {
		return opened, err
	}
	found, err := e.cli.ContainerInspect(ctx, opened.Gateway, client.ContainerInspectOptions{})
	if err != nil {
		return opened, fmt.Errorf("read its address: %w", ofObject(ctx, err))
	}
	if opened.Address = addressOn(found.Container, opened.ID); !opened.Address.IsValid() {
		return opened, fmt.Errorf("it does not run with an address on the network %s", engine.ShortID(opened.ID))
	}
	return opened, nil
}

// closed makes the network of a job and reads it back: the settings of the daemon
// may name an interface for each network that says none.
func (e *Engine) closed(ctx context.Context, name string, owner engine.Owner) (engine.Network, error) {
	yes, no := true, false
	made, err := e.cli.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver: lone, Internal: true, EnableIPv4: &yes, EnableIPv6: &no, Labels: owner.Labels(),
	})
	if err != nil {
		return engine.Network{}, fmt.Errorf("make the network %q: %w", name, ofDocker(ctx, err))
	}
	found, err := e.cli.NetworkInspect(ctx, made.ID, client.NetworkInspectOptions{})
	if err != nil {
		return engine.Network{}, fmt.Errorf("read the network %q: %w", name, ofObject(ctx, err))
	}
	one := found.Network.Network
	if wrong := notClosed(one); wrong != "" {
		return engine.Network{}, fmt.Errorf("the network %q %s", name, wrong)
	}
	return engine.Network{ID: one.ID, Range: rangeOf(one)}, nil
}

// notClosed says what a network has that the one of a job may not have.
func notClosed(one network.Network) string {
	switch {
	case one.Driver != lone:
		return fmt.Sprintf("has the driver %q, and not %q", one.Driver, lone)
	case one.Options[from] != "":
		return fmt.Sprintf("hangs from the interface %q of the machine", one.Options[from])
	case !one.Internal:
		return "is not internal"
	case one.EnableIPv6:
		return "has IPv6"
	case !rangeOf(one).IsValid():
		return fmt.Sprintf("has %d IPv4 ranges, where it needs one", len(rangesOf(one)))
	}
	return ""
}

// addressOn is the address of a container that runs on one of its networks.
func addressOn(found container.InspectResponse, id string) (address netip.Addr) {
	if found.State == nil || !found.State.Running || found.NetworkSettings == nil {
		return address
	}
	for _, end := range found.NetworkSettings.Networks {
		if end != nil && end.NetworkID == id {
			address = end.IPAddress
		}
	}
	return address
}
