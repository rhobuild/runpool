// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"math/rand/v2"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/egress"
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

func parsed(t *testing.T, text string) rules.Set {
	t.Helper()
	set, err := rules.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func filterOf(t *testing.T, p Policy) rules.Set {
	t.Helper()
	return parsed(t, filter(p, links, []netip.Addr{netip.MustParseAddr("10.9.9.9")}))
}

func TestWhatAPacketMeets(t *testing.T) {
	in := func(p packet, state string) packet { p.state = state; return p }
	answer := func(says, state string) packet {
		p := in(back("10.2.0.1"), state)
		p.says = says
		return p
	}
	set := filterOf(t, policy())
	for name, test := range map[string]struct {
		packet
		end string
	}{
		"the job to the internet":                           {out("9.9.8.9"), "ACCEPT"},
		"the internet to the job":                           {back("9.9.8.9"), "ACCEPT"},
		"the internet to a job that asked nothing":          {in(back("9.9.8.9"), "NEW"), ""},
		"the job to a closed range":                         {out("10.8.0.1"), "REJECT"},
		"the job to a closed range that was open":           {in(out("10.8.0.1"), "ESTABLISHED"), "REJECT"},
		"a closed range to the job":                         {back("10.8.0.1"), "DROP"},
		"the job to one closed address":                     {out("51.3.4.5"), "REJECT"},
		"the job to what its profile allows":                {out("10.7.0.1"), "ACCEPT"},
		"what its profile allows to the job":                {back("10.7.0.1"), "ACCEPT"},
		"the job to what is denied in what is allowed":      {out("10.7.7.1"), "REJECT"},
		"what is denied in what is allowed to the job":      {back("10.7.7.1"), "DROP"},
		"the job to what is denied on the internet":         {out("9.9.9.9"), "REJECT"},
		"the job to the machine":                            {out("10.2.0.1"), "REJECT"},
		"the machine to the job":                            {back("10.2.0.1"), "DROP"},
		"the machine says that a packet is too long":        {answer("3/4", "RELATED"), "ACCEPT"},
		"the machine says so of a packet of nobody":         {answer("3/4", "INVALID"), "DROP"},
		"the machine says something else of what is open":   {answer("3/1", "RELATED"), "DROP"},
		"the job by an address that is not its own":         {packet{from: "10.9.0.2", to: "9.9.8.9", in: "eth1", out: "eth0", state: "NEW"}, ""},
		"the job by its own side, to the internet":          {packet{from: "10.1.0.2", to: "9.9.8.9", in: "eth1", out: "eth1", state: "NEW"}, ""},
		"the job by its own side, to one that is not there": {packet{from: "10.1.0.2", to: "10.1.0.9", in: "eth1", out: "eth1", state: "NEW"}, "REJECT"},
	} {
		t.Run(name, func(t *testing.T) {
			if end := walk(t, set, "FORWARD", test.packet); end != test.end {
				t.Errorf("it ends in %q and not in %q", end, test.end)
			}
		})
	}
}

// TestTheContractJudgesWhatAGatewayWrites: test/contract/capsule gives these texts to a
// kernel, by the iptables of the image and by the one of Ubuntu.
func TestTheContractJudgesWhatAGatewayWrites(t *testing.T) {
	p := policy()
	p.Job, p.Uplink = netip.MustParsePrefix("10.202.0.0/24"), netip.MustParsePrefix("10.202.1.0/24")
	p.Denied, p.Allowed, p.Closed = ranges("10.202.2.3/32"), ranges("10.202.2.0/24"), ranges("10.0.0.0/8")
	written := make(map[string]string)
	for _, one := range tables(p, Links{Job: "job0", Uplink: "up0"}, []netip.Addr{netip.MustParseAddr("10.202.3.4")}) {
		written[one.family] += one.text
	}
	for family, file := range map[string]string{"iptables": "gateway.ipv4", "ip6tables": "gateway.ipv6"} {
		judged, err := os.ReadFile(filepath.Join("..", "..", "test", "contract", "capsule", "testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		if written[family] != string(judged) {
			t.Errorf("a gateway writes, with %s:\n%s", family, written[family])
		}
	}
}

// TestTheRulesSayWhatThePolicySays, over policies and addresses that are drawn: in both
// ways, whatever is open passes and nothing else does, also of a connection that the job
// has already.
func TestTheRulesSayWhatThePolicySays(t *testing.T) {
	draw := rand.New(rand.NewPCG(19, 2)) //nolint:gosec // the same ones each time
	address := func() netip.Addr {
		// Few of them, so that ranges meet each other.
		return netip.AddrFrom4([4]byte{[]byte{10, 51, 203}[draw.IntN(3)], byte(draw.IntN(3)), byte(draw.IntN(3)), byte(draw.IntN(4))})
	}
	some := func(most int) (all []netip.Prefix) {
		for range draw.IntN(most + 1) {
			all = append(all, netip.PrefixFrom(address(), []int{8, 16, 24, 31, 32}[draw.IntN(5)]).Masked())
		}
		return all
	}
	judged, open := 0, 0
	for judged < 500 {
		p := policy()
		p.Denied, p.Allowed, p.Closed = some(2), some(3), append(some(4), netip.MustParsePrefix("10.0.0.0/8"))
		if p.check() != nil {
			continue // An allowance that nobody may give.
		}
		judged++
		set := filterOf(t, p)
		for range 40 {
			one := address()
			allowed := p.Allows(one)
			if allowed {
				open++
			}
			had := out(one.String())
			had.state = "ESTABLISHED"
			for _, way := range []packet{out(one.String()), had, back(one.String())} {
				if p.Job.Contains(one) {
					continue // The gateway is not between two that are on the job's network.
				}
				if passes := walk(t, set, "FORWARD", way) == "ACCEPT"; passes != allowed {
					t.Fatalf("under %+v %+v passes: %t", p, way, passes)
				}
			}
		}
	}
	if open == 0 {
		t.Error("nothing that was drawn is open")
	}
}

// TestTheRulesOfAMachineWithOpenPrivateNetworks: its policy is one like any other, which a
// gateway reads, and whose rules open those networks and close the rest in both ways.
func TestTheRulesOfAMachineWithOpenPrivateNetworks(t *testing.T) {
	p := policy()
	var err error
	p.Reach, err = egress.Machine{
		Own: ranges("10.2.0.1/32", "192.168.1.7/32"), Networks: ranges("10.2.0.0/24", "192.168.1.0/24"),
		Engine: ranges("10.1.0.0/24", "10.2.0.0/24", "10.3.0.0/24"), Open: true,
	}.Reach(ranges("10.9.0.0/16"), nil)
	if err != nil {
		t.Fatal(err)
	}
	text, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	read, err := DecodePolicy(text)
	if err != nil {
		t.Fatal(err)
	}
	set := filterOf(t, read)
	for address, open := range map[string]bool{
		"1.1.1.1": true, "10.5.0.1": true, "172.16.0.1": true, "192.168.1.20": true,
		"192.168.1.7":     false, // the machine
		"10.2.0.1":        false, // the machine on the uplink
		"10.2.0.9":        false, // the gateway of another job
		"10.3.0.2":        false, // another job
		"10.9.0.1":        false, // denied
		"169.254.169.254": false,
	} {
		had := out(address)
		had.state = "ESTABLISHED"
		for _, way := range []packet{out(address), had, back(address)} {
			if end := walk(t, set, "FORWARD", way); (end == "ACCEPT") != open || read.Allows(netip.MustParseAddr(address)) != open {
				t.Errorf("%+v ends in %q", way, end)
			}
		}
	}
}

func TestNothingIsOpenThatNoRuleOpens(t *testing.T) {
	set, six := filterOf(t, policy()), parsed(t, tables(policy(), links, nil)[0].text)
	for _, chain := range []string{"filter INPUT", "filter FORWARD", "filter OUTPUT"} {
		if set[chain].Policy != "DROP" || six[chain].Policy != "DROP" {
			t.Errorf("%s: %s by IPv4 and %s by IPv6", chain, set[chain].Policy, six[chain].Policy)
		}
	}
	if six.Rules() > 0 {
		t.Errorf("IPv6 has %d rules", six.Rules())
	}
	// Whoever asks the gateway itself is let in for names alone, and only from the job.
	for _, rule := range set["filter INPUT"].Rules {
		if shape := rules.Read(rule); shape.In != "lo" && !strings.Contains(rule, "ESTABLISHED") &&
			(shape.In != links.Job || shape.From != "10.1.0.0/24" || !strings.Contains(rule, "--dport 53 ")) {
			t.Errorf("the gateway itself is reached by %q", rule)
		}
	}
	if !slices.ContainsFunc(set["filter OUTPUT"].Rules, func(rule string) bool { return rules.Read(rule).To == "10.9.9.9/32" }) {
		t.Error("the resolver of the machine is not reached")
	}
}

func TestTheLimitIsAskedOfNewConnectionsAlone(t *testing.T) {
	first := filterOf(t, policy())["filter OPEN"].Rules[0]
	for _, part := range []string{"-i eth1 ", "--ctstate NEW ", "--connlimit-above 1024 ", "--connlimit-mask 0 ", "-j REJECT"} {
		if !strings.Contains(first, part) {
			t.Errorf("the first rule for what is open is %q, with no %q", first, part)
		}
	}
}
