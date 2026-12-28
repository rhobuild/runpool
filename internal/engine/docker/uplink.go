// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	bridge = "bridge" // the driver whose networks leave the machine

	// apart is its option that, with "false", keeps the containers of a network
	// from each other. The rule is one of Docker's firewall: a daemon that is told
	// to write no iptables takes the option and says nothing.
	apart = "com.docker.network.bridge.enable_icc"
)

// Uplink reads the network back when it has made it, and judges it as one that was
// there: the settings of the daemon may add options of their own.
func (e *Engine) Uplink(ctx context.Context, instance string) (engine.Network, error) {
	if !engine.OneInstance(instance) {
		return engine.Network{}, fmt.Errorf("an uplink is of one instance, and %q is none", instance)
	}
	owner, name := engine.Owner{Instance: instance, Part: engine.PartUplink}, "runpool-"+instance+"-uplink"
	found, err := e.uplinkOf(ctx, owner)
	if !errors.Is(err, engine.ErrNotFound) {
		return found, err
	}
	yes, no := true, false
	_, refused := e.cli.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver: bridge, EnableIPv4: &yes, EnableIPv6: &no,
		Options: map[string]string{apart: "false"}, Labels: owner.Labels(),
	})
	// Docker gives a name to one network. Another who asked at the same time may
	// have it, and then his is the one of the instance.
	if refused != nil && !cerrdefs.IsConflict(refused) {
		return engine.Network{}, fmt.Errorf("make the uplink %q: %w", name, ofDocker(ctx, refused))
	}
	found, err = e.uplinkOf(ctx, owner)
	if refused != nil && errors.Is(err, engine.ErrNotFound) {
		return engine.Network{}, fmt.Errorf("make the uplink %q: %w: %w", name, engine.ErrForeignResource, refused)
	}
	return found, err
}

// uplinkOf finds the uplink of an instance by its labels, since anybody may give a
// network its name.
func (e *Engine) uplinkOf(ctx context.Context, owner engine.Owner) (engine.Network, error) {
	listed, err := e.cli.NetworkList(ctx, client.NetworkListOptions{Filters: labelled(owner)})
	if err != nil {
		return engine.Network{}, fmt.Errorf("look for the uplink of %s: %w", owner.Instance, ofDocker(ctx, err))
	}
	switch len(listed.Items) {
	case 0:
		return engine.Network{}, fmt.Errorf("the uplink of %s: %w", owner.Instance, engine.ErrNotFound)
	case 1:
	default:
		var names []string
		for _, one := range listed.Items {
			names = append(names, strconv.Quote(one.Name))
		}
		return engine.Network{}, fmt.Errorf("the instance %s has the uplinks %s, and nothing says which one its gateways are on: all but one have to be removed", owner.Instance, strings.Join(names, " and "))
	}
	one := listed.Items[0].Network
	if wrong := notAnUplink(one); wrong != "" {
		return engine.Network{}, fmt.Errorf("the uplink %q %s; it has to be removed, and it is made again", one.Name, wrong)
	}
	return engine.Network{ID: one.ID, Range: rangeOf(one)}, nil
}

// notAnUplink says what a network has that an uplink may not have.
func notAnUplink(one network.Network) string {
	switch {
	case one.Driver != bridge:
		return fmt.Sprintf("has the driver %q, and not %q", one.Driver, bridge)
	case one.Internal:
		return "is internal, so nothing leaves the machine by it"
	case one.EnableIPv6:
		return "has IPv6"
	case one.Options[apart] != "false":
		return fmt.Sprintf("has the option %s=%q, and with \"false\" alone no container reaches another", apart, one.Options[apart])
	case !rangeOf(one).IsValid():
		return fmt.Sprintf("has %d IPv4 ranges, where it needs one", len(rangesOf(one)))
	}
	return ""
}
