// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func theUplink() engine.Network { return engine.Network{ID: anUplink("mine").ID} }

// TestEachNetworkIsAskedForWhole: what Runpool does not say, the settings of a daemon
// would say in its place. That of a job leads nowhere, and on an uplink no gateway reaches
// another.
func TestEachNetworkIsAskedForWhole(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		make func(e *Engine) error
		want network.CreateRequest
	}{
		"that of a job": {func(e *Engine) error { _, err := e.OpenJobNetwork(t.Context(), theUplink(), aGateway()); return err }, network.CreateRequest{
			Name: "gateway", Driver: "macvlan", Internal: true, EnableIPv4: &yes, EnableIPv6: &no,
			Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "network", "io.runpool.runner": "runner"},
		}},
		"an uplink": {func(e *Engine) error { _, err := e.Uplink(t.Context(), "another"); return err }, network.CreateRequest{
			Name: "runpool-another-uplink", Driver: "bridge", EnableIPv4: &yes, EnableIPv6: &no,
			Options: map[string]string{"com.docker.network.bridge.enable_icc": "false"},
			Labels:  map[string]string{"io.runpool.instance": "another", "io.runpool.part": "uplink"},
		}},
	} {
		s := &stock{networks: []network.Network{anUplink("mine")}}
		if err := c.make(engineOf(t, s.answer)); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(s.closed)
		if want, _ := json.Marshal(c.want); string(got) != string(want) {
			t.Errorf("%s was asked for as %s\nwant %s", name, got, want)
		}
	}
}

// TestANetworkThatIsNotClosedHoldsNoGateway: the settings of a daemon are for each
// network that says none.
func TestANetworkThatIsNotClosedHoldsNoGateway(t *testing.T) {
	for says, change := range map[string]func(*network.Network){
		`driver "bridge"`:  func(n *network.Network) { n.Driver = "bridge" },
		`interface "eth0"`: func(n *network.Network) { n.Options = map[string]string{"parent": "eth0"} },
		"not internal":     func(n *network.Network) { n.Internal = false },
		"IPv6":             func(n *network.Network) { n.EnableIPv6 = true },
		"2 IPv4 ranges":    func(n *network.Network) { n.IPAM.Config = subnets("10.7.0.0/24", "10.6.0.0/24") },
	} {
		s := &stock{networks: []network.Network{anUplink("mine")}}
		e := engineOf(t, func(r *http.Request) (int, any, error) {
			status, body, err := s.answer(r)
			if one, ok := body.(network.Network); ok && one.Name == "gateway" {
				change(&one)
				body = one
			}
			return status, body, err
		})
		if _, err := e.OpenJobNetwork(t.Context(), theUplink(), aGateway()); err == nil || !strings.Contains(err.Error(), says) || len(s.containers) > 0 {
			t.Errorf("got %v; want an error that says %q, and no gateway", err, says)
		}
	}
}

// TestAGatewayWithNoAddressIsAnError, and so is one that ended at once: the way out
// of its job would be nowhere.
func TestAGatewayWithNoAddressIsAnError(t *testing.T) {
	for name, change := range map[string]func(*container.InspectResponse){
		"it has none": func(started *container.InspectResponse) { started.NetworkSettings = nil },
		"it ended":    func(started *container.InspectResponse) { started.State = &over },
	} {
		s := &stock{networks: []network.Network{anUplink("mine")}, starts: change}
		if got, err := engineOf(t, s.answer).OpenJobNetwork(t.Context(), theUplink(), aGateway()); err == nil || got != (engine.JobNetwork{}) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

// TestAnUplinkWithOtherOptionsIsAnError that says which one and what to do with it,
// and nothing takes its place while its gateways may be on it.
func TestAnUplinkWithOtherOptionsIsAnError(t *testing.T) {
	for says, change := range map[string]func(*stock){
		`driver "macvlan"`:          func(s *stock) { s.networks[0].Driver = "macvlan" },
		"internal":                  func(s *stock) { s.networks[0].Internal = true },
		"IPv6":                      func(s *stock) { s.networks[0].EnableIPv6 = true },
		`enable_icc="true"`:         func(s *stock) { s.networks[0].Options[apart] = "true" },
		"0 IPv4 ranges":             func(s *stock) { s.networks[0].IPAM.Config = subnets("fd00::/64") },
		`and "runpool-mine-uplink"`: func(s *stock) { s.networks = append(s.networks, anUplink("mine")) },
	} {
		s := &stock{networks: []network.Network{anUplink("mine")}}
		change(s)
		before := len(s.networks)
		got, err := engineOf(t, s.answer).Uplink(t.Context(), "mine")
		if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "to be removed") || len(s.networks) != before {
			t.Errorf("got %+v, %v; want an error that says %q and what to do", got, err, says)
		}
	}
}

// TestANameProvesNoOwner: a network that has the name of our uplink and not its
// labels is of somebody else.
func TestANameProvesNoOwner(t *testing.T) {
	s := &stock{networks: []network.Network{anUplink("mine")}}
	s.networks[0].Labels = nil
	if got, err := engineOf(t, s.answer).Uplink(t.Context(), "mine"); !errors.Is(err, engine.ErrForeignResource) || !strings.Contains(err.Error(), "has that name") {
		t.Errorf("got %+v, %v; want what Docker says too", got, err)
	}
}

// TestTheRangesAreOfEveryNetwork, whoever made it. One that takes its addresses from
// elsewhere is told by Docker with the range of all: a policy that refuses it would refuse
// everything.
func TestTheRangesAreOfEveryNetwork(t *testing.T) {
	s := &stock{networks: []network.Network{
		anUplink("mine"), {}, {IPAM: network.IPAM{Config: subnets("172.17.0.0/16", "172.18.0.9/16")}}, {IPAM: network.IPAM{Config: subnets("0.0.0.0/0")}},
	}}
	got, err := engineOf(t, s.answer).Ranges(t.Context())
	want := []netip.Prefix{netip.MustParsePrefix("10.9.0.0/24"), netip.MustParsePrefix("172.17.0.0/16"), netip.MustParsePrefix("172.18.0.0/16")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}
