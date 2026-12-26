// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"syscall"
	"testing"
)

func TestTheRouteIsAskedForWhole(t *testing.T) {
	message := defaultRoute(netip.MustParseAddr("10.1.0.2"))
	parsed, err := syscall.ParseNetlinkMessage(message)
	if err != nil || len(parsed) != 1 {
		t.Fatalf("%d messages, %v", len(parsed), err)
	}
	header := parsed[0].Header
	// EXCL: a route that is there already is not passed over in silence.
	const flags = syscall.NLM_F_REQUEST | syscall.NLM_F_ACK | syscall.NLM_F_CREATE | syscall.NLM_F_EXCL
	if int(header.Len) != len(message) || header.Type != syscall.RTM_NEWROUTE || header.Flags != flags {
		t.Errorf("the header is %+v", header)
	}
	want := [syscall.SizeofRtMsg]byte{
		0: syscall.AF_INET, 4: syscall.RT_TABLE_MAIN, 5: syscall.RTPROT_STATIC, 6: syscall.RT_SCOPE_UNIVERSE, 7: syscall.RTN_UNICAST,
	}
	if got := parsed[0].Data[:syscall.SizeofRtMsg]; string(got) != string(want[:]) {
		t.Errorf("the route is %v", got)
	}
	attributes, err := syscall.ParseNetlinkRouteAttr(&parsed[0])
	if err != nil || len(attributes) != 1 {
		t.Fatalf("%d attributes, %v", len(attributes), err)
	}
	one := attributes[0]
	if one.Attr.Type != syscall.RTA_GATEWAY || string(one.Value) != string([]byte{10, 1, 0, 2}) {
		t.Errorf("it goes by %v", one)
	}
}

// TestAServerOfNamesThatWasNotWrittenIsAnError, on a file that is always full.
func TestAServerOfNamesThatWasNotWrittenIsAnError(t *testing.T) {
	if err := resolve("/dev/full", netip.MustParseAddr("10.1.0.2")); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("the error is %v", err)
	}
}

// TestALimitThatWasNotWrittenIsAnError, on the same file and on none.
func TestALimitThatWasNotWrittenIsAnError(t *testing.T) {
	for path, want := range map[string]error{"/dev/full": syscall.ENOSPC, "/none/file": syscall.ENOENT} {
		if err := writeFile(path, "+memory"); !errors.Is(err, want) {
			t.Errorf("the error of %s is %v", path, err)
		}
	}
}

func TestTheKernelsAnswerIsRead(t *testing.T) {
	answer := func(kind uint16, number int32) []byte {
		out := binary.NativeEndian.AppendUint32(nil, syscall.NLMSG_HDRLEN+4)
		out = binary.NativeEndian.AppendUint16(out, kind)
		out = append(out, make([]byte, 10)...)
		return binary.NativeEndian.AppendUint32(out, uint32(number))
	}
	if err := acknowledged(answer(syscall.NLMSG_ERROR, 0)); err != nil {
		t.Errorf("a yes is %v", err)
	}
	if err := acknowledged(answer(syscall.NLMSG_ERROR, -int32(syscall.EPERM))); !errors.Is(err, syscall.EPERM) {
		t.Errorf("a no is %v", err)
	}
	if err := acknowledged(answer(syscall.NLMSG_NOOP, 0)); err == nil {
		t.Error("no answer is a yes")
	}
}

// TestARefusedRouteIsAnError, with an address that no route goes by: the kernel
// refuses it to root too, so that nobody's machine is changed.
func TestARefusedRouteIsAnError(t *testing.T) {
	var refused syscall.Errno
	if err := route(netip.IPv4Unspecified()); !errors.As(err, &refused) {
		t.Errorf("the error is %v", err)
	}
}
