// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// notes are what one goroutine writes and another reads.
type notes struct {
	mu   sync.Mutex
	text strings.Builder
}

func (n *notes) Write(text []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.Write(text)
}

func (n *notes) lines() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Collect(strings.Lines(n.text.String()))
}

// watch is a watcher in a bubble, over a machine of its own.
type watch struct {
	machine
	words, log, reaped notes
	done, ended        chan struct{}
}

// over starts a watcher that is the process 1 and has started the process 5.
func over(m machine, words io.Writer) *watch {
	w := &watch{machine: m, done: make(chan struct{}), ended: make(chan struct{})}
	if words == nil {
		words = &w.words
	}
	one := watcher{root: m.root, self: 1, own: []int{5}, words: words, reap: func(pid int) {
		if pid == lastOrphan {
			runtime.Goexit()
		}
		fmt.Fprintln(&w.reaped, pid)
	}}
	go func() {
		defer close(w.ended)
		one.run(w.done, func(format string, values ...any) { fmt.Fprintf(&w.log, format+"\n", values...) })
	}()
	synctest.Wait()
	return w
}

// pass lets the time of the bubble go on, which is what the watcher goes by. The
// little more lets it look before the test does.
func (w *watch) pass(long time.Duration) {
	time.Sleep(long + time.Millisecond) //nolint:forbidigo // no real time passes in a bubble
	synctest.Wait()
}

// said compares what it has said in all, which is one word again and again.
func (w *watch) said(when string, times int) {
	w.t.Helper()
	if got := w.words.lines(); !slices.Equal(got, slices.Repeat([]string{`{"word":"busy"}` + "\n"}, times)) {
		w.t.Errorf("%s it has said %q, and not %d times that it is busy", when, got, times)
	}
}

// logged compares how many lines it has logged.
func (w *watch) logged(when string, lines int) {
	w.t.Helper()
	if got := w.log.lines(); len(got) != lines {
		w.t.Errorf("%s it has logged %q, and not %d lines", when, got, lines)
	}
}

// lastOrphan is a process that ends the watcher that takes its end.
const lastOrphan = 99

// finish tells it that the runner ended, and waits for it. The bubble has no end
// while it goes on looking, so one that does finds the last orphan.
func (w *watch) finish() {
	w.t.Helper()
	close(w.done)
	select {
	case <-w.ended:
	case <-time.After(sayTime):
		w.t.Error("it still looks a minute after the runner ended")
		w.set(lastOrphan, "last", "Z", 1)
		<-w.ended
	}
}

func TestTheHelperSaysWhenAJobRuns(t *testing.T) {
	m := machine{t, t.TempDir()}
	m.set(1, "helper", "S", 0)
	m.set(5, "run.sh", "S", 1)
	synctest.Test(t, func(t *testing.T) {
		w := over(machine{t, m.root}, nil)
		w.pass(10 * time.Second)
		w.said("with no worker", 0)
		w.set(9, "Runner.Worker", "S", 5)
		w.set(95, "a step", "S", 9) // It is read after the worker.
		w.pass(time.Second)
		w.said("a second after the worker began", 1)
		w.pass(time.Minute - 2*time.Second)
		w.said("before a minute", 1)
		w.pass(2 * time.Second)
		w.said("after a minute", 2)
		w.pass(time.Minute)
		w.said("after two", 3)
		w.set(9, "Runner.Worker", "Z", 5) // It ended, and its parent has not taken its end.
		w.pass(3 * sayTime)
		w.said("after the worker ended", 3)
		w.logged("with nothing wrong", 0)
		w.finish()
	})
}

// TestTheEndOfAnOrphanIsTaken, and of no other: the one of the runner is for who
// waits for it, and the one of the worker for its parent.
func TestTheEndOfAnOrphanIsTaken(t *testing.T) {
	m := machine{t, t.TempDir()}
	m.set(1, "helper", "S", 0)
	m.set(5, "run.sh", "Z", 1)
	m.set(9, "Runner.Worker", "Z", 5)
	m.set(11, "orphan", "Z", 1)
	m.set(12, "orphan that lives", "S", 1)
	synctest.Test(t, func(t *testing.T) {
		w := over(machine{t, m.root}, nil)
		if got := w.reaped.lines(); !slices.Equal(got, []string{"11\n"}) {
			t.Errorf("it took the end of %q", got)
		}
		w.finish()
	})
}

// TestALookThatFailedSaysNothingOfTheJob: it neither ends one nor begins one.
func TestALookThatFailedSaysNothingOfTheJob(t *testing.T) {
	move := func(m machine, from, to string) {
		if err := os.Rename(m.root+from, m.root+to); err != nil {
			m.t.Error(err)
		}
	}
	for _, test := range []struct {
		name        string
		spoil, mend func(machine)
	}{
		{"another process cannot be read", func(m machine) { m.spoil(7) }, func(m machine) { m.end(7) }},
		{"the worker cannot be read", func(m machine) { m.spoil(9) }, func(m machine) { m.end(9) }},
		{"no process can be read", func(m machine) { move(m, "/proc", "/away") }, func(m machine) { move(m, "/away", "/proc") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				folder, m := machine{t, root}, machine{t, root + "/proc"}
				if test.name != "no process can be read" {
					folder = m
				}
				m.set(1, "helper", "S", 0)
				m.set(9, "Runner.Worker", "S", 5)
				w := over(m, nil)
				w.said("with a worker", 1)
				test.spoil(folder)
				w.pass(2 * sayTime)
				w.said("while a look fails", 3)
				w.logged("after one failure", 1)
				test.mend(folder)
				m.end(9)
				w.pass(2 * sayTime)
				w.said("after the worker ended", 3)
				test.spoil(folder)
				w.pass(2 * sayTime)
				w.said("while a look fails and no job runs", 3)
				w.logged("after two failures", 2)
				w.finish()
			})
		})
	}
}

func TestAWordThatNobodyTakesIsLogged(t *testing.T) {
	m := machine{t, t.TempDir()}
	m.set(9, "Runner.Worker", "S", 5)
	synctest.Test(t, func(t *testing.T) {
		reader, words := io.Pipe()
		if err := reader.CloseWithError(errors.New("nobody listens")); err != nil {
			t.Fatal(err)
		}
		w := over(machine{t, m.root}, words)
		w.pass(sayTime)
		w.logged("after two words that nobody took", 2)
		w.finish()
	})
}
