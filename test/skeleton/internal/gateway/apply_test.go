// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// kernel keeps the rules that it is given, as the programs of iptables do,
// and may spoil what it keeps.
type kernel struct {
	spoil  func(string) string
	kept   map[string]string
	order  []string
	broken string
}

func (k *kernel) run(_ context.Context, input, name string, arguments ...string) (string, error) {
	if name == k.broken {
		return "", errors.New("it broke")
	}
	family := strings.TrimSuffix(strings.TrimSuffix(name, "-restore"), "-save")
	switch {
	case strings.HasSuffix(name, "-restore"):
		table, _, _ := strings.Cut(input, "\n")
		k.order = append(k.order, family+" "+table)
		k.kept[family+" "+table] = k.spoil(input)
	case strings.HasSuffix(name, "-save"):
		return k.kept[family+" *"+arguments[1]], nil
	default:
		rule := "-A " + strings.Join(arguments[slices.Index(arguments, "--check")+1:], " ") + "\n"
		if !strings.Contains(k.kept[family+" *"+arguments[1]], rule) {
			return "", errors.New("it is not there")
		}
	}
	return "", nil
}

func TestRulesThatAreNotThereAreNotInForce(t *testing.T) {
	same := func(text string) string { return text }
	change := func(from, to string) func(string) string {
		return func(text string) string { return strings.Replace(text, from, to, 1) }
	}
	for _, test := range []struct {
		name   string
		spoil  func(string) string
		broken string
		force  bool
	}{
		{"all are kept", same, "", true},
		{"a refusal is lost", change("-A FORWARD -d 10.3.4.5/32 -i eth1 -j REJECT --reject-with icmp-admin-prohibited\n", ""), "", false},
		{"a refusal is of another kind", change("icmp-admin-prohibited", "icmp-port-unreachable"), "", false},
		{"the limit is another", change("--connlimit-above 16", "--connlimit-above 160"), "", false},
		{"a policy lets pass", change(":FORWARD DROP", ":FORWARD ACCEPT"), "", false},
		{"a rule more", change("-A FORWARD -j OPEN\n", "-A FORWARD -j ACCEPT\n-A FORWARD -j OPEN\n"), "", false},
		{"IPv6 lets pass", func(text string) string {
			if text == Six() {
				return strings.Replace(text, ":FORWARD DROP", ":FORWARD ACCEPT", 1)
			}
			return text
		}, "", false},
		{"no translation", change("-j MASQUERADE", "-j ACCEPT"), "", false},
		{"no size", change("-j TCPMSS", "-j ACCEPT"), "", false},
		{"IPv6 cannot be written", same, "ip6tables-restore", false},
		{"IPv4 cannot be read", same, "iptables-save", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			k := &kernel{spoil: test.spoil, kept: make(map[string]string), broken: test.broken}
			err := Apply(t.Context(), k.run, policy(), links, []netip.Addr{netip.MustParseAddr("10.9.9.9")})
			if (err == nil) != test.force {
				t.Errorf("the error is %v", err)
			}
		})
	}
}

func TestNothingPassesBeforeItIsJudged(t *testing.T) {
	k := &kernel{spoil: func(text string) string { return text }, kept: make(map[string]string)}
	if err := Apply(t.Context(), k.run, policy(), links, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ip6tables *filter", "iptables *filter", "iptables *mangle", "iptables *nat"}; !slices.Equal(k.order, want) {
		t.Errorf("the tables were written as %q", k.order)
	}
}
