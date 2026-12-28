// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package netroute

import (
	"fmt"
	"net/netip"
	"os"
)

// Names makes a gateway the only server of names, by the file that says who they are. An engine
// copies there what the machine searches and how long it waits, and none of that stays. It also
// mounts this very file, so it is written in its place and never replaced.
func Names(path string, gateway netip.Addr) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("the server of names: %w", err)
	}
	if _, err := fmt.Fprintf(file, "nameserver %s\n", gateway); err != nil {
		_ = file.Close() // The first failure says more.
		return fmt.Errorf("the server of names: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("the server of names: %w", err)
	}
	return nil
}
