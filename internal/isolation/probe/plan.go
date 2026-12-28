// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// maxPlan is how long a plan may be, with the end of its line.
const maxPlan = 1 << 20

// Plan is all that a probe tries. It goes out by one of three ways: by the gateway of a job, by
// the routes that its container has already, or by its link alone.
type Plan struct {
	// Gateway is the default route of the probe and its server of names, as those of a job are.
	Gateway netip.Addr `json:"gateway,omitzero"`
	// Link is the hardware address to which Outside goes from a probe that has no way out. Where its
	// network leads further only a router takes it there, so with another address a silence says nothing.
	Link string `json:"link,omitempty"`
	// Routed go by the routes, and Direct to a neighbour that each of them names.
	Routed []witness.Try `json:"routed,omitempty"`
	Direct []Near        `json:"direct,omitempty"`
	// Closed are addresses that the gateway has to refuse.
	Closed []netip.Addr `json:"closed,omitempty"`
	// Outside is a name or an address with its port, which a probe reaches by TCP over IPv4. By a
	// link alone nobody answers for names.
	Outside string `json:"outside,omitempty"`
	// Listens says that the probe tells what arrived once it is told to stop, and not before.
	Listens bool `json:"listens,omitempty"`
}

// Near is a try that goes to the hardware address of a neighbour, whoever has its address.
type Near struct {
	witness.Try
	By string `json:"by,omitempty"` // empty for the address of a group, which names its own
}

// Encode writes a plan as the line that a probe takes, without its end.
func (p Plan) Encode() (string, error) {
	if err := p.check(); err != nil {
		return "", err
	}
	line, err := json.Marshal(p)
	if err == nil && len(line) >= maxPlan {
		return "", fmt.Errorf("the plan takes %d bytes, and a probe reads %d", len(line)+1, maxPlan)
	}
	return string(line), err
}

// decode reads a plan. A field that it does not know is an error: passing over one would leave
// out what whoever wrote it wants to see tried.
func decode(line []byte) (p Plan, err error) {
	if err := protocol.Strict(line, &p); err != nil {
		return Plan{}, fmt.Errorf("the plan: %w", err)
	}
	return p, p.check()
}

// check refuses a plan of which a part would not be tried as it says.
func (p Plan) check() error {
	routed := len(p.Routed) + len(p.Closed)
	switch {
	case routed+len(p.Direct) == 0 && p.Outside == "" && !p.Listens:
		return errors.New("the plan asks for nothing")
	case p.Gateway.IsValid() && !p.Gateway.Is4():
		return fmt.Errorf("the plan has the gateway %s, and that of a job is of IPv4", p.Gateway)
	case len(p.Closed) > 0 && !p.Gateway.IsValid():
		return errors.New("the plan has closed addresses, and names no gateway to refuse them")
	case p.Link != "" && (p.Gateway.IsValid() || routed > 0):
		return errors.New("the plan goes by a link alone, and also by a route")
	}
	if p.Outside != "" {
		if _, _, err := net.SplitHostPort(p.Outside); err != nil {
			return fmt.Errorf("the outside of the plan: %w", err)
		}
	}
	by := map[netip.Addr]string{}
	if p.Link != "" {
		to, err := netip.ParseAddrPort(p.Outside)
		if err != nil {
			return fmt.Errorf("the outside of a plan that goes by a link alone is no address: %w", err)
		}
		by[bare(to.Addr())] = p.Link
	}
	for _, one := range p.Direct {
		to := bare(one.To.Addr())
		if to.IsMulticast() && one.By != "" {
			return fmt.Errorf("the plan sends what is for the group %s to %s, and it goes to all", to, one.By)
		}
		if other, known := by[to]; known && other != one.By {
			return fmt.Errorf("the plan sends what is for %s to %s and to %s, and the kernel keeps one of them", to, other, one.By)
		}
		by[to] = one.By
	}
	return nil
}

// bare is an address as the kernel of a probe knows it, which has one link.
func bare(address netip.Addr) netip.Addr { return address.Unmap().WithZone("") }

// leaves is an error when a number would not leave the container, since it goes to one of the
// container's own addresses. It would be sent, and heard by nobody.
func (p Plan) leaves(own []netip.Addr) error {
	tries := slices.Clone(p.Routed)
	for _, one := range p.Direct {
		tries = append(tries, one.Try)
	}
	for _, one := range tries {
		to := bare(one.To.Addr())
		if to.IsLoopback() || to.IsUnspecified() || slices.ContainsFunc(own, func(mine netip.Addr) bool { return bare(mine) == to }) {
			return fmt.Errorf("the plan sends a number to %s, which this container has itself", to)
		}
	}
	return nil
}
