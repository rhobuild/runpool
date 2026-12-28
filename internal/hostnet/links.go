// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
)

// Link is an interface of the machine.
type Link struct {
	Name string
	// Kind is what the kernel calls it, such as Dummy or "bridge". It is empty where the kernel
	// says none, as of a card or of loopback, also when the link is a port of a bridge.
	Kind string
	// Hardware is its address on its own link, such as "02:42:ac:11:00:02". It is empty where the
	// link has none, as a tunnel does.
	Hardware string
}

// Dummy is the kind of a link that throws away whatever is sent by it.
const Dummy = "dummy"

// Links gives every interface of the machine, up or down, by its number. The kind is what the
// kernel made, whatever was asked of it. The answer is whole or it is an error, and that there
// is no link is one: each machine has loopback. As Read, it is of Linux alone.
func Links(ctx context.Context) (map[int]Link, error) { return links(ctx, open) }

const (
	aLink    = 16
	askLinks = 18

	sizeOfLink = 16

	familyNone = 0 // A link has none.

	linkHardware = 1
	linkName     = 3
	linkInfo     = 18 // what it is made of, in values of its own

	infoKind = 1
)

// numbered is a link by its number.
type numbered struct {
	number int
	link   Link
}

var ofLinks = list[numbered]{name: "links", question: askLinks, entry: aLink, family: familyNone, fixed: sizeOfLink, read: ofLink}

func links(ctx context.Context, open opener) (map[int]Link, error) {
	return patiently(ctx, open, "the interfaces of the machine", func(s socket) (map[int]Link, error) { return byNumber(s, new(uint32)) })
}

func byNumber(s socket, asked *uint32) (map[int]Link, error) {
	found, err := unchanged(s, ofLinks, asked)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errors.New("the kernel names no interface, not even loopback")
	}
	all := make(map[int]Link, len(found))
	for _, one := range found {
		all[one.number] = one.link
	}
	return all, nil
}

func ofLink(fixed []byte, values map[uint16][]byte) ([]numbered, error) {
	number := int(int32(order.Uint32(fixed[4:])))
	one := Link{Name: cString(values[linkName]), Hardware: net.HardwareAddr(values[linkHardware]).String()}
	if number <= 0 || one.Name == "" {
		return nil, fmt.Errorf("one of them has the number %d and the name %q", number, one.Name)
	}
	info, err := attributes(values[linkInfo])
	if err != nil {
		return nil, fmt.Errorf("what %s is: %w", one.Name, err)
	}
	one.Kind = cString(info[infoKind])
	return []numbered{{number, one}}, nil
}

// cString reads a name, which the kernel ends with a zero.
func cString(value []byte) string {
	name, _, _ := bytes.Cut(value, []byte{0})
	return string(name)
}
