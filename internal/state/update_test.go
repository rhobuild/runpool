// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAChangeIsThereAfterwards(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	if err := s.Update(t.Context(), func(tx *Tx) error { return rename(tx, "changed") }); err != nil {
		t.Fatal(err)
	}
	if got := named(t, s); got != "changed" {
		t.Errorf("the store has %q", got)
	}
	closed(t, s)
	if got := enter(t, OpenReadOnly, dir).Instance(); got != "changed" {
		t.Errorf("the store has %q once it is opened again", got)
	}
}

func TestAnErrorLeavesNothingBehind(t *testing.T) {
	own := errors.New("the caller has no more to do")
	for name, end := range map[string]func() error{
		"an error": func() error { return own },
		"a panic":  func() error { panic(own) },
	} {
		t.Run(name, func(t *testing.T) {
			// A change that is never ended holds the store, and costs no time here.
			inBubble(t, func(t bubble) {
				s := enter(t.T, Open, t.TempDir())
				err := func() (err error) {
					defer func() {
						if p := recover(); p != nil {
							err = p.(error)
						}
					}()
					return s.Update(t.Context(), func(tx *Tx) error {
						if err := rename(tx, "half"); err != nil {
							t.Error(err)
						}
						return end()
					})
				}()
				if err != own { //nolint:errorlint // the promise is that very error, with nothing around it
					t.Errorf("the error is %v; want that of the caller as it was", err)
				}
				if got := named(t.T, s); got != s.Instance() {
					t.Errorf("the store has %q, which was not ended", got)
				}
			})
		})
	}
}

func TestAStoreThatDoesNotAnswerIsLeft(t *testing.T) {
	for name, then := range map[string]func(*Tx) error{
		"with more to ask":    func(tx *Tx) error { return rename(tx, "late") },
		"with no more to ask": func(*Tx) error { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t bubble) {
				s := enter(t.T, Open, t.TempDir())
				wants(t.T, s.Update(t.Context(), func(tx *Tx) error {
					if err := rename(tx, "in time"); err != nil {
						t.Error(err)
					}
					t.pass(limit + time.Second)
					return then(tx)
				}), context.DeadlineExceeded)
				if got := named(t.T, s); got != s.Instance() {
					t.Errorf("the store has %q, from a change that ended with an error", got)
				}
			})
		})
	}
}

// TestAWriterWaitsBeforeItReads: two that read the same and then both write
// would end with one of them refused, after its work was done.
func TestAWriterWaitsBeforeItReads(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		first, second := enter(t.T, Open, dir), enter(t.T, OpenBeside, dir)
		began := func(ctx context.Context) (began bool, err error) {
			err = second.Update(ctx, func(*Tx) error { began = true; return nil })
			return began, err
		}
		if err := first.Update(t.Context(), func(tx *Tx) error {
			if _, err := tx.q.Instance(tx.ctx); err != nil {
				return err
			}
			short, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if began, err := began(short); began || !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("began: %t, with %v, while another change goes on; want it to wait", began, err)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
		if began, err := began(t.Context()); !began || err != nil {
			t.Errorf("began: %t, with %v, when nobody writes", began, err)
		}
	})
}

func TestAReaderWaitsForNobody(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		writer := enter(t.T, Open, dir)
		start := time.Now()
		if err := writer.Update(t.Context(), func(tx *Tx) error {
			if err := rename(tx, "not yet"); err != nil {
				return err
			}
			for name, by := range map[string]opener{"beside": OpenBeside, "read only": OpenReadOnly} {
				if got := named(t.T, enter(t.T, by, dir)); got != writer.Instance() {
					t.Errorf("%s: it sees %q before the change ended", name, got)
				}
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
		if waited := time.Since(start); waited > 0 {
			t.Errorf("they waited %s", waited)
		}
	})
}

func TestTheDoorThatReadsCannotWrite(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	before := contents(t, dir)[File]
	s := enter(t, OpenReadOnly, dir)
	if err := s.Update(t.Context(), func(tx *Tx) error { return rename(tx, "changed") }); err == nil {
		t.Error("it wrote")
	}
	closed(t, s)
	if contents(t, dir)[File] != before {
		t.Error("the file changed")
	}
}
