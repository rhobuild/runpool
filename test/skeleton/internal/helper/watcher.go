// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// WorkerName is the process that GitHub's runner starts when a job begins and
// that ends with it.
const WorkerName = "Runner.Worker"

// The helper looks at the processes each lookTime, and says again that it is
// busy each sayTime while the worker lives.
const (
	lookTime = time.Second
	sayTime  = time.Minute
)

// watcher looks at the processes of a capsule for two things: the one that
// means that a job runs, and those that ended and were left to PID 1.
type watcher struct {
	root string
	self int
	// own are the processes that the helper started. Their end is taken by
	// whoever waits for them, and by nobody else.
	own   []int
	words io.Writer
	reap  func(pid int)
}

func (w watcher) run(ctx context.Context, log func(format string, values ...any)) {
	look := time.NewTicker(lookTime)
	defer look.Stop()
	var said time.Time
	for {
		all, err := processes(w.root)
		if err != nil {
			log("look at the processes: %v", err)
		}
		busy := false
		for _, one := range all {
			busy = busy || one.name == WorkerName && one.state != "Z"
			if one.state == "Z" && one.parent == w.self && !slices.Contains(w.own, one.pid) {
				w.reap(one.pid)
			}
		}
		switch {
		case !busy:
			said = time.Time{}
		case said.IsZero() || time.Since(said) >= sayTime:
			if err := order.Say(w.words, order.Word{Word: order.Busy}); err != nil {
				log("say that a job runs: %v", err)
			}
			said = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
	}
}
