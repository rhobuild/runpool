// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// endWhole gives a program a group of its own and ends the group with it. go
// test leaves the test that it started when it is killed alone. With patience the
// group is asked first, as a terminal asks, and killed when that is over. What it
// gives is called once the program has ended.
func endWhole(command *exec.Cmd, patience time.Duration) (ended func()) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	if patience == 0 {
		command.Cancel = kill
		return func() {}
	}
	var late *time.Timer
	command.Cancel = func() error {
		late = time.AfterFunc(patience, func() { _ = kill() }) //nolint:errcheck // it may have ended just then
		return syscall.Kill(-command.Process.Pid, syscall.SIGINT)
	}
	return func() {
		if late != nil {
			late.Stop()
		}
	}
}
