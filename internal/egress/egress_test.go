// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestWhoeverRefusesIsAskedInHisOrder(t *testing.T) {
	reach := Reach{
		Denied:  ranges("10.0.5.0/24", "8.8.8.8/32"),
		Allowed: ranges("10.0.0.0/16", "169.254.169.254/32", "8.8.8.0/24"),
		Closed:  slices.Concat(always, ranges("51.15.7.0/24")),
	}
	for address, want := range map[string]bool{
		"1.1.1.1":          true,  // the internet
		"10.0.4.10":        true,  // a closed range that the profile opens
		"10.0.5.10":        false, // of that, what the operator refuses to all
		"10.1.0.1":         false, // closed, beside what is open
		"169.254.169.254":  true,  // one address, by its name
		"169.254.169.253":  false,
		"8.8.8.8":          false, // refused by the operator on the internet
		"8.8.8.9":          true,
		"51.15.7.9":        false, // the network of the machine
		"2606:4700::1111":  false,
		"::ffff:10.0.4.10": false,
		"::ffff:1.1.1.1":   false,
		"fd00:ec2::254":    false,
		"255.255.255.255":  false,
		"239.255.255.250":  false,
		"127.0.0.11":       false,
		"0.0.0.0":          false,
		"168.63.129.16":    false,
		"168.63.129.17":    true,
		"192.168.255.255":  false,
		"192.169.0.0":      true,
		"172.15.255.255":   true,
		"172.31.255.255":   false,
		"100.127.255.255":  false,
		"100.128.0.0":      true,
		"223.255.255.255":  true,
		"198.19.255.255":   false,
		"9.255.255.255":    true,
		"fe80::1%eth0":     false,
	} {
		if got := reach.Allows(netip.MustParseAddr(address)); got != want {
			t.Errorf("that a job reaches %s is %t", address, got)
		}
	}
	if (Reach{}).Allows(netip.Addr{}) {
		t.Error("a job reaches an address that is none")
	}
}

func TestAnAllowanceOpensWhatItsAuthorNames(t *testing.T) {
	denied := ranges("10.0.0.0/16", "172.16.5.5/32")
	for text, wrong := range map[string]string{
		"10.1.0.0/16":        "",
		"10.0.0.0/8":         "", // holds a denied range, which stays denied
		"172.16.5.0/24":      "",
		"192.168.0.0/16":     "",
		"169.254.169.254/32": "",
		"168.63.129.16/32":   "",
		"0.0.0.0/8":          "", // of which only the first address is nowhere
		"1.1.1.0/24":         "", // is open already
		"10.0.0.0/16":        "10.0.0.0/16 is denied",
		"10.0.7.0/24":        "10.0.0.0/16 is denied",
		"172.16.5.5/32":      "172.16.5.5/32 is denied",
		"0.0.0.0/0":          "one address of it at a time",
		"8.0.0.0/6":          "the whole of 10.0.0.0/8",
		"168.63.129.16/31":   "the whole of 168.63.129.16/32",
		"192.0.0.0/22":       "the whole of 192.0.0.0/24",
		"169.254.0.0/16":     "one address of it at a time",
		"169.254.169.254/31": "one address of it at a time",
		"169.254.170.0/24":   "one address of it at a time",
		"169.0.0.0/8":        "one address of it at a time",
		"127.0.0.1/32":       "no connection reaches 127.0.0.0/8",
		"224.0.0.0/4":        "no connection reaches 224.0.0.0/4",
		"255.255.255.255/32": "no connection reaches 255.255.255.255/32",
		"0.0.0.0/32":         "no connection reaches 0.0.0.0/32",
	} {
		err := CheckAllowance(netip.MustParsePrefix(text), denied)
		if (err != nil) != (wrong != "") || err != nil && !strings.Contains(err.Error(), wrong) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestAReachIsJudgedWhole(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*Reach)
		wrong  string
	}{
		"a good one":                     {func(*Reach) {}, ""},
		"none closed":                    {func(r *Reach) { r.Closed = nil }, "closes nothing"},
		"IPv6 closed":                    {func(r *Reach) { r.Closed = append(r.Closed, ranges("fd00::/8")...) }, "fd00::/8 is no range of IPv4"},
		"IPv4 written as IPv6 allowed":   {func(r *Reach) { r.Allowed = ranges("::ffff:10.1.0.0/112") }, "is no range of IPv4"},
		"an address in place of a range": {func(r *Reach) { r.Denied = ranges("10.0.5.10/24") }, "10.0.5.0/24"},
		"every address":                  {func(r *Reach) { r.Allowed, r.Denied = nil, ranges("0.0.0.0/0") }, "is every address"},
		"one that is no range":           {func(r *Reach) { r.Denied = []netip.Prefix{{}} }, "no range of IPv4"},
		"an allowance that is denied":    {func(r *Reach) { r.Allowed = ranges("10.0.5.8/32") }, "10.0.5.0/24 is denied"},
	} {
		t.Run(name, func(t *testing.T) {
			reach := Reach{Denied: ranges("10.0.5.0/24"), Allowed: ranges("10.0.0.0/16"), Closed: always}
			test.change(&reach)
			if err := reach.Check(); (err != nil) != (test.wrong != "") || err != nil && !strings.Contains(err.Error(), test.wrong) {
				t.Errorf("%v", err)
			}
		})
	}
}
