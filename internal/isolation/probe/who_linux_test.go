// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"net"
	"net/netip"
	"testing"
)

// TestTheKernelNamesWhoRefused, on loopback: one of its addresses says that nobody listens there.
// When it is the address that asks, the word is of the kernel of the probe itself.
func TestTheKernelNamesWhoRefused(t *testing.T) {
	other := netip.MustParseAddr("127.0.0.2")
	if said, err := ask(t.Context(), other); err != nil || (said != answer{by: other, kind: 3, code: 3}) {
		t.Errorf("another address: %s, %v", said, err)
	}
	if said, err := ask(t.Context(), netip.MustParseAddr("127.0.0.1")); err == nil {
		t.Errorf("its own address: %s", said)
	}
	if said, err := ask(t.Context(), netip.MustParseAddr("fe80::1%nowhere")); err == nil {
		t.Errorf("an address that it cannot send to: %s", said)
	}
	line, err := net.Dial("udp4", "127.0.0.2:9")
	if err != nil {
		t.Fatal(err)
	}
	defer line.Close()
	if said, err := who(line); err == nil {
		t.Errorf("where nobody refused anything: %s", said)
	}
}
