// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package dockercontract

import (
	"context"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestAnIsolatedNetworkHasNoGateway asks the engine what came of the options of the
// driver.
func TestAnIsolatedNetworkHasNoGateway(t *testing.T) {
	c, instance := client(t)
	ctx := t.Context()
	id, err := c.CreateNetwork(ctx, engine.NetworkSpec{
		Name: instance + "-isolated", Internal: true, Isolated: true,
		Labels: labels(instance, "lease-isolated", "network", "capsule"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.RemoveNetwork(context.WithoutCancel(ctx), id); err != nil {
			t.Errorf("the network %s was not removed: %v", id, err)
		}
	})
	if gateways, err := c.NetworkGateways(ctx, id); err != nil || len(gateways) > 0 {
		t.Errorf("the network has the gateways %v: %v", gateways, err)
	}
}
