// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ownGroup is the cgroup that the helper and all its processes move to.
const ownGroup = "runpool"

// Delegate gives the controllers of the capsule's cgroup to the Docker
// inside. The kernel lets a cgroup hold processes or give its controllers to
// its children, and not both, so the processes leave it first.
func Delegate(root string) error { return delegate(root, write) }

func delegate(root string, write func(path, text string) error) error {
	child := filepath.Join(root, ownGroup)
	if err := os.Mkdir(child, 0o755); err != nil {
		return fmt.Errorf("a cgroup of our own: %w", err)
	}
	held, err := os.ReadFile(filepath.Join(root, "cgroup.procs"))
	if err != nil {
		return fmt.Errorf("the processes of the capsule: %w", err)
	}
	for _, pid := range strings.Fields(string(held)) {
		if err := write(filepath.Join(child, "cgroup.procs"), pid); err != nil {
			return fmt.Errorf("move process %s: %w", pid, err)
		}
	}
	controllers, err := os.ReadFile(filepath.Join(root, "cgroup.controllers"))
	if err != nil {
		return fmt.Errorf("the controllers of the capsule: %w", err)
	}
	names := strings.Fields(string(controllers))
	if len(names) == 0 {
		return fmt.Errorf("the capsule was given no controller")
	}
	if err := write(filepath.Join(root, "cgroup.subtree_control"), "+"+strings.Join(names, " +")); err != nil {
		return fmt.Errorf("give the controllers %v: %w", names, err)
	}
	return nil
}

// write gives a text to a file of the kernel in one call, as it asks. The
// file is there already.
func write(path, text string) error {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close() // The first failure says more.
		return err
	}
	return file.Close()
}
