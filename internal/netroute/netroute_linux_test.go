// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package netroute

import (
	"errors"
	"net/netip"
	"syscall"
	"testing"
)

// TestARefusedRouteIsAnError, with an address that no route goes by: the kernel
// refuses it to root too, so that nobody's machine is changed.
func TestARefusedRouteIsAnError(t *testing.T) {
	var refused syscall.Errno
	if err := Default(netip.IPv4Unspecified()); !errors.As(err, &refused) {
		t.Errorf("the error is %v", err)
	}
}

// TestAServerOfNamesThatWasNotWrittenIsAnError, on a file that is always full.
func TestAServerOfNamesThatWasNotWrittenIsAnError(t *testing.T) {
	if err := Names("/dev/full", netip.MustParseAddr("10.1.0.2")); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("the error is %v", err)
	}
}
