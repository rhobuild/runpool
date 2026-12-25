// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"os/exec"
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
	if int(header.Len) != len(message) || header.Type != syscall.RTM_NEWROUTE || header.Flags&syscall.NLM_F_ACK == 0 {
		t.Errorf("the header is %+v", header)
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

// The network of a test is not its own, so the kernel refuses the route. That
// it says so is what is asked.
func TestARefusedRouteIsAnError(t *testing.T) {
	if syscall.Geteuid() == 0 {
		t.Skip("root could change the route of this machine")
	}
	if err := Route(netip.MustParseAddr("10.1.0.2")); !errors.Is(err, syscall.EPERM) {
		t.Errorf("the error is %v", err)
	}
}

func TestTheEndOfAProcessIsToldAsAShellTellsIt(t *testing.T) {
	sleep := exec.Command("sleep", "60")
	if err := sleep.Start(); err != nil {
		t.Fatal(err)
	}
	if err := sleep.Process.Signal(terminate); err != nil {
		t.Fatal(err)
	}
	if got := code(sleep.Wait()); got != 128+15 {
		t.Errorf("a process that was asked to end gives %d", got)
	}
	if got := code(exec.Command("false").Run()); got != 1 {
		t.Errorf("false gives %d", got)
	}
	if got := code(nil); got != 0 {
		t.Errorf("a good end gives %d", got)
	}
}
