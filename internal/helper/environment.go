// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"syscall"
)

// WithoutEnvironment starts this program again, in the same process and with no
// variable, when it was given any. A container has those of its image, and Go
// itself obeys some of them before the first line of a program, such as GODEBUG
// and GOMEMLIMIT. It comes back only when there is none, or with an error.
func WithoutEnvironment() error {
	if len(os.Environ()) == 0 {
		return nil
	}
	program, err := os.Executable()
	if err == nil {
		err = syscall.Exec(program, os.Args, nil)
	}
	if err != nil {
		return fmt.Errorf("start again with no variable: %w", err)
	}
	return nil
}
