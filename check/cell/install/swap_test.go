// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	noSwap   = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	someSwap = noSwap + "/swapfile                               file\t\t3145724\t\t0\t\t-2\n"
)

func TestAMachineHasSwapForTheSuites(t *testing.T) {
	const file = "/var/lib/docker-cell.swap"
	gives := []string{"dd if=/dev/zero of=" + file + " bs=1M count=512 status=none", "chmod 600 " + file, "mkswap " + file, "swapon " + file}
	for _, test := range []struct {
		name, swaps, fails string
		calls              []string // but for those of the engine
		code               int
	}{
		{"it has some", someSwap, "", nil, agrees},
		{"it has none", noSwap, "", gives, agrees},
		{"it has none and takes none", noSwap, "swapon", gives, stopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := githubs(t, resolute, onContainerd)
			m.put(t, swaps, test.swaps)
			if test.fails != "" {
				m.answers[test.fails] = func(context.Context, io.Writer) error { return errors.New("it broke") }
			}
			code := m.run(t.Context(), []string{onContainerd}, io.Discard)
			calls := slices.DeleteFunc(slices.Clone(m.calls), func(call string) bool {
				program, _, _ := strings.Cut(call, " ")
				return slices.Contains([]string{"apt-get", "systemctl", "docker"}, program)
			})
			if code != test.code || !slices.Equal(calls, test.calls) {
				t.Errorf("it ended with %d after\n\t%s\nand said %s", code, strings.Join(calls, "\n\t"), m.log.String())
			}
		})
	}
}

// TestAMachineThatDoesNotTellItsSwapIsNotTaken: the suite would say only that
// nothing was swapped, and not why.
func TestAMachineThatDoesNotTellItsSwapIsNotTaken(t *testing.T) {
	m := githubs(t, resolute, onContainerd)
	if err := os.Remove(filepath.Join(m.root, swaps)); err != nil {
		t.Fatal(err)
	}
	if code := m.run(t.Context(), []string{onContainerd}, io.Discard); code != stopped || !strings.Contains(m.log.String(), swaps) {
		t.Errorf("it ended with %d and said %s", code, m.log.String())
	}
}
