// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// patience is for a kernel that does not end an answer. One that does ends it at once.
	patience = 10 * time.Second
	// readings is how many times the lists are read in search of two that are the same.
	readings = 10
)

var errSilent = fmt.Errorf("the kernel did not end its answer in %s", patience)

func read(ctx context.Context, open opener) (Networks, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, patience, errSilent)
	defer cancel()
	n, err := settled(ctx, open)
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx) // It closed the socket under whoever read.
	}
	if err != nil {
		return Networks{}, fmt.Errorf("the networks of the machine: %w", err)
	}
	return n, nil
}

// settled reads until two readings in a row are the same. The kernel marks a change that came
// while it gave the addresses or the next hops, and no other. Of the routes and the rules, what
// leaves may hide what stands after it, and a network that goes from one list to another may be
// in neither.
func settled(ctx context.Context, open opener) (Networks, error) {
	s, err := open(ctx, 0)
	if err != nil {
		return Networks{}, err
	}
	defer s.close()
	var last *Networks
	var asked uint32
	for range readings {
		now, err := reading(s, &asked)
		switch {
		case errors.Is(err, errInterrupted):
			last = nil
		case err != nil:
			return Networks{}, err
		case last != nil && now.equal(*last):
			return now, nil
		default:
			last = &now
		}
	}
	return Networks{}, fmt.Errorf("they changed during each of %d readings", readings)
}

// reading asks for each list once. asked counts the questions, and gives each its number.
func reading(s socket, asked *uint32) (Networks, error) {
	var all []named
	for _, l := range lists {
		*asked++
		a := answer{list: l, sequence: *asked}
		if err := a.whole(s); err != nil && !a.absent(err) {
			return Networks{}, fmt.Errorf("its %s: %w", l.name, err)
		}
		all = append(all, a.named...)
	}
	return gather(all), nil
}

// whole asks the question, and takes every part of its answer.
func (a *answer) whole(s socket) error {
	if err := s.send(a.list.ask(a.sequence)); err != nil {
		return err
	}
	for {
		text, err := next(s)
		if err != nil {
			return err
		}
		if last, err := a.take(text); last || err != nil {
			return err
		}
	}
}
