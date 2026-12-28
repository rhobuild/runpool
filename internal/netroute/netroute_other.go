// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package netroute

import (
	"errors"
	"net"
	"net/netip"
)

// These let the rest be built and tested on another system.

func byDefault(netip.Addr) error { return errors.ErrUnsupported }

func neighbour(netip.Addr, string, net.HardwareAddr) error { return errors.ErrUnsupported }
