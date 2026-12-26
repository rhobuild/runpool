// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command install puts on a machine of GitHub the Docker Engine that the name of
// a check says, and compares that name with what the engine then says of itself.
//
//	install 29.10.2-overlay2-none-24.04-amd64
//
// It ends with 0 when the two agree, with 1 when they do not, and with 2 when it
// could not tell. It takes the place of the engine of the machine and of its
// settings, and gives it swap when it has none, so it changes no machine but one
// that GitHub hosts and throws away.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/rhobuild/runpool/v2/check/cell"
)

// The codes that the command ends with.
const (
	agrees  = 0
	differs = 1
	stopped = 2
)

// callLimit ends a call that hangs. With the steps before it, it is under the
// limit of the job, so that what hung is named before the machine is taken away.
const callLimit = cell.InstallLimit

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	m := machine{root: "/", system: runtime.GOOS, user: os.Geteuid(), variable: os.Getenv, key: dockerKey, start: start, log: os.Stderr}
	code := m.run(ctx, os.Args[1:], os.Stdout)
	stop()
	os.Exit(code)
}

// run judges the machine and gives the code of the command. Each code has its
// reason in the log.
func (m machine) run(ctx context.Context, args []string, out io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintf(m.log, "usage: install NAME\n\nThe names are %v\n", cell.All) // the code says it too
		return stopped
	}
	different, err := m.judge(ctx, args[0], out)
	switch {
	case err != nil:
		_, _ = fmt.Fprintln(m.log, "install:", err) // the code says it too
		return stopped
	case len(different) > 0:
		_, _ = fmt.Fprintf(m.log, "install: this is not the machine that was named\n%s\n", strings.Join(different, "\n")) // the code says it too
		return differs
	}
	return agrees
}

// judge installs the engine of a name, tells what it is, and gives what differs.
func (m machine) judge(ctx context.Context, name string, out io.Writer) (different []string, err error) {
	named, err := cell.Parse(name)
	if err != nil {
		return nil, err
	}
	if err := m.mayChange(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, callLimit, fmt.Errorf("the limit of %s ended", callLimit))
	defer cancel()
	if err := m.install(ctx, named); err != nil {
		return nil, err
	}
	if err := m.swap(ctx); err != nil {
		return nil, err
	}
	is, err := cell.Read(ctx, m.docker)
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintf(out, "this machine is %s\nkernel %s, containerd %s, runc %s, cgroups %s\n",
		is.Cell, is.Kernel, is.Containerd, is.Runc, is.Cgroups)
	return named.Differences(is.Cell), err
}
