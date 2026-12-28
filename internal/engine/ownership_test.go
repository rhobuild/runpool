// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"maps"
	"testing"
)

// TestTheLabelsOfVersionOneAreExactlyThese: a controller finds by them what the one before
// it made, and what it does not find stays on the machine.
func TestTheLabelsOfVersionOneAreExactlyThese(t *testing.T) {
	labels := Ownership{
		Instance: "instance-1", Lease: "lease-1", Kind: KindContainer, Role: RoleCapsule,
		Attempt: "attempt-1", Target: "target-1", Tier: "tier-1",
	}.Labels()
	if want := map[string]string{
		"io.runpool.attempt": "attempt-1", "io.runpool.instance": "instance-1", "io.runpool.kind": "container", "io.runpool.lease": "lease-1",
		"io.runpool.managed": "true", "io.runpool.role": "capsule", "io.runpool.target": "target-1", "io.runpool.tier": "tier-1",
	}; !maps.Equal(labels, want) {
		t.Errorf("the labels are %v, and not %v", labels, want)
	}
	for role, want := range map[Role]string{
		RoleCapsule: "capsule", RoleGateway: "gateway", RoleCapsuleNetwork: "capsule-net", RoleDindData: "dind-data",
		RoleUplink: "uplink", RoleCacheLane: "cache-lane", RoleProbe: "probe", RolePreflightProbe: "preflight-probe",
	} {
		if string(role) != want {
			t.Errorf("a role is written %q, and not %q", role, want)
		}
	}
}
