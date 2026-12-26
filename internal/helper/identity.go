// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"os/exec"
	"syscall"
)

// become makes a command run as an identity, with its groups and no other. The
// kernel lets root alone do it.
func become(command *exec.Cmd, id identity) {
	command.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: id.user, Gid: id.group, Groups: id.groups},
	}
}
