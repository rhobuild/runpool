// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package netroute

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestTheGatewayIsTheOnlyServerOfNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(path, []byte("nameserver 127.0.0.11\nsearch somewhere.example\noptions edns0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Names(path, netip.MustParseAddr("10.1.0.2")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "nameserver 10.1.0.2\n" {
		t.Errorf("%q, %v", got, err)
	}
	// Docker mounted this very file: another in its place would not be seen.
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the file is another one, %v", err)
	}
}
