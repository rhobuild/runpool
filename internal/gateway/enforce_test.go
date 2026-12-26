// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/rules"
)

// docker is what the engine has in the table of a container before anything of ours.
const docker = ":DOCKER_OUTPUT - [0:0]\n:POSTROUTING ACCEPT [3:180]\n-A DOCKER_OUTPUT -d 127.0.0.11/32 -p udp -m udp --dport 53 -j DNAT --to-destination 127.0.0.11:41234\n"

// kernel keeps the rules that it is given and tells them as the programs of iptables do, and
// may spoil what it keeps.
type kernel struct {
	spoil  func(string) string
	kept   map[string]string // the lines of a table, by its family and its name
	given  []string          // the name of each table that was written, and the chains that it makes
	broken string
}

func newKernel() *kernel {
	return &kernel{spoil: func(text string) string { return text }, kept: map[string]string{"iptables nat": docker, "iptables mangle": ":FORWARD ACCEPT [9:900]\n"}}
}

func (k *kernel) run(_ context.Context, input, name string, arguments ...string) (string, error) {
	if name == k.broken {
		return "", errors.New("it broke")
	}
	if family, saves := strings.CutSuffix(name, "-save"); saves {
		return "# a remark\n*" + arguments[1] + "\n" + told(k.kept[family+" "+arguments[1]]) + "COMMIT\n", nil
	}
	head, body, _ := strings.Cut(strings.TrimSuffix(input, "COMMIT\n"), "\n")
	table := strings.TrimSuffix(name, "-restore") + " " + strings.TrimPrefix(head, "*")
	var stays, chains []string
	var there []string // the chains that a jump may go to
	if slices.Contains(arguments, "--noflush") {
		for line := range strings.Lines(k.kept[table]) {
			there = append(there, chain(line))
		}
	}
	for line := range strings.Lines(body) {
		if strings.HasPrefix(line, ":") {
			chains, there = append(chains, chain(line)), append(there, chain(line))
		}
		// iptables-restore reads line after line, and looks for the chain when it meets the jump.
		if to := rules.Read(line).Target; to != "" && !slices.Contains(targets, to) && !slices.Contains(there, to) {
			return "", fmt.Errorf("Chain '%s' does not exist", to)
		}
	}
	if slices.Contains(arguments, "--noflush") {
		for line := range strings.Lines(k.kept[table]) {
			if !slices.Contains(chains, chain(line)) { // One that is named again begins empty.
				stays = append(stays, line)
			}
		}
	}
	k.given = append(k.given, table+": "+strings.Join(chains, " "))
	k.kept[table] = strings.Join(stays, "") + k.spoil(body)
	return "", nil
}

// targets are where a rule may send a packet that are no chain.
var targets = []string{"ACCEPT", "DROP", "REJECT", "MASQUERADE", "TCPMSS", "DNAT"}

// chain is the name of the chain that a line makes, or that its rule is of.
func chain(line string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(line, ":"), "-A "), " ")
	return name
}

// told gives a table as iptables-save does, whatever the order in which it was given: the
// chains first, those of the kernel before the others by their names, each with what it has
// counted, and then the rules of each chain.
func told(kept string) string {
	var chains, all []string
	for line := range strings.Lines(kept) {
		if strings.HasPrefix(line, ":") {
			chains = append(chains, strings.Replace(line, "[0:0]", "[12:720]", 1))
		} else {
			all = append(all, line)
		}
	}
	last := func(line string) int { return slices.Index([]string{"OUTPUT", "FORWARD", "INPUT"}, chain(line)) }
	for _, lines := range [][]string{chains, all} {
		slices.SortStableFunc(lines, func(a, b string) int {
			return cmp.Or(cmp.Compare(last(b), last(a)), strings.Compare(chain(a), chain(b)))
		})
	}
	return strings.Join(append(chains, all...), "")
}

func ours(p Policy) []table { return tables(p, links, []netip.Addr{netip.MustParseAddr("10.9.9.9")}) }

