// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package hostnet

import (
	"context"
	"errors"
)

// open is of Linux, where every controller is.
func open(context.Context, uint32) (socket, error) { return nil, errors.ErrUnsupported }
