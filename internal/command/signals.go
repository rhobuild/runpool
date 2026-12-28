// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"time"
)

// signalled is what a shell adds to the number of the signal that ended a program.
const signalled = 128

// leaves is how long the work may take to leave in order. It needs 35 seconds when nobody answers it, so
// what is still there after these hangs, as a call to a disk may. The reason is told while there is time
// for it: whoever stops a container kills what has not ended soon after, and says nothing.
const leaves = 40 * time.Second

// obey has the work go on until it ends, and gives the code for that. The first signal closes stop, by
// which the work leaves in order, and ends the context of the start. The second one ends the program at
// once, wherever the work is, with the code that a shell gives for a program that this signal ended. The
// signal alone would not give it: it does not end the first process of a container.
func (c Command) obey(ctx context.Context, signals <-chan os.Signal, log *slog.Logger, work func(starting context.Context, stop <-chan struct{}) error) int {
	starting, cut := context.WithCancel(ctx)
	defer cut()
	stop, ended := make(chan struct{}), make(chan error, 1)
	go func() { ended <- work(starting, stop) }()
	select {
	case err := <-ended:
		return c.ends(err, log)
	case <-signals:
		close(stop)
		cut()
		go log.Info("the controller stops, and a second signal ends it at once") // A line may hang.
	}
	select {
	case err := <-ended:
		return c.ends(err, log)
	case <-time.After(leaves):
		return c.fails(fmt.Errorf("the stop has not ended in %s: something hangs, and all is left as it is", leaves), log)
	case again := <-signals:
		return signalled + int(again.(syscall.Signal)) // It is one on every system.
	}
}

// ends gives the code of work that has ended.
func (c Command) ends(why error, log *slog.Logger) int {
	if why != nil {
		return c.fails(why, log)
	}
	return done
}
