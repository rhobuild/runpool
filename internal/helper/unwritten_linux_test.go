// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"syscall"
	"testing"
)

// TestALimitThatWasNotWrittenIsAnError, on a file that is always full and on none.
func TestALimitThatWasNotWrittenIsAnError(t *testing.T) {
	for path, want := range map[string]error{"/dev/full": syscall.ENOSPC, "/none/file": syscall.ENOENT} {
		if err := writeFile(path, "+memory"); !errors.Is(err, want) {
			t.Errorf("the error of %s is %v", path, err)
		}
	}
}
