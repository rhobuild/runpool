// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
)

// longest is the room for a part. The kernel makes its parts to the size of a page or of a
// few, and one that does not fit is an error.
const longest = 64 << 10

type netlink struct {
	file *os.File
	raw  syscall.RawConn
	room []byte
	stop func() bool
}

// open asks for no capability.
func open(ctx context.Context, groups uint32) (socket, error) {
	number, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK, syscall.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("a socket to the kernel: %w", err)
	}
	file := os.NewFile(uintptr(number), "netlink")
	raw, err := file.SyscallConn()
	if err == nil {
		err = syscall.Bind(number, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: groups})
	}
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("a socket to the kernel: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { file.Close() }) // It ends a receive that waits.
	return &netlink{file: file, raw: raw, room: make([]byte, longest), stop: stop}, nil
}

func (n *netlink) send(text []byte) error {
	var err error
	closed := n.raw.Control(func(number uintptr) {
		err = syscall.Sendto(int(number), text, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK})
	})
	return errors.Join(closed, err)
}

func (n *netlink) receive() (p part, err error) {
	closed := n.raw.Read(func(number uintptr) bool {
		size, _, flags, from, failed := syscall.Recvmsg(int(number), n.room, nil, 0)
		if errors.Is(failed, syscall.EAGAIN) {
			return false // It waits, and is called again.
		}
		err = failed
		if sender, ok := from.(*syscall.SockaddrNetlink); ok && failed == nil {
			p = part{text: n.room[:size], sender: sender.Pid, cut: flags&syscall.MSG_TRUNC != 0}
		}
		return true
	})
	return p, errors.Join(closed, err)
}

func (n *netlink) close() {
	n.stop()
	n.file.Close()
}

// The numbers that every system has are those of Linux: one that is not does not compile.
// flagInterrupted, infoKind and those of the next hops are not among them, since syscall has
// them on some architectures alone or on none.
var (
	_ = [1]bool{}[sizeOfHeader-syscall.NLMSG_HDRLEN]
	_ = [1]bool{}[sizeOfAttribute-syscall.SizeofRtAttr]
	_ = [1]bool{}[kindNothing-syscall.NLMSG_NOOP]
	_ = [1]bool{}[kindError-syscall.NLMSG_ERROR]
	_ = [1]bool{}[kindDone-syscall.NLMSG_DONE]
	_ = [1]bool{}[flagRequest-syscall.NLM_F_REQUEST]
	_ = [1]bool{}[flagWhole-syscall.NLM_F_DUMP]
	_ = [1]bool{}[familyIPv4-syscall.AF_INET]
	_ = [1]bool{}[familyIPv6-syscall.AF_INET6]
	_ = [1]bool{}[askAddresses-syscall.RTM_GETADDR]
	_ = [1]bool{}[anAddress-syscall.RTM_NEWADDR]
	_ = [1]bool{}[sizeOfAddress-syscall.SizeofIfAddrmsg]
	_ = [1]bool{}[askRoutes-syscall.RTM_GETROUTE]
	_ = [1]bool{}[aRoute-syscall.RTM_NEWROUTE]
	_ = [1]bool{}[askRules-syscall.RTM_GETRULE]
	_ = [1]bool{}[aRule-syscall.RTM_NEWRULE]
	_ = [1]bool{}[sizeOfWay-syscall.SizeofRtMsg]
	_ = [1]bool{}[addressFar-syscall.IFA_ADDRESS]
	_ = [1]bool{}[addressOwn-syscall.IFA_LOCAL]
	_ = [1]bool{}[wayTo-syscall.RTA_DST]
	_ = [1]bool{}[wayFrom-syscall.RTA_SRC]
	_ = [1]bool{}[wayRouter-syscall.RTA_GATEWAY]
	_ = [1]bool{}[waySeveral-syscall.RTA_MULTIPATH]
	_ = [1]bool{}[sizeOfRouter-syscall.SizeofRtNexthop]
	_ = [1]bool{}[routeOn-syscall.RTN_UNICAST]
	_ = [1]bool{}[routeLocal-syscall.RTN_LOCAL]
	_ = [1]bool{}[routeBroadcast-syscall.RTN_BROADCAST]
	_ = [1]bool{}[routeLearned-syscall.RTM_F_CLONED]
	_ = [1]bool{}[familyNone-syscall.AF_UNSPEC]
	_ = [1]bool{}[askLinks-syscall.RTM_GETLINK]
	_ = [1]bool{}[aLink-syscall.RTM_NEWLINK]
	_ = [1]bool{}[sizeOfLink-syscall.SizeofIfInfomsg]
	_ = [1]bool{}[linkName-syscall.IFLA_IFNAME]
	_ = [1]bool{}[linkInfo-syscall.IFLA_LINKINFO]
	_ = [1]bool{}[newsOfLinks-syscall.RTNLGRP_LINK]
	_ = [1]bool{}[newsOfAddresses-syscall.RTNLGRP_IPV4_IFADDR]
	_ = [1]bool{}[newsOfRoutes-syscall.RTNLGRP_IPV4_ROUTE]
	_ = [1]bool{}[newsOfRules-syscall.RTNLGRP_IPV4_RULE]
)
