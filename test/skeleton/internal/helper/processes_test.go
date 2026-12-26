// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestAProcessIsReadWhateverItsName(t *testing.T) {
	for _, test := range []struct {
		text string
		want process
	}{
		{"17 (Runner.Worker) S 1 17 17 0", process{17, "Runner.Worker", "S", 1}},
		{"18 (a) Z (b)) R 17 1", process{18, "a) Z (b)", "R", 17}},
		{"19 () Z 1", process{19, "", "Z", 1}},
		{"20 (cut", process{}},
		{"21 (cut) S", process{}},
		{"x (name) S 1", process{}},
		{"22 (name) S x", process{}},
		{"", process{}},
	} {
		if got, err := parseStat(test.text); got != test.want || (err == nil) != (test.want != process{}) {
			t.Errorf("%q is %+v, %v", test.text, got, err)
		}
	}
}

func FuzzParseStat(f *testing.F) {
	f.Add("17 (Runner.Worker) S 1 17")
	f.Add(") 1 (")
	f.Fuzz(func(t *testing.T, text string) {
		if one, err := parseStat(text); err == nil && !strings.Contains(text, "("+one.name+")") {
			t.Errorf("%q has no name %q", text, one.name)
		}
	})
}

// machine is a folder like /proc that a test changes.
type machine struct {
	t    *testing.T
	root string
}

func (m machine) set(pid int, name, state string, parent int) {
	m.t.Helper()
	put(m.t, fmt.Sprintf("%s/%d/stat", m.root, pid), fmt.Sprintf("%d (%s) %s %d 0", pid, name, state, parent), 0o644)
}

// notes are lines that one goroutine writes and another reads.
type notes struct {
	mutex sync.Mutex
	text  strings.Builder
}

func (n *notes) Write(text []byte) (int, error) {
	n.mutex.Lock()
	defer n.mutex.Unlock()
	return n.text.Write(text)
}

func (n *notes) String() string {
	n.mutex.Lock()
	defer n.mutex.Unlock()
	return n.text.String()
}

func TestTheHelperSaysWhenAJobRuns(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var words notes
		var mutex sync.Mutex
		var reaped []int
		m := machine{t, root}
		m.set(1, "helper", "S", 0)
		m.set(5, "stand-in", "S", 1)
		w := watcher{root: root, self: 1, own: []int{5}, words: &words, reap: func(pid int) {
			mutex.Lock()
			defer mutex.Unlock()
			reaped = append(reaped, pid)
		}}
		ctx, cancel := context.WithCancel(t.Context())
		go w.run(ctx, t.Logf)
		pass := func(long time.Duration) {
			time.Sleep(long) //nolint:forbidigo // the time is that of the bubble, and it is what the watcher goes by
			synctest.Wait()
		}
		said := func(when string, times int) {
			t.Helper()
			if got := strings.Count(words.String(), `{"word":"busy"}`+"\n"); got != times {
				t.Errorf("%s it said %d times that it is busy, and not %d", when, got, times)
			}
		}
		pass(10 * time.Second)
		said("with no worker", 0)

		m.set(9, WorkerName, "S", 5)
		pass(sayTime / 2)
		said("with a worker", 1)
		pass(sayTime)
		said("after a minute", 2)

		// The worker ended, and nobody has taken its end.
		m.set(9, WorkerName, "Z", 5)
		pass(3 * sayTime)
		said("after the worker", 2)

		// Whose end is whose: the runner's is for the one that waits for it,
		// and the worker's for its parent.
		m.set(5, "stand-in", "Z", 1)
		m.set(11, "orphan", "Z", 1)
		pass(lookTime)
		mutex.Lock()
		if !slices.Contains(reaped, 11) || slices.Contains(reaped, 5) || slices.Contains(reaped, 9) {
			t.Errorf("it took the end of %v", reaped)
		}
		mutex.Unlock()
		cancel()
		synctest.Wait()
	})
}

func TestAProcessThatEndsWhileItIsReadIsPassedOver(t *testing.T) {
	m := machine{t, t.TempDir()}
	m.set(1, "helper", "S", 0)
	if err := os.MkdirAll(m.root+"/2", 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, m.root+"/self/stat", "no number", 0o644)
	if all, err := processes(m.root); err != nil || len(all) != 1 || all[0].pid != 1 {
		t.Errorf("%+v, %v", all, err)
	}
}
