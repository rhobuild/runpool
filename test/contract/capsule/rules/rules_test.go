// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rules

import (
	"errors"
	"strings"
	"testing"
)

const example = `# written by one program
*nat
:PREROUTING ACCEPT [12:720]
:DOCKER - [0:0]
:DOCKER_OUTPUT - [0:0]
-A PREROUTING -m addrtype --dst-type LOCAL -j DOCKER
-A PREROUTING -d 127.0.0.11/32 -j DOCKER_OUTPUT
-A DOCKER_OUTPUT -p tcp -j DNAT --to-destination 127.0.0.11:41234
COMMIT
*filter
:FORWARD DROP [0:0]
-A FORWARD -s 10.0.0.0/8 -i eth0 -j DROP
-A FORWARD ! -i eth0 -o eth1 -p tcp -m tcp --dport 80 -j ACCEPT
COMMIT
`

func parse(t *testing.T, text string) Set {
	t.Helper()
	set, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestDifferencesAreFound(t *testing.T) {
	for _, test := range []struct {
		name, from, to string
		differ         bool
	}{
		{"nothing", "", "", false},
		{"a counter", "[12:720]", "[99:9999]", false},
		{"a remark", "one program", "another program", false},
		{"a policy", "FORWARD DROP", "FORWARD ACCEPT", true},
		{"an option", "--dport 80", "--dport 81", true},
		{"a rule less", "-A FORWARD -s 10.0.0.0/8 -i eth0 -j DROP\n", "", true},
		{"a chain more", ":FORWARD", ":INPUT ACCEPT [0:0]\n:FORWARD", true},
		{"the order of two rules", "-A FORWARD -s 10.0.0.0/8 -i eth0 -j DROP\n-A FORWARD ! -i eth0 -o eth1 -p tcp -m tcp --dport 80 -j ACCEPT\n",
			"-A FORWARD ! -i eth0 -o eth1 -p tcp -m tcp --dport 80 -j ACCEPT\n-A FORWARD -s 10.0.0.0/8 -i eth0 -j DROP\n", true},
		{"the table of a chain", "*filter", "*mangle", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			other := parse(t, strings.Replace(example, test.from, test.to, 1))
			for _, found := range [][]string{Differences(parse(t, example), other), Differences(other, parse(t, example))} {
				if (len(found) > 0) != test.differ {
					t.Errorf("the differences are %q", found)
				}
			}
		})
	}
}

func TestATextThatIsNotWholeIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"it was cut":               strings.TrimSuffix(example, "COMMIT\n"),
		"a rule with no table":     "-A FORWARD -j DROP\n",
		"a rule of no known chain": "*filter\n-A FORWARD -j DROP\nCOMMIT\n",
		"a chain that comes twice": "*filter\n:INPUT DROP [0:0]\n:INPUT DROP [0:0]\nCOMMIT\n",
		"a table inside another":   "*filter\n*nat\nCOMMIT\n",
		"an end with no table":     "COMMIT\n",
		"a line of another kind":   "*filter\n-I FORWARD -j DROP\nCOMMIT\n",
	} {
		if set, err := Parse(text); err == nil {
			t.Errorf("%s: it was read as %v", name, set.Names())
		}
	}
}

func TestChainsAreLeftOutWithTheirJumps(t *testing.T) {
	left := parse(t, example).Without("DOCKER_OUTPUT")
	if left["nat DOCKER_OUTPUT"] != nil || len(left["nat PREROUTING"].Rules) != 1 || left.Rules() != 3 {
		t.Errorf("%v with %d rules", left.Names(), left.Rules())
	}
}

func TestAShapeIsTheSameHoweverItIsWritten(t *testing.T) {
	for _, test := range []struct {
		name, one, other string
		same             bool
	}{
		{"an address and its range", "-s 10.1.2.3 -j DROP", "-s 10.1.2.3/32 -j DROP", true},
		{"the order of the options", "-i eth0 -s 10.0.0.0/8 -j DROP", "-s 10.0.0.0/8 -i eth0 -j DROP", true},
		{"a negation", "! -i eth0 -j DROP", "-i eth0 -j DROP", false},
		{"another target", "-s 10.0.0.0/8 -j DROP", "-s 10.0.0.0/8 -j ACCEPT", false},
		{"another side", "-s 10.0.0.0/8 -j DROP", "-d 10.0.0.0/8 -j DROP", false},
		{"another protocol", "-p tcp -j DROP", "-p udp -j DROP", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			text := func(rule string) Set {
				return parse(t, "*filter\n:FORWARD DROP [0:0]\n-A FORWARD "+rule+"\nCOMMIT\n")
			}
			if wrong := Misplaced(text(test.one), text(test.other)); (len(wrong) == 0) != test.same {
				t.Errorf("%q", wrong)
			}
		})
	}
}

// TestTwoTextsAreTheSame: what a program lost, or wrote in another way, is told by the
// name of its chain.
func TestTwoTextsAreTheSame(t *testing.T) {
	const lost = "-A FORWARD -s 10.0.0.0/8 -i eth0 -j DROP\n"
	for _, test := range []struct {
		name, from, to string
		names          []string
		says           string
	}{
		{name: "nothing differs", names: []string{"eth0", "10.0.0.0/8", "DROP"}},
		{name: "a port of the resolver of the machine", from: ":41234", to: ":51234"},
		{name: "the second lost a rule", from: lost, says: "filter FORWARD: rule 1 is"},
		{name: "a policy is another", from: "FORWARD DROP", to: "FORWARD ACCEPT", says: "filter FORWARD: the policy is DROP and ACCEPT"},
		{name: "the second was cut", from: "COMMIT\n*filter", to: "*filter", says: "the second: line"},
		{name: "both lost a rule", names: []string{"eth0", "eth9"}, says: "nothing in the first is for eth9"},
		{name: "a name is only the beginning of another", names: []string{"eth"}, says: "nothing in the first is for eth"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := Same(example, strings.Replace(example, test.from, test.to, 1), test.names...)
			if (err == nil) != (test.says == "") || err != nil && !strings.HasPrefix(err.Error(), test.says) {
				t.Errorf("it says %v, and not %q", err, test.says)
			}
		})
	}
	const closed = "*filter\n:FORWARD DROP [0:0]\nCOMMIT\n"
	if err := errors.Join(Same("", ""), Same(closed, closed, "DROP")); err != nil {
		t.Errorf("no rule, and nobody asks for one: %v", err)
	}
	if err := Same("", "", "DROP"); err == nil {
		t.Error("two empty texts have what they have to")
	}
}

func FuzzParse(f *testing.F) {
	f.Add(example)
	f.Add("*filter\n:INPUT DROP\n-A INPUT\nCOMMIT")
	f.Fuzz(func(t *testing.T, text string) {
		set, err := Parse(text)
		if err != nil {
			return
		}
		if found := Differences(set, set); len(found) > 0 {
			t.Errorf("it differs from itself: %q", found)
		}
		if found := Misplaced(set, set); len(found) > 0 {
			t.Errorf("its shapes differ from themselves: %q", found)
		}
		_ = set.Without("DOCKER")
	})
}
