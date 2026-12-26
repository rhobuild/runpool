// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/rules"
)

func policy() Policy {
	return Policy{
		Version: PolicyVersion, Connections: 16,
		Job: netip.MustParsePrefix("10.1.0.0/24"), Uplink: netip.MustParsePrefix("10.2.0.0/24"),
		Closed: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("10.3.4.5/32")},
	}
}

var links = Links{Job: "eth1", Uplink: "eth0"}

func TestAPolicyThatIsNotWholeIsRefused(t *testing.T) {
	for _, test := range []struct {
		name  string
		spoil func(*Policy)
		taken bool
	}{
		{"whole", func(*Policy) {}, true},
		{"another version", func(p *Policy) { p.Version++ }, false},
		{"nothing is closed", func(p *Policy) { p.Closed = nil }, false},
		{"no limit of connections", func(p *Policy) { p.Connections = 0 }, false},
		{"no network of the job", func(p *Policy) { p.Job = netip.Prefix{} }, false},
		{"a range of IPv6", func(p *Policy) { p.Closed[0] = netip.MustParsePrefix("fd00::/8") }, false},
		{"an address with a mask", func(p *Policy) { p.Closed[0] = netip.MustParsePrefix("10.1.2.3/8") }, false},
		{"both networks are one", func(p *Policy) { p.Uplink = p.Job }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := policy()
			test.spoil(&p)
			text, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePolicy(text); (err == nil) != test.taken {
				t.Errorf("the error is %v", err)
			}
		})
	}
	text, err := json.Marshal(struct {
		Policy
		Open []string `json:"open"`
	}{policy(), []string{"10.0.0.0/8"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePolicy(text); err == nil {
		t.Errorf("a field that is not known was passed over: %s", text)
	}
}

func filter(t *testing.T) rules.Set {
	t.Helper()
	set, err := rules.Parse(Filter(policy(), links, []netip.Addr{netip.MustParseAddr("10.9.9.9")}))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// walk gives the end of a packet of a connection that is open already, by the
// shape of the rules alone: rule after rule, and into the chain that a rule
// names, as the kernel goes. Nothing is the answer of a chain with no end.
func walk(set rules.Set, chain, from, to, in, out string) string {
	matches := func(network, address string) bool {
		return network == "" || netip.MustParsePrefix(network).Contains(netip.MustParseAddr(address))
	}
	for _, rule := range set["filter "+chain].Rules {
		shape := rules.Read(rule)
		if !matches(shape.From, from) || !matches(shape.To, to) || shape.In != "" && shape.In != in || shape.Out != "" && shape.Out != out {
			continue
		}
		end := shape.Target
		if _, jumps := set["filter "+end]; jumps {
			end = walk(set, end, from, to, in, out)
		}
		if end != "" && !strings.Contains(rule, "--ctstate NEW") {
			return end
		}
	}
	return ""
}

func TestWhatIsClosedIsRefusedThoughItIsOpen(t *testing.T) {
	set := filter(t)
	for _, test := range []struct{ name, from, to, in, out, end string }{
		{"the job to the internet", "10.1.0.2", "9.9.9.9", "eth1", "eth0", "ACCEPT"},
		{"the internet to the job", "9.9.9.9", "10.1.0.2", "eth0", "eth1", "ACCEPT"},
		{"the job to a closed range", "10.1.0.2", "10.7.0.1", "eth1", "eth0", "REJECT"},
		{"the job to one closed address", "10.1.0.2", "10.3.4.5", "eth1", "eth0", "REJECT"},
		{"a closed range to the job", "10.7.0.1", "10.1.0.2", "eth0", "eth1", "DROP"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if end := walk(set, "FORWARD", test.from, test.to, test.in, test.out); end != test.end {
				t.Errorf("it ends in %s and not in %s", end, test.end)
			}
		})
	}
}

func TestNothingIsOpenThatNoRuleOpens(t *testing.T) {
	set := filter(t)
	six, err := rules.Parse(Six())
	if err != nil {
		t.Fatal(err)
	}
	for _, chain := range []string{"filter INPUT", "filter FORWARD", "filter OUTPUT"} {
		if set[chain].Policy != "DROP" || six[chain].Policy != "DROP" {
			t.Errorf("%s: %s by IPv4 and %s by IPv6", chain, set[chain].Policy, six[chain].Policy)
		}
	}
	if six.Rules() > 0 {
		t.Errorf("IPv6 has %d rules", six.Rules())
	}
	// Whoever asks the gateway itself is let in for names alone.
	for _, rule := range set["filter INPUT"].Rules {
		if shape := rules.Read(rule); shape.In == links.Job && !strings.Contains(rule, "--dport 53 ") {
			t.Errorf("the job reaches the gateway by %q", rule)
		}
	}
	if !slices.ContainsFunc(set["filter OUTPUT"].Rules, func(rule string) bool { return rules.Read(rule).To == "10.9.9.9/32" }) {
		t.Error("the resolver of the machine is not reached")
	}
}

func TestTheLimitIsAskedOfNewConnectionsAlone(t *testing.T) {
	first := filter(t)["filter OPEN"].Rules[0]
	for _, part := range []string{"-i eth1 ", "--ctstate NEW ", "--connlimit-above 16 ", "--connlimit-mask 0 ", "-j REJECT"} {
		if !strings.Contains(first, part) {
			t.Errorf("the first rule for what is open is %q, with no %q", first, part)
		}
	}
}
