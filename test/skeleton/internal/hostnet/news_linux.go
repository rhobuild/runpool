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

// News calls heard once when it listens, and each time that the kernel says
// that a link or an address changed, until the context ends. The news does not
// say what changed: whoever hears it reads the whole again.
func News(ctx context.Context, heard func()) error {
	socket, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("a socket to the kernel: %w", err)
	}
	groups := &syscall.SockaddrNetlink{
		Family: syscall.AF_NETLINK,
		Groups: 1<<(syscall.RTNLGRP_LINK-1) | 1<<(syscall.RTNLGRP_IPV4_IFADDR-1) | 1<<(syscall.RTNLGRP_IPV6_IFADDR-1),
	}
	if err := syscall.Bind(socket, groups); err != nil {
		_ = syscall.Close(socket) // The first failure says more.
		return fmt.Errorf("ask the kernel for its news: %w", err)
	}
	file := os.NewFile(uintptr(socket), "netlink")
	stop := context.AfterFunc(ctx, func() { _ = file.Close() }) // It ends the read.
	defer func() {
		if stop() {
			_ = file.Close() // The same, when something else ended it.
		}
	}()
	heard() // What changed before this moment made no news.
	news := make([]byte, 64<<10)
	for {
		// With too much news the kernel drops some and says so, once. What
		// was lost is news too.
		if _, err := file.Read(news); err != nil && !errors.Is(err, syscall.ENOBUFS) {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("the kernel's news: %w", err)
		}
		heard()
	}
}
