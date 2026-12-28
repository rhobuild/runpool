// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestTheEndOfTheRunnerIsToldAsAShellTellsIt, but for the code that says that no runner
// started: a job that ran would begin again.
func TestTheEndOfTheRunnerIsToldAsAShellTellsIt(t *testing.T) {
	for script, want := range map[string]int{"exit 0": 0, "exit 7": 7, "kill -9 $$": 128 + 9, "exit 79": 1} {
		if got := exitCode(exec.Command("/bin/sh", "-c", script).Run()); got != want {
			t.Errorf("%s gives %d, and not %d", script, got, want)
		}
	}
}

// TestARunnerSaysGoodbye: a stop is passed on once, and its Docker is not asked to end.
func TestARunnerSaysGoodbye(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	l := newLife(t, "say goodbye")
	put(t, "proc/10/stat", "10 ("+protocol.ListenerName+") S 5 0", 0o644)
	l.begins(ctx)
	l.hears(saysBusy)
	l.logs("it works")
	stop()
	l.logs("it was told to stop")
	l.jobEnds(11)
	if log := l.log.lines(); slices.ContainsFunc(log, func(line string) bool { return strings.HasPrefix(line, "runpool-helper: ") }) {
		t.Errorf("its log is %q", log)
	}
}

// TestARunnerSaysGoodbyeOnceItsListenerIsThere: run.sh loses a stop that comes before.
func TestARunnerSaysGoodbyeOnceItsListenerIsThere(t *testing.T) {
	m := machine{t, t.TempDir()}
	for _, test := range []struct {
		name   string
		change func()
		want   syscall.Signal
	}{
		{"it is not there", func() { m.set(5, "run.sh", "S", 1) }, syscall.SIGKILL},
		{"it works", func() { m.set(9, protocol.ListenerName, "S", 5) }, syscall.SIGTERM},
		{"it ended", func() { m.set(9, protocol.ListenerName, "Z", 5) }, syscall.SIGKILL},
		{"a process cannot be read", func() { m.spoil(9) }, syscall.SIGTERM},
	} {
		test.change()
		if got := (watcher{root: m.root}).ending(); got != test.want {
			t.Errorf("when %s it is ended by %v, and not by %v", test.name, got, test.want)
		}
	}
}

// TestTheFallOfDockerEndsNoJob: it is told once, and the runner goes on.
func TestTheFallOfDockerEndsNoJob(t *testing.T) {
	l := newLife(t, "say goodbye")
	l.begins(t.Context())
	l.hears(saysBusy)
	l.dockerFalls()
	l.logs("runpool-helper: Docker ended before the job did: signal: killed: ")
	l.jobEnds(10)
	if log := strings.Join(l.log.lines(), ""); strings.Count(log, "runpool-helper: ") != 1 {
		t.Errorf("its log is %s", log)
	}
}

// TestTheEndOfAnOrphanIsTaken, and of no other: that of the runner and that of Docker are
// for whoever waits for them, and that of the worker for its parent.
func TestTheEndOfAnOrphanIsTaken(t *testing.T) {
	m := machine{t, t.TempDir()}
	for _, pid := range []int{5, 6, 7} {
		m.set(pid, "ended", "Z", os.Getpid())
	}
	m.set(8, "an orphan that lives", "S", os.Getpid())
	m.set(9, WorkerName, "Z", 5)
	var taken []int
	w := Capsule{at: place{processes: m.root}}.watcher(5, 6)
	w.reap = func(pid int) { taken = append(taken, pid) }
	over := make(chan struct{})
	close(over) // It looks once.
	w.run(over, t.Logf)
	if !slices.Equal(taken, []int{7}) {
		t.Errorf("it takes the end of %v", taken)
	}
}
