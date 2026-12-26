// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// ClosedNetwork makes the network of one job. It hangs from no interface of
// the machine: Docker makes a link for it that throws away every frame, so
// what a job sends reaches nobody but the containers of this network.
func (e *Engine) ClosedNetwork(ctx context.Context, name string, labels map[string]string) (netip.Prefix, error) {
	off := false
	return e.network(ctx, name, client.NetworkCreateOptions{
		Driver: "macvlan", Internal: true, EnableIPv6: &off, Labels: labels,
	})
}

// Apart is the option of a bridge that, with "false", keeps its containers
// from each other.
const Apart = "com.docker.network.bridge.enable_icc"

// Uplink makes the bridge that the gateways leave the machine by, or finds
// the one that is there. No container of it speaks with another.
func (e *Engine) Uplink(ctx context.Context, name string, labels map[string]string) (netip.Prefix, error) {
	found, err := e.client.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if err == nil {
		return first(name, found.Network)
	}
	if !Gone(err) {
		return netip.Prefix{}, err
	}
	off := false
	return e.network(ctx, name, client.NetworkCreateOptions{
		Driver: "bridge", EnableIPv6: &off, Labels: labels,
		Options: map[string]string{Apart: "false"},
	})
}

func (e *Engine) network(ctx context.Context, name string, options client.NetworkCreateOptions) (netip.Prefix, error) {
	if _, err := e.client.NetworkCreate(ctx, name, options); err != nil {
		return netip.Prefix{}, fmt.Errorf("make the network %s: %w", name, err)
	}
	made, err := e.client.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("read the network %s: %w", name, err)
	}
	return first(name, made.Network)
}

// first is the IPv4 range of a network.
func first(name string, found network.Inspect) (netip.Prefix, error) {
	for _, config := range found.IPAM.Config {
		if config.Subnet.IsValid() && config.Subnet.Addr().Is4() {
			return config.Subnet.Masked(), nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("the network %s has no IPv4 range", name)
}

// Join adds a created container to one more network.
func (e *Engine) Join(ctx context.Context, name, container string) error {
	_, err := e.client.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: container})
	return err
}

// Ranges are the IPv4 ranges of every network of the engine.
func (e *Engine) Ranges(ctx context.Context) ([]netip.Prefix, error) {
	found, err := e.client.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, err
	}
	var ranges []netip.Prefix
	for _, one := range found.Items {
		for _, config := range one.IPAM.Config {
			if config.Subnet.IsValid() && config.Subnet.Addr().Is4() {
				ranges = append(ranges, config.Subnet.Masked())
			}
		}
	}
	return ranges, nil
}
