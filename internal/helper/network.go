// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"net/netip"
	"os"
)

// resolve makes the gateway the capsule's only server of names. Docker mounts
// this file by itself, so it is written in its place and never replaced.
func resolve(path string, gateway netip.Addr) error {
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
