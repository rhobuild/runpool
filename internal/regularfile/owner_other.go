// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !unix

package regularfile

import (
	"io/fs"
	"math"
)

// modeless is a system whose modes do not say who may read a file. Windows keeps that in a
// list of its own, and Go gives one mode there to every file that may be written.
const modeless = true

// Owner gives no user and no group here, each of which is the last number.
func Owner(fs.FileInfo) (owner, group uint32) { return math.MaxUint32, math.MaxUint32 }
