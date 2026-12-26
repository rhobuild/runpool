// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package gateway is the one neighbour of a job: it routes what the policy lets through,
// and carries the questions of names to Docker's resolver. It decides nothing by itself.
package gateway

import (
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// PolicyVersion is the one form of a policy that this gateway takes. It says so when it is
// ready, and a later controller gives it that form while it lives.
const PolicyVersion = 1

// Policy is what the controller tells a gateway, always whole and in one line.
type Policy struct {
	Version int `json:"version"`
	// Job and Uplink are the ranges of the gateway's two networks. They say which
	// interface is which: the names of the interfaces do not.
	Job    netip.Prefix `json:"job"`
	Uplink netip.Prefix `json:"uplink"`
	egress.Reach
}

// Allows reports whether a job reaches an address by its gateway. On the uplink there are
// the machine and the gateways of other jobs, so nothing opens it.
func (p Policy) Allows(address netip.Addr) bool {
	return !p.Job.Contains(address) && !p.Uplink.Contains(address) && p.Reach.Allows(address)
}

// Encode writes a policy that DecodePolicy takes.
func (p Policy) Encode() ([]byte, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// DecodePolicy reads a policy. A field that it does not know is an error: passing over one
// would leave open what the controller meant to close.
func DecodePolicy(text []byte) (p Policy, err error) {
	if err := protocol.Take(text, PolicyVersion, &p); err != nil {
		return Policy{}, fmt.Errorf("the policy: %w", err)
	}
	if err := p.check(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

func (p Policy) check() error {
	if p.Version != PolicyVersion {
		return fmt.Errorf("the policy has version %d, and not %d", p.Version, PolicyVersion)
	}
	for _, network := range []netip.Prefix{p.Job, p.Uplink} {
		if err := egress.CheckRange(network); err != nil {
			return fmt.Errorf("a network of the policy: %w", err)
		}
	}
	if p.Job.Overlaps(p.Uplink) {
		return fmt.Errorf("the job's network %s and the uplink's %s overlap", p.Job, p.Uplink)
	}
	if err := p.Reach.Check(); err != nil {
		return fmt.Errorf("the policy: %w", err)
	}
	return nil
}
