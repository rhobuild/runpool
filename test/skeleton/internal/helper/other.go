// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package helper

import (
	"errors"
	"net/netip"
	"os"
	"os/exec"
)

// A capsule is a Linux container. What stands here lets the rest be written
// and tested on another system.

// Route is of Linux alone.
func Route(netip.Addr) error { return errors.ErrUnsupported }

func become(*exec.Cmd, identity) {}

func reap(int) {}

var terminate = os.Interrupt

func code(ended error) int {
	if ended == nil {
		return 0
	}
	return 1
}

func stops() <-chan os.Signal { return nil }