func TestRulesThatAreNotThereAreNotInForce(t *testing.T) {
	change := func(from, to string) func(string) string {
		return func(text string) string { return strings.Replace(text, from, to, 1) }
	}
	for _, test := range []struct {
		name   string
		spoil  func(string) string
		broken string
		force  bool
	}{
		{"all are kept", change("", ""), "", true},
		{"a refusal is lost", change("-A POLICY -d 51.3.4.5/32 -i eth1 -j REJECT --reject-with icmp-admin-prohibited\n", ""), "", false},
		{"a refusal is of another kind", change("icmp-admin-prohibited", "icmp-port-unreachable"), "", false},
		{"the limit is another", change("--connlimit-above 1024", "--connlimit-above 10240"), "", false},
		{"a policy lets pass", change("FORWARD DROP [0:0]\n:OUTPUT DROP [0:0]\n:OPEN", "FORWARD ACCEPT [0:0]\n:OUTPUT DROP [0:0]\n:OPEN"), "", false},
		{"a rule more", change("-A FORWARD -j POLICY\n", "-A FORWARD -j ACCEPT\n-A FORWARD -j POLICY\n"), "", false},
		{"a rule more at the end", change("-A FORWARD -j OPEN\n", "-A FORWARD -j OPEN\n-A FORWARD -j ACCEPT\n"), "", false},
		{"two rules change places", change("-A FORWARD -j POLICY\n-A FORWARD -j OPEN\n", "-A FORWARD -j OPEN\n-A FORWARD -j POLICY\n"), "", false},
		{"a chain more", change(":OPEN - [0:0]\n", ":OPEN - [0:0]\n:MORE - [0:0]\n"), "", false},
		{"IPv6 lets pass", func(text string) string {
			if !strings.Contains(text, "-A") {
				return strings.Replace(text, ":FORWARD DROP", ":FORWARD ACCEPT", 1)
			}
			return text
		}, "", false},
		{"no translation", change("-j MASQUERADE", "-j ACCEPT"), "", false},
		{"no size", change("-j TCPMSS", "-j ACCEPT"), "", false},
		{"IPv6 cannot be written", change("", ""), "ip6tables-restore", false},
		{"IPv4 cannot be read", change("", ""), "iptables-save", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			k := newKernel()
			k.spoil, k.broken = test.spoil, test.broken
			if err := install(t.Context(), k.run, ours(policy())); (err == nil) != test.force {
				t.Errorf("the error is %v", err)
			}
		})
	}
}

func TestNothingPassesBeforeItIsJudged(t *testing.T) {
	k := newKernel()
	if err := install(t.Context(), k.run, ours(policy())); err != nil {
		t.Fatal(err)
	}
	want := []string{"ip6tables filter: INPUT FORWARD OUTPUT", "iptables filter: INPUT FORWARD OUTPUT OPEN POLICY", "iptables mangle: ", "iptables nat: "}
	if !slices.Equal(k.given, want) {
		t.Errorf("the tables were written as %q", k.given)
	}
	if !strings.Contains(k.kept["iptables nat"], "DOCKER_OUTPUT") {
		t.Error("the rules of Docker are gone")
	}
}

// TestAnotherPolicyChangesItsOwnChainAlone: the number of the connections of the job is in
// a rule of another one, and would begin at none with it.
func TestAnotherPolicyChangesItsOwnChainAlone(t *testing.T) {
	k := newKernel()
	if err := install(t.Context(), k.run, ours(policy())); err != nil {
		t.Fatal(err)
	}
	k.given = nil
	if err := renew(t.Context(), k.run, renewal(policy(), links), ours(policy())); err != nil || len(k.given) > 0 {
		t.Errorf("the same policy ends with %v and writes %q", err, k.given)
	}
	stricter := policy()
	stricter.Allowed = nil
	if err := renew(t.Context(), k.run, renewal(stricter, links), ours(stricter)); err != nil || !slices.Equal(k.given, []string{"iptables filter: POLICY"}) {
		t.Errorf("a stricter policy ends with %v and writes %q", err, k.given)
	}
	if strings.Contains(k.kept["iptables filter"], "-A POLICY -d 10.7.0.0/16") {
		t.Error("what the profile allowed is open")
	}
}

func TestAPolicyThatIsNotInForceIsAnError(t *testing.T) {
	for name, spoil := range map[string]func(*kernel){
		"it cannot be written": func(k *kernel) { k.broken = "iptables-restore" },
		"it cannot be read":    func(k *kernel) { k.broken = "iptables-save" },
		"it is not kept":       func(k *kernel) { k.spoil = func(string) string { return "" } },
		"another chain is not as it was": func(k *kernel) {
			k.kept["iptables filter"] = strings.Replace(k.kept["iptables filter"], "-A FORWARD -j POLICY\n", "", 1)
		},
		"nothing is translated": func(k *kernel) { k.kept["iptables nat"] = docker },
	} {
		k := newKernel()
		if err := install(t.Context(), k.run, ours(policy())); err != nil {
			t.Fatal(err)
		}
		spoil(k)
		other := policy()
		other.Denied = nil
		if err := renew(t.Context(), k.run, renewal(other, links), ours(other)); err == nil {
			t.Errorf("%s: it is said to be in force", name)
		}
	}
}
