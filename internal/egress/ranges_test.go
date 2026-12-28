// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"net/netip"
	"slices"
	"testing"
)

// registry is IANA's IPv4 Special-Purpose Address Registry as it stood on 2026-12-08, each
// block with whether it is globally reachable. The registry says nothing of 192.88.99.0/24,
// which was withdrawn. https://www.iana.org/assignments/iana-ipv4-special-registry
var registry = map[string]bool{
	"0.0.0.0/8":          false,
	"0.0.0.0/32":         false,
	"10.0.0.0/8":         false,
	"100.64.0.0/10":      false,
	"127.0.0.0/8":        false,
	"169.254.0.0/16":     false,
	"172.16.0.0/12":      false,
	"192.0.0.0/24":       false,
	"192.0.0.0/29":       false,
	"192.0.0.8/32":       false,
	"192.0.0.9/32":       true,
	"192.0.0.10/32":      true,
	"192.0.0.170/32":     false,
	"192.0.0.171/32":     false,
	"192.0.2.0/24":       false,
	"192.31.196.0/24":    true,
	"192.52.193.0/24":    true,
	"192.88.99.0/24":     false,
	"192.88.99.2/32":     false,
	"192.168.0.0/16":     false,
	"192.175.48.0/24":    true,
	"198.18.0.0/15":      false,
	"198.51.100.0/24":    false,
	"203.0.113.0/24":     false,
	"240.0.0.0/4":        false,
	"255.255.255.255/32": false,
}

// beside are the closed ranges that are in another place than that registry, and why.
var beside = map[string]string{
	"224.0.0.0/4":      "IANA's registry of multicast, 224.0.0.0 to 239.255.255.255",
	"168.63.129.16/32": "Azure's address for what a machine asks of its host",
}

// anycast are two addresses that the registry says are reached from everywhere. Whoever
// answers there is the nearest router or relay, which is one of the network of the machine.
var anycast = map[string]bool{"192.0.0.9/32": true, "192.0.0.10/32": true}

func TestWhatIsClosedIsWhatTheRegistriesKeep(t *testing.T) {
	why := map[netip.Prefix]bool{}
	for text, reachable := range registry {
		block := netip.MustParsePrefix(text)
		by := covers(always, block)
		if open := !by.IsValid(); open != (reachable && !anycast[text]) {
			t.Errorf("that %s is open is %t", text, open)
		}
		why[block] = !reachable
	}
	for text := range beside {
		why[netip.MustParsePrefix(text)] = true
	}
	for _, closed := range always {
		if !why[closed] {
			t.Errorf("nothing says why %s is closed", closed)
		}
	}
	for text := range beside {
		if !covers(always, netip.MustParsePrefix(text)).IsValid() {
			t.Errorf("%s is open", text)
		}
	}
}

// TestWhereACloudAnswersItsMachinesIsClosed: what answers there takes whoever asks for
// the machine itself, and some of it gives him the credentials of the machine.
// An allowance of the range around it opens none of it.
func TestWhereACloudAnswersItsMachinesIsClosed(t *testing.T) {
	around := slices.Concat(private, ranges("100.64.0.0/10", "192.0.0.0/24"))
	for cloud, address := range map[string]string{
		"AWS, Azure, Google, Oracle, DigitalOcean, Hetzner and OpenStack": "169.254.169.254",
		"the containers of AWS":     "169.254.170.2",
		"the time server of AWS":    "169.254.169.123",
		"the machine's host, Azure": "168.63.129.16",
		"Alibaba":                   "100.100.100.200",
		"Volcengine and BytePlus":   "100.96.0.96",
		"UCloud":                    "100.80.80.80",
		"Tencent":                   "169.254.0.23",
		"Oracle, in its old form":   "192.0.0.192",
	} {
		for _, open := range []bool{false, true} {
			if machine(open).reach(t, nil, around).Allows(netip.MustParseAddr(address)) {
				t.Errorf("a job reaches %s, of %s, and that private networks are open is %t", address, cloud, open)
			}
		}
	}
}
