// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
)

// The form of the messages, which linux/netlink.h and linux/rtnetlink.h give. It is written
// here and not taken from syscall, which has it on Linux alone, so that every system runs
// what reads it.
const (
	sizeOfHeader    = 16
	sizeOfAttribute = 4 // what stands before its value

	kindNothing = 1
	kindError   = 2
	kindDone    = 3

	flagRequest     = 0x1
	flagWhole       = 0x300 // the question is for a whole list
	flagInterrupted = 0x10  // the list changed between two of its parts
)

// order is that of the machine, since the kernel is on it.
var order = binary.NativeEndian

// message is one of the messages of a part, without what is not read here.
type message struct {
	kind, flags uint16
	sequence    uint32
	body        []byte
}

// messages takes a part of an answer to pieces. A length that is not true is an error: what
// stands after it would be lost with no word.
func messages(part []byte) ([]message, error) {
	var all []message
	for len(part) > 0 {
		if len(part) < sizeOfHeader {
			return nil, fmt.Errorf("%d bytes are left, which hold no message", len(part))
		}
		size := order.Uint32(part)
		if size < sizeOfHeader || uint64(size) > uint64(len(part)) {
			return nil, fmt.Errorf("a message says that it has %d bytes, where %d are left", size, len(part))
		}
		all = append(all, message{
			kind: order.Uint16(part[4:]), flags: order.Uint16(part[6:]), sequence: order.Uint32(part[8:]),
			body: part[sizeOfHeader:size],
		})
		part = after(part, int(size))
	}
	return all, nil
}

// attributes takes the values of a message to pieces, by their number.
func attributes(text []byte) (map[uint16][]byte, error) {
	all := map[uint16][]byte{}
	for len(text) > 0 {
		if len(text) < sizeOfAttribute {
			return nil, fmt.Errorf("%d bytes are left, which hold no value", len(text))
		}
		size := int(order.Uint16(text))
		if size < sizeOfAttribute || size > len(text) {
			return nil, fmt.Errorf("a value says that it has %d bytes, where %d are left", size, len(text))
		}
		all[order.Uint16(text[2:])&0x3fff] = text[sizeOfAttribute:size] // The two bits above tell its form.
		text = after(text, size)
	}
	return all, nil
}

// after gives what follows a piece. Each begins at a multiple of four, and the last one may
// end before it.
func after(text []byte, size int) []byte { return text[min((size+3)&^3, len(text)):] }

// failure reads the number with which the kernel refuses a question or ends a list. None is 0.
func failure(body []byte) error {
	if len(body) < 4 {
		return errors.New("the kernel does not say how it ended")
	}
	if number := int32(order.Uint32(body)); number != 0 {
		return syscall.Errno(-number)
	}
	return nil
}
