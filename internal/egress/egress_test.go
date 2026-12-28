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
		"51.15.7.9":        false, // the network of the machine
		"2606:4700::1111":  false,
		"::ffff:10.0.4.10": false,
	} {
		if got := reach.Allows(netip.MustParseAddr(address)); got != want {
			t.Errorf("that a job reaches %s is %t", address, got)
		}
	}
}

func TestAnAllowanceOpensWhatItsAuthorNames(t *testing.T) {
	denied := ranges("10.0.0.0/16")
	for text, wrong := range map[string]string{
		"10.0.0.0/8":         "", // holds a denied range, which stays denied
		"192.168.0.0/16":     "",
		"169.254.169.254/32": "",
		"0.0.0.0/8":          "", // of which only the first address is nowhere
		"10.0.0.0/16":        "10.0.0.0/16 is denied",
		"10.0.7.0/24":        "10.0.0.0/16 is denied",
		"8.0.0.0/6":          "the whole of 10.0.0.0/8",
		"168.63.129.16/31":   "the whole of 168.63.129.16/32",
		"169.254.169.254/31": "one address of it at a time",
		"169.0.0.0/8":        "one address of it at a time",
		"127.0.0.1/32":       "no connection reaches 127.0.0.0/8",
	} {
		err := CheckAllowance(netip.MustParsePrefix(text), denied)
		if (err != nil) != (wrong != "") || err != nil && !strings.Contains(err.Error(), wrong) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestAReachIsJudgedWhole(t *testing.T) {
	for wrong, reach := range map[string]Reach{
		"":                               {Denied: ranges("10.0.5.0/24"), Allowed: ranges("10.0.0.0/16"), Closed: always},
		"closes nothing":                 {Allowed: ranges("10.0.0.0/16")},
		"fd00::/8 is no range of IPv4":   {Closed: ranges("10.0.0.0/8", "fd00::/8")},
		"first address, which is 10.0.5": {Closed: always, Denied: ranges("10.0.5.10/24")},
		"is every address":               {Closed: always, Denied: ranges("0.0.0.0/0")},
		"10.0.5.0/24 is denied":          {Closed: always, Denied: ranges("10.0.5.0/24"), Allowed: ranges("10.0.5.8/32")},
	} {
		if err := reach.Check(); (err != nil) != (wrong != "") || err != nil && !strings.Contains(err.Error(), wrong) {
			t.Errorf("%+v gives %v, want %q", reach, err, wrong)
		}
	}
}
