// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package helper

import (
	"errors"
	"net/netip"
)

// route is of Linux, where every capsule is. This one lets the rest be built and
// tested on another system.
func route(netip.Addr) error { return errors.ErrUnsupported }
