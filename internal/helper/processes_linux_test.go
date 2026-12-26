// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"os"
	"slices"
	"testing"
)

func TestTheProcessesOfThisMachineAreRead(t *testing.T) {
	all, err := processes("/proc")
	if err != nil {
		t.Fatal(err)
	}
	here := func(one process) bool { return one.pid == os.Getpid() && one.parent == os.Getppid() }
	if !slices.ContainsFunc(all, here) {
		t.Errorf("this one is not among the %d", len(all))
	}
}
