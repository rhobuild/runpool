// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"os/exec"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/netroute"
)

// place is where a capsule finds what it works with, and what the kernel lets
// its root alone do. A test has a place of its own.
type place struct {
	root      string // where the paths of the files of the profile begin
	order     string // the file of the order
	helper    string // the file of this program
	bin       string // the folder of Runpool's programs
	cgroup    string // the folder of the capsule's own cgroup
	names     string // the file of the servers of names
	socket    string // where Docker listens
	processes string // the folder of the processes
	route     func(gateway netip.Addr) error
	chown     func(path string, user, group int) error
	// Both start a command as the user that it names, and run waits for its end.
	run, start func(command *exec.Cmd) error
}

// inside is the place of a capsule in its container.
func inside() place {
	return place{
		root: "/", order: protocol.Path, helper: protocol.HelperPath, bin: protocol.BinFolder, socket: Socket,
		cgroup: "/sys/fs/cgroup", names: "/etc/resolv.conf", processes: "/proc",
		route: netroute.Default, chown: os.Chown, run: (*exec.Cmd).Run, start: (*exec.Cmd).Start,
	}
}

// prepare does what has to be true before Docker starts.
func (p place) prepare(ctx context.Context, o protocol.Order, id identity) error {
	if err := delegate(p.cgroup, writeFile); err != nil {
		return err
	}
	if err := p.route(o.Gateway); err != nil {
		return err
	}
	if err := netroute.Names(p.names, o.Gateway); err != nil {
		return err
	}
	if err := p.deliver(ctx, o, id); err != nil {
		return err
	}
	if o.Cache == "" {
		return nil
	}
	// A new volume is root's, and the job is not. The folder alone is given, since
	// what is in it was put there by a job.
	if err := p.chown(o.Cache, int(id.user), int(id.group)); err != nil {
		return fmt.Errorf("the folder of the cache: %w", err)
	}
	return nil
}

// writeFile gives a text to a file of the kernel, which takes it or refuses it whole.
func writeFile(path, text string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close() // The first failure says more.
		return err
	}
	return file.Close()
}
