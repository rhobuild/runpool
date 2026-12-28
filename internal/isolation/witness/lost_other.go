// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package witness

import "syscall"

// countLost asks for nothing: only Linux tells it, where every controller is.
func countLost(string, string, syscall.RawConn) error { return nil }

func lost([]byte) error { return nil }
