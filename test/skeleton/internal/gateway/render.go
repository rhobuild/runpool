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

// refusal is what a job hears when it asks for what is closed: an answer, so
// that it fails at once and does not wait.
const refusal = "REJECT --reject-with icmp-admin-prohibited"

// Filter is the table that decides, whole. What is closed stands before what
// is established, both ways, so that a stricter policy cuts what is open.
func Filter(p Policy, l Links, resolvers []netip.Addr) string {
	var b strings.Builder
	b.WriteString("*filter\n:INPUT DROP [0:0]\n:FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\n:OPEN - [0:0]\n")
	b.WriteString("-A INPUT -i lo -j ACCEPT\n")
	b.WriteString("-A INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n")
	for _, protocol := range []string{"udp", "tcp"} {
		fmt.Fprintf(&b, "-A INPUT -s %s -i %s -p %s -m %s --dport 53 -j ACCEPT\n", p.Job, l.Job, protocol, protocol)
	}
	for _, closed := range p.Closed {
		fmt.Fprintf(&b, "-A FORWARD -d %s -i %s -j %s\n", closed, l.Job, refusal)
		fmt.Fprintf(&b, "-A FORWARD -s %s -i %s -j DROP\n", closed, l.Uplink)
	}
	b.WriteString("-A FORWARD -j OPEN\n")
	b.WriteString("-A OUTPUT -o lo -j ACCEPT\n")
	b.WriteString("-A OUTPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n")
	for _, resolver := range resolvers {
		for _, protocol := range []string{"udp", "tcp"} {
			fmt.Fprintf(&b, "-A OUTPUT -d %s/32 -p %s -m %s --dport 53 -j ACCEPT\n", resolver, protocol, protocol)
		}
	}
	// The limit is asked of new connections alone. Asked of every packet, it
	// would also cut those that the job already has.
	fmt.Fprintf(&b, "-A OPEN -i %s -m conntrack --ctstate NEW -m connlimit --connlimit-above %d --connlimit-mask 0 --connlimit-saddr -j %s\n",
		l.Job, p.Connections, refusal)
	b.WriteString("-A OPEN -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n")
	fmt.Fprintf(&b, "-A OPEN -s %s -i %s -o %s -m conntrack --ctstate NEW -j ACCEPT\n", p.Job, l.Job, l.Uplink)
	b.WriteString("COMMIT\n")
	return b.String()
}

// Size is the table that fits each connection to the path, both ways.
func Size() string {
	return "*mangle\n-A FORWARD -p tcp -m tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu\nCOMMIT\n"
}

// Translation is added to the table nat, where Docker's own rules serve its
// resolver and stay.
func Translation(p Policy, l Links) string {
	return fmt.Sprintf("*nat\n-A POSTROUTING -s %s -o %s -j MASQUERADE\nCOMMIT\n", p.Job, l.Uplink)
}

// Six drops all that is IPv6: a job has none.
func Six() string {
	return "*filter\n:INPUT DROP [0:0]\n:FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\nCOMMIT\n"
}
