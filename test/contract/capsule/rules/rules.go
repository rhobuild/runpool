// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package rules reads what iptables-save writes and says how two such texts
// differ. Two programs of different versions write the same rules, but not
// the same chains in the same order nor the same counters.
package rules

import (
	"fmt"
	"slices"
	"strings"
)

// Chain is one chain with its rules in their order, which is their meaning.
type Chain struct {
	// Policy is "-" for a chain that is no hook of the kernel.
	Policy string
	Rules  []string
}

// Set is a whole text: the chains by the name of their table and their own,
// as in "filter FORWARD".
type Set map[string]*Chain

// Parse reads the text of iptables-save. A line that it does not understand
// is an error, since a rule that is passed over would be a rule not compared.
func Parse(text string) (Set, error) {
	set := make(Set)
	table := ""
	for number, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		wrong := func(what string) error { return fmt.Errorf("line %d %s: %q", number+1, what, line) }
		switch {
		case line == "" || line[0] == '#':
		case line[0] == '*':
			if table != "" {
				return nil, wrong("opens a table inside another")
			}
			table = line[1:]
		case line == "COMMIT":
			if table == "" {
				return nil, wrong("ends no table")
			}
			table = ""
		case table == "":
			return nil, wrong("is in no table")
		case line[0] == ':':
			fields := strings.Fields(line[1:])
			if len(fields) < 2 {
				return nil, wrong("is no chain")
			}
			name := table + " " + fields[0]
			if set[name] != nil {
				return nil, wrong("names a chain again")
			}
			set[name] = &Chain{Policy: fields[1]}
		case strings.HasPrefix(line, "-A "):
			name, rule, _ := strings.Cut(line[len("-A "):], " ")
			chain := set[table+" "+name]
			if chain == nil {
				return nil, wrong("is a rule of a chain that no line names")
			}
			chain.Rules = append(chain.Rules, rule)
		default:
			return nil, wrong("is nothing that is known")
		}
	}
	if table != "" {
		return nil, fmt.Errorf("the table %s has no end: the text was cut", table)
	}
	return set, nil
}

// Rules counts the rules of all the chains.
func (s Set) Rules() int {
	total := 0
	for _, chain := range s {
		total += len(chain.Rules)
	}
	return total
}

// Names gives the chains in the order of their names.
func (s Set) Names() []string {
	names := make([]string, 0, len(s))
	for name := range s {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Without gives the set without the chains of these names, in any table, and
// without the rules that jump to them.
func (s Set) Without(chains ...string) Set {
	left := make(Set)
	for name, chain := range s {
		if slices.Contains(chains, name[strings.IndexByte(name, ' ')+1:]) {
			continue
		}
		kept := &Chain{Policy: chain.Policy}
		for _, rule := range chain.Rules {
			if !slices.Contains(chains, Read(rule).Target) {
				kept.Rules = append(kept.Rules, rule)
			}
		}
		left[name] = kept
	}
	return left
}

// Differences says, one line for each, what stands in one set and not in the
// other. An empty answer means that they say the same.
func Differences(first, second Set) []string {
	var all []string
	for _, name := range first.Names() {
		if second[name] == nil {
			all = append(all, fmt.Sprintf("%s: a chain of the first alone, with %d rules", name, len(first[name].Rules)))
		}
	}
	for _, name := range second.Names() {
		one, two := first[name], second[name]
		if one == nil {
			all = append(all, fmt.Sprintf("%s: a chain of the second alone, with %d rules", name, len(two.Rules)))
			continue
		}
		if one.Policy != two.Policy {
			all = append(all, fmt.Sprintf("%s: the policy is %s and %s", name, one.Policy, two.Policy))
		}
		for at := range max(len(one.Rules), len(two.Rules)) {
			if a, b := ruleAt(one, at), ruleAt(two, at); a != b {
				all = append(all, fmt.Sprintf("%s: rule %d is %q and %q", name, at+1, a, b))
			}
		}
	}
	return all
}

func ruleAt(chain *Chain, at int) string {
	if at < len(chain.Rules) {
		return chain.Rules[at]
	}
	return ""
}
