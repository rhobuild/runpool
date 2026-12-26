// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package helper prepares the inside of a capsule and stays beside its job: the
// limits that a Docker of its own may give, the gateway as the only way out, what
// the image has to bring, that Docker, and the runner with its credential. It links
// nothing but the standard library, because it runs beside steps that nobody trusts.
package helper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ownGroup is the cgroup that the processes of the capsule move to.
const ownGroup = "runpool"

// delegate gives the controllers of the capsule's cgroup to the Docker inside,
// or no limit on a container of a job works. The kernel lets a cgroup hold
// processes or give its controllers to its children, and not both, so the
// processes leave it first. write gives a text to a file of the kernel.
//
// Docker may be set to show each container the cgroups of the machine. The
// kernel then shows a process of the machine as 0, and a 0 that is written moves
// the one who writes: out of the capsule's own cgroup, and out of its limits.
func delegate(root string, write func(path, text string) error) error {
	held, err := os.ReadFile(filepath.Join(root, "cgroup.procs"))
	if err != nil {
		return fmt.Errorf("the processes of the capsule: %w", err)
	}
	pids := strings.Fields(string(held))
	if slices.Contains(pids, "0") {
		return errors.New("the cgroup is not the capsule's own: it holds processes of the machine")
	}
	child := filepath.Join(root, ownGroup)
	if err := os.Mkdir(child, 0o755); err != nil {
		return fmt.Errorf("a cgroup of our own: %w", err)
	}
	for _, pid := range pids {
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
		return errors.New("the capsule was given no controller")
	}
	if err := write(filepath.Join(root, "cgroup.subtree_control"), "+"+strings.Join(names, " +")); err != nil {
		return fmt.Errorf("give the controllers %v: %w", names, err)
	}
	return nil
}
