// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"errors"
	"fmt"
	"syscall"
)

// errInterrupted is of a list that changed while the kernel gave it, so that it may lack what
// was there all the time.
var errInterrupted = errors.New("they changed while they were read")

// answer is what comes for one question, in parts.
type answer[T any] struct {
	list        list[T]
	sequence    uint32 // the number of the question
	found       []T
	begun       bool // an entry came, whether something was found in it or not
	interrupted bool
}

// take reads one part, and says whether it was the last. Nothing but the word of the kernel
// that it has ended makes a list whole.
func (a *answer[T]) take(part []byte) (last bool, err error) {
	all, err := messages(part)
	if err != nil {
		return false, err
	}
	for _, m := range all {
		if m.sequence != a.sequence {
			continue // It answers another question.
		}
		a.interrupted = a.interrupted || m.flags&flagInterrupted != 0
		switch m.kind {
		case kindNothing:
		case kindError: // With 0 it says that it took the question, and the list is still to come.
			if err := failure(m.body); err != nil {
				return false, err
			}
		case kindDone:
			if err := failure(m.body); err != nil {
				return false, fmt.Errorf("the list ends before its end: %w", err)
			}
			if a.interrupted {
				return false, errInterrupted
			}
			return true, nil
		case a.list.entry:
			a.begun = true
			if err := a.add(m.body); err != nil {
				return false, err
			}
		default:
			return false, fmt.Errorf("a message of the kind %d is no answer", m.kind)
		}
	}
	return false, nil
}

// absent reports whether the kernel was built without the list, which then names nothing.
func (a *answer[T]) absent(err error) bool {
	none := errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EOPNOTSUPP)
	return none && a.list.optional && !a.begun
}

func (a *answer[T]) add(entry []byte) error {
	if len(entry) < a.list.fixed {
		return fmt.Errorf("one of them has %d bytes", len(entry))
	}
	if entry[0] != a.list.family {
		return nil
	}
	values, err := attributes(entry[a.list.fixed:])
	if err != nil {
		return err
	}
	found, err := a.list.read(entry[:a.list.fixed], values)
	a.found = append(a.found, found...)
	return err
}
