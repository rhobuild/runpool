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
	// readings is how many times what changes meanwhile is read, in search of one that is whole.
	readings = 10
)

var errSilent = fmt.Errorf("the kernel did not end its answer in %s", patience)

func read(ctx context.Context, open opener) (Networks, error) {
	return patiently(ctx, open, "the networks of the machine", settled)
}

// patiently opens a socket for the questions of ask, and says of what they are when they come
// to nothing.
func patiently[T any](ctx context.Context, open opener, what string, ask func(s socket) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, patience, errSilent)
	defer cancel()
	s, err := open(ctx, 0)
	if err == nil {
		defer s.close()
		var found T
		if found, err = ask(s); err == nil {
			return found, nil
		}
	}
	if ctx.Err() != nil {
		err = context.Cause(ctx) // It closed the socket under whoever read.
	}
	var none T
	return none, fmt.Errorf("%s: %w", what, err)
}

// settled reads until two readings in a row are the same. The kernel marks a change that came
// while it gave the addresses or the next hops, and no other. Of the routes and the rules, what
// leaves may hide what stands after it, and a network that goes from one list to another may be
// in neither.
func settled(s socket) (Networks, error) {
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
		a := answer[named]{list: l, sequence: *asked}
		if err := a.whole(s); err != nil && !a.absent(err) {
			return Networks{}, fmt.Errorf("its %s: %w", l.name, err)
		}
		all = append(all, a.found...)
	}
	return gather(all), nil
}

// unchanged reads one list until nothing changed meanwhile. One such reading is enough for the
// interfaces and for the addresses: the kernel marks each answer during which one of them came or left.
func unchanged[T any](s socket, l list[T], asked *uint32) ([]T, error) {
	for range readings {
		*asked++
		a := answer[T]{list: l, sequence: *asked}
		err := a.whole(s)
		if errors.Is(err, errInterrupted) {
			continue
		}
		if err != nil && !a.absent(err) {
			return nil, fmt.Errorf("its %s: %w", l.name, err)
		}
		return a.found, nil
	}
	return nil, fmt.Errorf("its %s changed during each of %d readings", l.name, readings)
}

// whole asks the question, and takes every part of its answer.
func (a *answer[T]) whole(s socket) error {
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
