// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rules

import (
	"errors"
	"fmt"
	"strings"
)

// resolverChains are written into a container by the engine of the machine, for its
// own resolver. No iptables of the container wrote them, and their ports are others in
// every container.
var resolverChains = []string{"DOCKER_OUTPUT", "DOCKER_POSTROUTING"}

// Same says how two texts of iptables-save differ, or nothing when they have the same
// rules. Each of names has to be a value of a rule or a policy of the first: two empty
// texts are the same too, and compare nothing.
func Same(first, second string, names ...string) error {
	one, err := Parse(first)
	if err != nil {
		return fmt.Errorf("the first: %w", err)
	}
	other, err := Parse(second)
	if err != nil {
		return fmt.Errorf("the second: %w", err)
	}
	one, other = one.Without(resolverChains...), other.Without(resolverChains...)
	var wrong []error
	for _, name := range names {
		if !one.speaks(name) {
			wrong = append(wrong, fmt.Errorf("nothing in the first is for %s", name))
		}
	}
	for _, difference := range Differences(one, other) {
		wrong = append(wrong, errors.New(difference))
	}
	return errors.Join(wrong...)
}

// speaks reports whether a rule has this value in one of its options, or a chain has it
// for its policy.
func (s Set) speaks(name string) bool {
	for _, chain := range s {
		if chain.Policy == name {
			return true
		}
		for _, rule := range chain.Rules {
			if strings.Contains(" "+rule+" ", " "+name+" ") {
				return true
			}
		}
	}
	return false
}
