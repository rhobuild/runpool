// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

const (
	swaps     = "/proc/swaps"
	swapFile  = "/var/lib/docker-cell.swap"
	swapSizeM = "512" // twice what a suite gives a job
)

// swap gives the machine some swap when it has none. A suite fills that of a job,
// and GitHub does not say which of its machines have it.
func (m machine) swap(ctx context.Context) error {
	text, err := os.ReadFile(filepath.Join(m.root, swaps))
	if err != nil {
		return err
	}
	// The first line has the names of the columns.
	if _, areas, _ := strings.Cut(strings.TrimSpace(string(text)), "\n"); areas != "" {
		return nil
	}
	for _, call := range [][]string{
		// Each block is written: the kernel takes no file with holes.
		{"dd", "if=/dev/zero", "of=" + swapFile, "bs=1M", "count=" + swapSizeM, "status=none"},
		{"chmod", "600", swapFile},
		{"mkswap", swapFile},
		{"swapon", swapFile},
	} {
		if err := m.do(ctx, call[0], call[1:]...); err != nil {
			return err
		}
	}
	return nil
}
