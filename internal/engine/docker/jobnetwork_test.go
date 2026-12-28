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

// TestTheNetworkOfAJobIsClosed by what is asked of Docker, and its gateway alone
// is also on the uplink before it starts.
func TestTheNetworkOfAJobIsClosed(t *testing.T) {
	s := &stock{t: t, networks: []network.Network{anUplink("mine")}}
	got, err := engineOf(t, s.answer).OpenJobNetwork(t.Context(), theUplink(), aGateway())
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	want, _ := json.Marshal(network.CreateRequest{
		Name: "gateway", Driver: "macvlan", Internal: true, EnableIPv4: &yes, EnableIPv6: &no,
		Labels: map[string]string{"io.runpool.instance": "mine", "io.runpool.part": "network", "io.runpool.runner": "runner"},
	})
	if text, _ := json.Marshal(s.closed); string(text) != string(want) {
		t.Errorf("it asked for %s\nwant             %s", text, want)
	}
	id := s.networks[1].ID
	if want := (engine.JobNetwork{
		Network: engine.Network{ID: id, Range: netip.MustParsePrefix("10.0.2.0/24")}, Gateway: "container-1", Address: netip.MustParseAddr("10.0.2.2"),
	}); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
	if on := string(s.asked[0].HostConfig.NetworkMode); on != id {
		t.Errorf("the gateway was made on %q; want %q", on, id)
	}
	if want := []string{
		"POST networks/create", "POST containers/create?name=gateway", "POST networks/uplink-of-mine/connect", "POST containers/container-1/start",
	}; !slices.Equal(s.changes, want) {
		t.Errorf("it asked for %q; want %q", s.changes, want)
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
		"0 IPv4 ranges":    func(n *network.Network) { n.IPAM.Config = nil },
		"2 IPv4 ranges":    func(n *network.Network) { n.IPAM.Config = subnets("10.7.0.0/24", "10.6.0.0/24") },
	} {
		t.Run(says, func(t *testing.T) {
			s := &stock{t: t, networks: []network.Network{anUplink("mine")}}
			e := engineOf(t, func(r *http.Request) (int, any, error) {
				status, body, err := s.answer(r)
				if one, ok := body.(network.Network); ok && one.Name == "gateway" {
					change(&one)
					body = one
				}
				return status, body, err
			})
			got, err := e.OpenJobNetwork(t.Context(), theUplink(), aGateway())
			if err == nil || got != (engine.JobNetwork{}) || !strings.Contains(err.Error(), says) || len(s.containers) > 0 {
				t.Errorf("got %+v, %v, after %q; want an error that says %q", got, err, s.changes, says)
			}
		})
	}
}

// TestAGatewayLeavesByItsOwnUplinkAlone. Docker joins it to any network, and to one
// that is not there, so nothing is made before the uplink was read.
func TestAGatewayLeavesByItsOwnUplinkAlone(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*stock, *engine.Container)
		says   string
		want   error // nil is one of no kind
	}{
		"it is not there":      {func(s *stock, _ *engine.Container) { s.networks = nil }, "uplink-of-mine", engine.ErrNotFound},
		"it is of another":     {func(s *stock, _ *engine.Container) { s.networks[0].Labels = anUplink("other").Labels }, "not the uplink", engine.ErrForeignResource},
		"it is of a job":       {func(s *stock, _ *engine.Container) { s.networks[0].Labels = closedNetwork("mine").Labels }, "not the uplink", engine.ErrForeignResource},
		"it is of nobody":      {func(s *stock, _ *engine.Container) { s.networks[0].Labels = nil }, "not the uplink", engine.ErrForeignResource},
		"what asks is a proof": {func(_ *stock, c *engine.Container) { *c = aProof() }, "no gateway", nil},
		"Check refuses it":     {func(_ *stock, c *engine.Container) { c.ReadOnly = false }, "write in its root", nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, gateway := &stock{t: t, networks: []network.Network{anUplink("mine")}}, aGateway()
			c.change(s, &gateway)
			got, err := engineOf(t, s.answer).OpenJobNetwork(t.Context(), theUplink(), gateway)
			if err == nil || got != (engine.JobNetwork{}) || !strings.Contains(err.Error(), c.says) || c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("got %+v, %v; want an error that says %q", got, err, c.says)
			}
			if len(s.changes) > 0 {
				t.Errorf("it asked for %q", s.changes)
			}
		})
	}
}

// TestAGatewayWithNoAddressIsAnError, and so is one that ended at once: the way out
// of its job would be nowhere.
func TestAGatewayWithNoAddressIsAnError(t *testing.T) {
	for name, change := range map[string]func(*container.InspectResponse){
		"it has none": func(started *container.InspectResponse) { started.NetworkSettings = nil },
		"it ended":    func(started *container.InspectResponse) { started.State = &over },
	} {
		t.Run(name, func(t *testing.T) {
			s := &stock{t: t, networks: []network.Network{anUplink("mine")}, starts: change}
			if got, err := engineOf(t, s.answer).OpenJobNetwork(t.Context(), theUplink(), aGateway()); err == nil || got != (engine.JobNetwork{}) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}
