// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// become makes a command run as an identity.
func become(command *exec.Cmd, id identity) {
	command.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: id.user, Gid: id.group, Groups: id.groups},
	}
}

// reap takes the end of a process that was left to the helper, as PID 1, by
// one that ended before it.
func reap(pid int) {
	_, _ = syscall.Wait4(pid, nil, syscall.WNOHANG, nil) //nolint:errcheck // it is asked again at the next look
}

// terminate asks a process to end.
const terminate = syscall.SIGTERM

// code is the exit code of a process as a shell tells it: a signal has 128
// before its number.
func code(ended error) int {
	var exit *exec.ExitError
	if ended == nil {
		return 0
	}
	if !errors.As(ended, &exit) {
		return 1
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exit.ExitCode()
}

// stops gives a channel that hears when the capsule is told to end.
func stops() <-chan os.Signal {
	heard := make(chan os.Signal, 1)
	signal.Notify(heard, syscall.SIGTERM, syscall.SIGINT)
	return heard
}
