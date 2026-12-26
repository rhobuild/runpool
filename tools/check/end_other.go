// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !unix

package main

import "os/exec"

// endWhole leaves the program to end alone: what it started may outlive it.
func endWhole(*exec.Cmd) {}
