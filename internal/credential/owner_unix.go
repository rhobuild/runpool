// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package credential

import (
	"io/fs"
	"math"
	"syscall"
)

// modeless is a system whose modes do not say who may read a file, and this is none.
const modeless = false

// ownership is the user and the group of a file. One that the system did not describe
// gives no user, which is the last number.
func ownership(info fs.FileInfo) (owner, group uint32) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Uid, stat.Gid
	}
	return math.MaxUint32, math.MaxUint32
}
