// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/rules"
)

var links = Links{Job: "eth1", Uplink: "eth0"}

// packet is what the walk through the rules asks of one.
type packet struct {
	from, to, in, out string
	state             string
	says              string // the type of ICMP and its code, of one that is an answer
}

func out(to string) packet {
	return packet{from: "10.1.0.2", to: to, in: "eth1", out: "eth0", state: "NEW"}
}
func back(by string) packet {
	return packet{from: by, to: "10.1.0.2", in: "eth0", out: "eth1", state: "ESTABLISHED"}
}

// walk gives the end of a packet of a job that is under its limit: rule after rule, and
// into the chain that a rule names, as the kernel goes. Nothing is the answer of a chain
// that decides nothing.
func walk(t *testing.T, set rules.Set, chain string, p packet) string {
	t.Helper()
	within := func(network, address string) bool {
		return network == "" || netip.MustParsePrefix(network).Contains(netip.MustParseAddr(address))
	}
	for _, rule := range set["filter "+chain].Rules {
		shape := rules.Read(rule)
		option := func(name string) string {
			_, value, _ := strings.Cut(rule, name+" ")
			value, _, _ = strings.Cut(value, " ")
			return value
		}
		states, says := option("--ctstate"), option("--icmp-type")
		switch {
		case !within(shape.From, p.from), !within(shape.To, p.to), shape.In != "" && shape.In != p.in, shape.Out != "" && shape.Out != p.out,
			states != "" && !slices.Contains(strings.Split(states, ","), p.state),
			shape.Protocol == "icmp" && p.says == "", says != "" && says != p.says,
			strings.Contains(rule, "connlimit"):
			continue
		}
		end := shape.Target
		if _, jumps := set["filter "+end]; jumps {
			end = walk(t, set, end, p)
		}
		if end != "" {
			return end
		}
	}
	return ""
}

func TestWhatAPacketMeets(t *testing.T) {
	in := func(p packet, state string) packet { p.state = state; return p }
	answer := func(says, state string) packet {
		p := in(back("10.2.0.1"), state)
		p.says = says
		return p
	}
	p := policy()
	p.Allowed = append(p.Allowed, p.Uplink) // A profile that opens the network of the machine opens no machine.
	all := tables(p, links, []netip.Addr{netip.MustParseAddr("10.9.9.9")})
	set, err := rules.Parse(all[1].text)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		packet
		end string
	}{
		"the job to the internet":                         {out("9.9.8.9"), "ACCEPT"},
		"the internet to the job":                         {back("9.9.8.9"), "ACCEPT"},
		"the internet to a job that asked nothing":        {in(back("9.9.8.9"), "NEW"), ""},
		"the job to a closed range":                       {out("10.8.0.1"), "REJECT"},
		"the job to a closed range that was open":         {in(out("10.8.0.1"), "ESTABLISHED"), "REJECT"},
		"a closed range to the job":                       {back("10.8.0.1"), "DROP"},
		"the job to what its profile allows":              {out("10.7.0.1"), "ACCEPT"},
		"the job to what is denied in what is allowed":    {out("10.7.7.1"), "REJECT"},
		"what is denied in what is allowed to the job":    {back("10.7.7.1"), "DROP"},
		"the job to the machine":                          {out("10.2.0.1"), "REJECT"},
		"the machine to the job":                          {back("10.2.0.1"), "DROP"},
		"the machine says that a packet is too long":      {answer("3/4", "RELATED"), "ACCEPT"},
		"the machine says something else of what is open": {answer("3/1", "RELATED"), "DROP"},
		"the job by an address that is not its own":       {packet{from: "10.9.0.2", to: "9.9.8.9", in: "eth1", out: "eth0", state: "NEW"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if end := walk(t, set, "FORWARD", test.packet); end != test.end {
				t.Errorf("it ends in %q and not in %q", end, test.end)
			}
		})
	}
	if six := all[0]; six.family != "ip6tables" || six.text != begin+closed+commit {
		t.Errorf("by IPv6 more passes than nothing: %s", six.text)
	}
	for _, chain := range []string{"filter INPUT", "filter FORWARD", "filter OUTPUT"} {
		if set[chain].Policy != "DROP" {
			t.Errorf("%s: what no rule names is not dropped", chain)
		}
	}
}
