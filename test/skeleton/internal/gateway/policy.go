// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package gateway is the one neighbour of a capsule: it routes what the
// policy lets through and carries the questions of names to Docker's
// resolver. It decides nothing by itself.
package gateway

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/strict"
)

// PolicyVersion is the one form of the policy that this gateway takes.
const PolicyVersion = 1

// Policy is what the controller tells a gateway, whole and in one line.
type Policy struct {
	Version int `json:"version"`
	// Job and Uplink are the ranges of the gateway's two networks. They say
	// which interface is which: the names of the interfaces do not.
	Job    netip.Prefix `json:"job"`
	Uplink netip.Prefix `json:"uplink"`
	// Closed are the ranges that a job does not reach.
	Closed []netip.Prefix `json:"closed"`
	// Connections is how many a job may have open at once.
	Connections int `json:"connections"`
}

// DecodePolicy reads a policy. A field that it does not know is an error:
// passing over one would leave open what the controller meant to close.
func DecodePolicy(text []byte) (Policy, error) {
	var p Policy
	if err := strict.Decode(text, &p); err != nil {
		return Policy{}, fmt.Errorf("the policy: %w", err)
	}
	return p, p.check()
}

func (p Policy) check() error {
	if p.Version != PolicyVersion {
		return fmt.Errorf("the policy has version %d, and this gateway takes %d", p.Version, PolicyVersion)
	}
	if len(p.Closed) == 0 {
		return errors.New("the policy closes nothing")
	}
	if p.Connections <= 0 {
		return fmt.Errorf("the policy lets a job have %d connections", p.Connections)
	}
	for _, prefix := range append([]netip.Prefix{p.Job, p.Uplink}, p.Closed...) {
		if !prefix.IsValid() || !prefix.Addr().Is4() || prefix != prefix.Masked() {
			return fmt.Errorf("the policy names %q, which is no IPv4 range", prefix)
		}
	}
	if p.Job.Overlaps(p.Uplink) {
		return fmt.Errorf("the job's network %s and the uplink's %s overlap", p.Job, p.Uplink)
	}
	return nil
}
