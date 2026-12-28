// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"maps"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/network"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

func anUplink(instance string) network.Network {
	return network.Network{
		ID: "uplink-of-" + instance, Name: "runpool-" + instance + "-uplink", Driver: "bridge", EnableIPv4: true,
		Options: map[string]string{"com.docker.network.bridge.enable_icc": "false", "of the daemon": "yes"},
		Labels:  engine.Owner{Instance: instance, Part: engine.PartUplink}.Labels(),
		IPAM:    network.IPAM{Config: subnets("fd00::/64", "10.9.0.0/24")},
	}
}

// TestTheUplinkIsOursAndKeepsItsGatewaysApart, also where the daemon has settings
// of its own for each network. The second time it is the same one.
func TestTheUplinkIsOursAndKeepsItsGatewaysApart(t *testing.T) {
	ofAJob := network.Network{Name: "closed", Labels: engine.Owner{Instance: "mine", Part: engine.PartNetwork, Runner: "runner"}.Labels()}
	s := &stock{t: t, networks: []network.Network{anUplink("other"), ofAJob}}
	e := engineOf(t, s.answer)
	first, err := e.Uplink(t.Context(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.networks) != 3 {
		t.Fatalf("there are %d networks", len(s.networks))
	}
	made := s.networks[2]
	if made.Driver != "bridge" || made.Internal || made.EnableIPv6 || made.Options["com.docker.network.bridge.enable_icc"] != "false" {
		t.Errorf("it made %+v", made)
	}
	if !maps.Equal(made.Labels, engine.Owner{Instance: "mine", Part: engine.PartUplink}.Labels()) {
		t.Errorf("its labels are %v", made.Labels)
	}
	if want := (engine.Network{ID: made.ID, Range: netip.MustParsePrefix("10.0.3.0/24")}); first != want {
		t.Errorf("got %+v; want %+v", first, want)
	}
	if again, err := e.Uplink(t.Context(), "mine"); err != nil || again != first || len(s.changes) != 1 {
		t.Errorf("the second time it gave %+v, %v, after %q", again, err, s.changes)
	}
}

// TestAnUplinkOfNobodyIsAnError, and not the one that somebody has. So is one of
// every instance.
func TestAnUplinkOfNobodyIsAnError(t *testing.T) {
	for _, instance := range []string{"", engine.AnyInstance} {
		s := &stock{t: t, networks: []network.Network{anUplink("other")}}
		if got, err := engineOf(t, s.answer).Uplink(t.Context(), instance); err == nil || len(s.changes) > 0 {
			t.Errorf("of %q: got %+v, %v, after %q", instance, got, err, s.changes)
		}
	}
}

// TestAnUplinkWithOtherOptionsIsAnError that says which one and what to do with it,
// and nothing takes its place while its gateways may be on it.
func TestAnUplinkWithOtherOptionsIsAnError(t *testing.T) {
	for says, change := range map[string]func(*network.Network){
		`driver "macvlan"`:  func(n *network.Network) { n.Driver = "macvlan" },
		"internal":          func(n *network.Network) { n.Internal = true },
		"IPv6":              func(n *network.Network) { n.EnableIPv6 = true },
		`enable_icc="true"`: func(n *network.Network) { n.Options = map[string]string{apart: "true"} },
		`enable_icc=""`:     func(n *network.Network) { n.Options = nil },
		"0 IPv4 ranges":     func(n *network.Network) { n.IPAM.Config = subnets("fd00::/64") },
		"2 IPv4 ranges":     func(n *network.Network) { n.IPAM.Config = subnets("10.9.0.0/24", "10.8.0.0/24") },
		`and "a second"`:    nil,
	} {
		t.Run(says, func(t *testing.T) {
			s := &stock{t: t, networks: []network.Network{anUplink("mine")}}
			if change == nil {
				s.networks = append(s.networks, anUplink("mine"))
				s.networks[1].Name = "a second"
			} else {
				change(&s.networks[0])
			}
			got, err := engineOf(t, s.answer).Uplink(t.Context(), "mine")
			if err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "to be removed") || len(s.changes) > 0 {
				t.Errorf("got %+v, %v, after %q; want an error that says %q and what to do", got, err, s.changes, says)
			}
		})
	}
}

// TestTwoWhoAskAtOnceHaveOneUplink: both find none, and one of them makes it.
func TestTwoWhoAskAtOnceHaveOneUplink(t *testing.T) {
	var looked sync.WaitGroup
	looked.Add(2)
	var first sync.Map
	s := &stock{t: t}
	who := func(name string) *Engine {
		return engineOf(t, func(r *http.Request) (int, any, error) {
			status, body, err := s.answer(r)
			if _, again := first.LoadOrStore(name, true); !again {
				looked.Done()
				looked.Wait()
			}
			return status, body, err
		})
	}
	var got [2]engine.Network
	var failed [2]error
	var both sync.WaitGroup
	for i, name := range []string{"one", "two"} {
		both.Go(func() { got[i], failed[i] = who(name).Uplink(t.Context(), "mine") })
	}
	both.Wait()
	if err := errors.Join(failed[:]...); err != nil || got[0] != got[1] || got[0].ID == "" {
		t.Errorf("they were given %+v, %v", got, err)
	}
	if len(s.networks) != 1 || len(s.changes) != 2 {
		t.Errorf("there are %d networks after %q; want one, after two who asked for it", len(s.networks), s.changes)
	}
}

// TestANameProvesNoOwner: a network that has the name of our uplink and not its
// labels is of somebody else.
func TestANameProvesNoOwner(t *testing.T) {
	stranger := anUplink("mine")
	stranger.Labels = nil
	s := &stock{t: t, networks: []network.Network{stranger}}
	if got, err := engineOf(t, s.answer).Uplink(t.Context(), "mine"); !errors.Is(err, engine.ErrForeignResource) || !strings.Contains(err.Error(), "has that name") {
		t.Errorf("got %+v, %v; want what Docker says too", got, err)
	}
}

// TestAnUplinkThatDockerRefusesIsAnError, with what Docker says, and no word of a
// name that somebody has.
func TestAnUplinkThatDockerRefusesIsAnError(t *testing.T) {
	s := &stock{t: t, refuses: func(*http.Request) int { return http.StatusInternalServerError }}
	if got, err := engineOf(t, s.answer).Uplink(t.Context(), "mine"); err == nil || !strings.Contains(err.Error(), "it says no") || errors.Is(err, engine.ErrForeignResource) {
		t.Errorf("got %+v, %v", got, err)
	}
}
