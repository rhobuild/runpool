// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

func TestTheEndOfAProcessIsToldAsAShellTellsIt(t *testing.T) {
	stay := exec.Command(stage(t, "run.sh") + "/run.sh")
	stay.Env = []string{"ACT=wait"}
	if _, err := stay.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := stay.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stay.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if got := exitCode(stay.Wait()); got != 128+9 {
		t.Errorf("a process that was killed gives %d", got)
	}
	for act, want := range map[string]int{"end with 7": 7, "end": 0} {
		if got := exitCode(theEnd(t, act)); got != want {
			t.Errorf("%s gives %d, and not %d", act, got, want)
		}
	}
	if got := exitCode(os.ErrInvalid); got != 1 {
		t.Errorf("an end that is not known gives %d", got)
	}
}

// TestTheCodeOfNoRunnerIsNeverARunners, or a job that ran would begin again.
func TestTheCodeOfNoRunnerIsNeverARunners(t *testing.T) {
	how := theEnd(t, "end with 79")
	if how == nil || how.Error() != "exit status 79" {
		t.Fatalf("it ends with %v", how)
	}
	if got := exitCode(how); got != 1 {
		t.Errorf("it gives %d", got)
	}
}

// theEnd is how a program that does one act ends.
func theEnd(t *testing.T, act string) error {
	t.Helper()
	command := exec.Command(stage(t, "run.sh") + "/run.sh")
	command.Env = []string{"ACT=" + act, "GORACE=atexit_sleep_ms=0"}
	return command.Run()
}

// TestTheEndOfTheRunnerIsTheEnd, though its Docker lives.
func TestTheEndOfTheRunnerIsTheEnd(t *testing.T) {
	c, runner, input := working(t, "wait")
	if err := errors.Join(runner.Start(), input.Close()); err != nil {
		t.Fatal(err)
	}
	if err := within(t, func() error {
		if got := c.follow(t.Context(), runner, &daemon{done: make(chan struct{})}, watcher{root: t.TempDir(), words: io.Discard}); got != 0 {
			return fmt.Errorf("it ends with %d", got)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

// working gives a runner that has started, the end of its input, and the capsule
// that follows it.
func working(t *testing.T, act string) (Capsule, *exec.Cmd, io.Closer) {
	t.Helper()
	runner := exec.Command(stage(t, "run.sh") + "/run.sh")
	runner.Env = []string{"ACT=" + act, "GORACE=atexit_sleep_ms=0"}
	input, err := runner.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(t.TempDir() + "/log")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	return Capsule{log: log}, runner, input
}

// TestARunnerSaysGoodbye: a stop is passed on once, and until the runner ends its
// job is told and orphans are taken.
func TestARunnerSaysGoodbye(t *testing.T) {
	c, runner, input := working(t, "say goodbye")
	output, err := runner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(output)
	says := func(want string) {
		t.Helper()
		if err := within(t, func() error {
			return reads(lines, want)
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := machine{t, t.TempDir()}
	m.set(9, protocol.ListenerName, "S", 5)
	watch := watcher{root: m.root, self: 1, words: io.Discard, reap: func(int) { _ = input.Close() }}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	code := make(chan int, 1)
	go func() { code <- c.follow(ctx, runner, &daemon{done: make(chan struct{})}, watch) }()
	says("it works")
	stop()
	says("it was told to stop")
	m.set(11, "orphan", "Z", 1) // Whoever takes its end lets the runner end.
	if err := within(t, func() error {
		if got := <-code; got != 11 {
			return fmt.Errorf("it ends with %d, and 10 and the number of its stops is 11", got)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

// TestARunnerThatStartedAfterAStopIsStopped: the stop may be read only then, and
// run.sh would lose one that it can catch.
func TestARunnerThatStartedAfterAStopIsStopped(t *testing.T) {
	c, runner, _ := working(t, "wait")
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := within(t, func() error {
		if got := c.follow(ctx, runner, &daemon{done: make(chan struct{})}, watcher{root: t.TempDir(), words: io.Discard}); got != 128+9 {
			return fmt.Errorf("it ends with %d", got)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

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
	c, runner, input := working(t, "wait")
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	fell := &daemon{done: make(chan struct{}), err: errors.New("exit status 1")}
	close(fell.done)
	code := make(chan int, 1)
	go func() {
		code <- c.follow(t.Context(), runner, fell, watcher{root: t.TempDir(), words: io.Discard})
	}()
	logged := func() string {
		text, err := os.ReadFile(c.log.Name())
		if err != nil {
			return err.Error()
		}
		return string(text)
	}
	if err := within(t, func() error {
		for again := time.NewTicker(time.Millisecond); logged() == ""; <-again.C {
		}
		return input.Close()
	}); err != nil {
		t.Fatal(err)
	}
	if err := within(t, func() error {
		if got := <-code; got != 0 {
			return fmt.Errorf("it ends with %d", got)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	if got, want := logged(), "runpool-helper: Docker ended before the job did: exit status 1, and it said nothing\n"; got != want {
		t.Errorf("its log is %q", got)
	}
}

// speaks is a controller that does something before it has taken a word.
type speaks func() error

func (s speaks) Write(word []byte) (int, error) { return len(word), s() }

// TestACapsuleSaysItsLastWordWhole, though the runner ends meanwhile. The word is
// noted with no lock, so the race detector too sees an end that did not wait.
func TestACapsuleSaysItsLastWordWhole(t *testing.T) {
	c, runner, input := working(t, "wait")
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	m := machine{t, t.TempDir()}
	m.set(9, "Runner.Worker", "S", 5)
	taken := false
	words := speaks(func() error {
		err := input.Close()
		// Its end is taken, so whoever follows it knows of it.
		err = errors.Join(err, untilGone(runner.Process.Pid, func() error { return nil }))
		taken = true
		return err
	})
	if err := within(t, func() error {
		if got := c.follow(t.Context(), runner, &daemon{done: make(chan struct{})}, watcher{root: m.root, words: words}); got != 0 || !taken {
			return fmt.Errorf("it ends with %d, and its word is taken: %t", got, taken)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

// TestTheProcessesOfTheHelperAreNoOrphans: whoever waits for one takes its end.
func TestTheProcessesOfTheHelperAreNoOrphans(t *testing.T) {
	m := machine{t, t.TempDir()}
	for _, pid := range []int{5, 6, 7} {
		m.set(pid, "ended", "Z", os.Getpid())
	}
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
