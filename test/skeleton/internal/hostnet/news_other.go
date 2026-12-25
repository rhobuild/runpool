// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package hostnet

import (
	"context"
	"errors"
)

// News is of Linux alone.
func News(context.Context, func()) error { return errors.ErrUnsupported }
