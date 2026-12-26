// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"io"
	"slices"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// WorkerName is the process that GitHub's runner starts when a job begins and
// that ends with it.
const WorkerName = "Runner.Worker"

// ListenerName is the process of GitHub's runner that asks for a job.
const ListenerName = "Runner.Listener"

// The helper looks at the processes each lookTime. While the worker lives it says
// again each sayTime that it is busy, for a controller that started meanwhile.
const (
	lookTime = time.Second
	sayTime  = time.Minute
)

// zombie is the state of a process that ended and whose end nobody took.
const zombie = "Z"

// watcher looks at the processes of a capsule for two things: the one that means
// that a job runs, and those that ended and were left to PID 1.
type watcher struct {
	root string
	self int
	// own are the processes that the helper started. Whoever waits for them takes
	// their end, and nobody else.
	own   []int
	words io.Writer
	reap  func(pid int)
}

// run looks until done is closed, when the runner has ended. A stop does not end
// it, since a runner that says goodbye still has its job and leaves orphans.
func (w watcher) run(done <-chan struct{}, log func(format string, values ...any)) {
	look := time.NewTicker(lookTime)
	defer look.Stop()
	var busy, failed bool
	var said time.Time
	for {
		all, err := processes(w.root)
		if err != nil && !failed {
			log("look at the processes: %v", err)
		}
		failed = err != nil
		works := false
		for _, one := range all {
			works = works || one.name == WorkerName && one.state != zombie
			if one.state == zombie && one.parent == w.self && !slices.Contains(w.own, one.pid) {
				w.reap(one.pid)
			}
		}
		// The worker may be the one that a look could not read, so a look that
		// failed ends no job.
		busy = works || busy && failed
		if busy && (said.IsZero() || time.Since(said) >= sayTime) {
			if err := protocol.Say(w.words, protocol.Word{Word: protocol.Busy}); err != nil {
				log("say that a job runs: %v", err)
			}
			said = time.Now()
		}
		select {
		case <-done:
			return
		case <-look.C:
		}
	}
}

// ending is the signal that ends the runner. run.sh catches a stop some
// milliseconds before it has a process to pass it to, and that stop is lost. Until
// its listener is there nobody has a job or says goodbye, so it is just ended.
func (w watcher) ending() syscall.Signal {
	all, err := processes(w.root)
	there := err != nil // It may be the one that was not read.
	for _, one := range all {
		there = there || one.name == ListenerName && one.state != zombie
	}
	if there {
		return syscall.SIGTERM
	}
	return syscall.SIGKILL
}
