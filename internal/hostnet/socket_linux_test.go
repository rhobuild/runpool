// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestThisMachineIsRead: each address that the standard library gives, and each route that
// /proc shows, is in the answer. No test changes the machine that it runs on.
func TestThisMachineIsRead(t *testing.T) {
	before, err := Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	addresses, routes := addressesOfNet(t), routesOfProc(t)
	after, err := Read(t.Context()) // for what came meanwhile
	if err != nil {
		t.Fatal(err)
	}
	own, others := slices.Concat(before.Own, after.Own), slices.Concat(before.Others, after.Others)
	for _, one := range append(addresses, netip.MustParsePrefix("127.0.0.1/32")) {
		if !slices.Contains(own, one) {
			t.Errorf("the address %s is not in %s", one, own)
		}
	}
	for _, one := range routes {
		if !slices.Contains(others, one) {
			t.Errorf("the route to %s is not in %s", one, others)
		}
	}
}

func addressesOfNet(t *testing.T) (all []netip.Prefix) {
	found, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range found {
		if address := netip.MustParsePrefix(one.String()).Addr(); address.Is4() {
			all = append(all, netip.PrefixFrom(address, 32))
		}
	}
	return all
}

// routesOfProc reads the main table, whose addresses are numbers of this machine's order. It
// leaves out a default route, also one in pieces. The flags are not of the way: they mark a
// range of one address, which may be a piece as any other.
func routesOfProc(t *testing.T) (all []netip.Prefix) {
	text, err := os.ReadFile("/proc/net/route")
	if err != nil {
		t.Fatal(err)
	}
	ways := map[string][]netip.Prefix{}
	for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n")[1:] {
		fields := strings.Fields(line)
		var read [2][4]byte
		for i, at := range []int{1, 7} { // where it leads, and its mask
			number, err := strconv.ParseUint(fields[at], 16, 32)
			if err != nil {
				t.Fatal(err)
			}
			order.PutUint32(read[i][:], uint32(number))
			fields[at] = ""
		}
		fields[3] = ""
		bits, _ := net.IPMask(read[1][:]).Size()
		way := strings.Join(fields, " ")
		ways[way] = append(ways[way], netip.PrefixFrom(netip.AddrFrom4(read[0]), bits))
	}
	for _, ranges := range ways {
		all = append(all, apart(once(ranges))...)
	}
	return all
}

func TestAPartThatDoesNotFitIsAnError(t *testing.T) {
	narrow := func(ctx context.Context, groups uint32) (socket, error) {
		s, err := open(ctx, groups)
		if n, ok := s.(*netlink); ok {
			n.room = n.room[:40]
		}
		return s, err
	}
	if got, err := read(t.Context(), narrow); !errors.Is(err, errLost) {
		t.Errorf("it reads %v, %v", got, err)
	}
}

// TestTheKernelIsAskedForTheNewsWithNoCapability: it says of the socket of a hearing that it
// is in each of the five groups. A piece of real news would need a change of the machine.
func TestTheKernelIsAskedForTheNewsWithNoCapability(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var hears *netlink
	listen := func(ctx context.Context, groups uint32) (socket, error) {
		s, err := open(ctx, groups)
		hears, _ = s.(*netlink)
		return s, err
	}
	calls := 0
	err := hear(ctx, listen, func() {
		calls++
		if got := groupsOf(t, hears); got != news {
			t.Errorf("it is in the groups %b", got)
		}
		cancel()
	})
	if err != nil || calls != 1 {
		t.Errorf("there are %d calls, and it ends with %v", calls, err)
	}
}

// groupsOf asks the kernel which groups a socket is in.
func groupsOf(t *testing.T, n *netlink) uint32 {
	t.Helper()
	var name syscall.Sockaddr
	var err error
	closed := n.raw.Control(func(number uintptr) { name, err = syscall.Getsockname(int(number)) })
	kernel, ok := name.(*syscall.SockaddrNetlink)
	if closed != nil || err != nil || !ok {
		t.Fatalf("the kernel does not say what the socket is: %v, %v, %v", name, err, closed)
	}
	return kernel.Groups
}
