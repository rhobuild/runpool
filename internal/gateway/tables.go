// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"fmt"
	"net/netip"
	"strings"
)

// Links are the names of the gateway's two interfaces.
type Links struct {
	Job    string
	Uplink string
}

// table is one table of rules, as the text that iptables-restore takes. It is written as
// iptables-save writes it, so that what the kernel has is compared with it as it is.
type table struct {
	family string // iptables or ip6tables
	name   string
	text   string
	// shared says that the table is not ours alone: in nat are the rules by which Docker's
	// resolver is reached. Ours go beside what is there, and nothing else is judged.
	shared bool
}

// connections is how many a job may have open at once. Without a limit one job could fill
// the table of connections of the machine.
const connections = 1024

// refusal is what a job hears when it asks for what is closed: an answer, so that it fails
// at once and does not wait.
const refusal = "REJECT --reject-with icmp-admin-prohibited"

const (
	begin  = "*filter\n"
	commit = "COMMIT\n"
	// closed are the chains by which a packet comes in, passes and goes out, where what no
	// rule lets through is dropped.
	closed = ":INPUT DROP [0:0]\n:FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\n"
	// named begins the chain POLICY, empty. iptables-restore takes a jump only to a chain
	// that a line above it names.
	named = ":POLICY - [0:0]\n"
	// asked is the name of an empty chain. By it the kernel keeps when the policy that is in
	// force was asked for.
	asked = "ASKED-%d"
)

// tables gives the rules of a policy in the order in which they are written: what decides
// goes before what translates, so that nothing is translated unjudged. resolvers are the
// servers that Docker's resolver asks from inside the container.
func tables(p Policy, l Links, resolvers []netip.Addr) []table {
	return []table{
		{family: "ip6tables", name: "filter", text: begin + closed + commit},
		{family: "iptables", name: "filter", text: filter(p, l, resolvers)},
		// Each connection fits the networks of the gateway, in both ways.
		{family: "iptables", name: "mangle", shared: true, text: "*mangle\n" +
			"-A FORWARD -p tcp -m tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu\n" + commit},
		{family: "iptables", name: "nat", shared: true, text: "*nat\n" +
			fmt.Sprintf("-A POSTROUTING -s %s -o %s -j MASQUERADE\n", p.Job, l.Uplink) + commit},
	}
}

// filter is the table that decides.
func filter(p Policy, l Links, resolvers []netip.Addr) string {
	var b strings.Builder
	rule := func(format string, values ...any) { fmt.Fprintf(&b, "-A "+format+"\n", values...) }
	fmt.Fprintf(&b, begin+closed+":"+asked+" - [0:0]\n:OPEN - [0:0]\n"+named, p.Asked)

	rule("INPUT -i lo -j ACCEPT")
	rule("INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT")
	for _, protocol := range []string{"udp", "tcp"} {
		rule("INPUT -s %s -i %s -p %s -m %s --dport 53 -j ACCEPT", p.Job, l.Job, protocol, protocol)
	}

	// The machine tells from its own address, which is closed, that a packet is too long for
	// the way out. A job that does not hear it sends the same one again until it gives up.
	rule("FORWARD -i %s -p icmp -m icmp --icmp-type 3/4 -m conntrack --ctstate RELATED -j ACCEPT", l.Uplink)
	rule("FORWARD -d %s -i %s -j %s", p.Uplink, l.Job, refusal)
	rule("FORWARD -s %s -i %s -j DROP", p.Uplink, l.Uplink)
	rule("FORWARD -j POLICY")
	rule("FORWARD -j OPEN")

	rule("OUTPUT -o lo -j ACCEPT")
	rule("OUTPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT")
	for _, resolver := range resolvers {
		for _, protocol := range []string{"udp", "tcp"} {
			rule("OUTPUT -d %s/32 -p %s -m %s --dport 53 -j ACCEPT", resolver, protocol, protocol)
		}
	}

	// The limit is asked of new connections alone. Asked of every packet, it would also cut
	// those that the job already has.
	rule("OPEN -i %s -m conntrack --ctstate NEW -m connlimit --connlimit-above %d --connlimit-mask 0 --connlimit-saddr -j %s", l.Job, connections, refusal)
	rule("OPEN -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT")
	rule("OPEN -s %s -i %s -o %s -m conntrack --ctstate NEW -j ACCEPT", p.Job, l.Job, l.Uplink)

	b.WriteString(reach(p, l) + commit)
	return b.String()
}

// reach are the rules of POLICY, the only chain that says what the policy names. It stands
// before what is established, in both ways, so that a stricter policy cuts what is open.
func reach(p Policy, l Links) string {
	var b strings.Builder
	each := func(ranges []netip.Prefix, out, back string) {
		for _, one := range ranges {
			fmt.Fprintf(&b, "-A POLICY -d %s -i %s -j %s\n", one, l.Job, out)
			fmt.Fprintf(&b, "-A POLICY -s %s -i %s -j %s\n", one, l.Uplink, back)
		}
	}
	each(p.Denied, refusal, "DROP")
	each(p.Allowed, "OPEN", "OPEN")
	each(p.Closed, refusal, "DROP")
	return b.String()
}

// renewal is the text that brings a gateway to a new policy, in one step of the kernel. It
// leaves every other chain as it is, and with OPEN how many connections the job has: the
// kernel keeps that number in the rule that asks for it, and a new rule begins at none.
//
// before is the order of the policy in whose place it comes. The chain of that one goes in
// the same step, and where it is there no more, nothing of the step is done.
func renewal(before int64, p Policy, l Links) string {
	return fmt.Sprintf(begin+":"+asked+" - [0:0]\n"+named+"-X "+asked+"\n", p.Asked, before) + reach(p, l) + commit
}
