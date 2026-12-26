// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rules

import (
	"fmt"
	"net/netip"
	"strings"
)

// Shape is the part of a rule that every version writes in the same way: whom
// it is about and where it sends him. The options of its matches are asked
// for with iptables --check, which knows their order.
type Shape struct {
	From, To, In, Out, Protocol, Target string
}

// Read takes the shape out of a rule. A negation stays with its value.
func Read(rule string) Shape {
	var shape Shape
	fields := strings.Fields(rule)
	not := ""
	for at := 0; at < len(fields); at++ {
		into := map[string]*string{
			"-s": &shape.From, "-d": &shape.To, "-i": &shape.In, "-o": &shape.Out,
			"-p": &shape.Protocol, "-j": &shape.Target, "-g": &shape.Target,
		}[fields[at]]
		if into != nil && at+1 < len(fields) {
			at++
			*into = not + fields[at]
		}
		not = ""
		if fields[at] == "!" {
			not = "! "
		}
	}
	shape.From, shape.To = whole(shape.From), whole(shape.To)
	return shape
}

// whole writes one address as the range that it is.
func whole(address string) string {
	if one, err := netip.ParseAddr(address); err == nil {
		return netip.PrefixFrom(one, one.BitLen()).String()
	}
	return address
}

// Misplaced says where a set does not hold, in the same places, the rules of
// the wanted one by their shape. It is what a program asks after it wrote.
func Misplaced(want, got Set) []string {
	return Differences(want.shapes(), got.shapes())
}

func (s Set) shapes() Set {
	all := make(Set)
	for name, chain := range s {
		shapes := &Chain{Policy: chain.Policy}
		for _, rule := range chain.Rules {
			shapes.Rules = append(shapes.Rules, fmt.Sprintf("%+v", Read(rule)))
		}
		all[name] = shapes
	}
	return all
}
