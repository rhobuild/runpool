// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package controller

import (
	"runtime"
	"strings"
	"testing"
)

// TestASystemWithNoSuchNameSaysSo, and lets no controller take itself for the only one.
func TestASystemWithNoSuchNameSaysSo(t *testing.T) {
	t.Parallel()
	if name, err := take(t.Context(), "0a1b2c3d"); name != nil || err == nil || !strings.Contains(err.Error(), runtime.GOOS) {
		t.Errorf("got %v, %v", name, err)
	}
}
