// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package controller

import (
	"context"
	"fmt"
	"io"
	"runtime"
)

// take has no answer here: no other system gives a name to one program and takes it back
// when that one is killed.
func take(context.Context, string) (io.Closer, error) {
	return nil, fmt.Errorf("a controller runs on Linux alone, where no other one can have its instance at the same time: this is %s", runtime.GOOS)
}
