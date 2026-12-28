// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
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

// TestAChangeInsideAnotherChangesNothing: the one that it is in has the connection, also
// once its limit has ended it.
func TestAChangeInsideAnotherChangesNothing(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		wants(t.T, s.Update(t.Context(), func(*Tx) error {
			t.pass(time.Second)
			wants(t.T, s.Update(t.Context(), func(tx *Tx) error { return rename(tx, "inside") }), context.DeadlineExceeded)
			return nil
		}), context.DeadlineExceeded)
		if got := named(t.T, s); got != s.Instance() {
			t.Errorf("the store has %q", got)
		}
	})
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

// TestAChangeSaysWhoKeptItFromItsBeginning, since what a person does then is not
// the same. One that its caller left sooner has waited too little to blame anybody.
func TestAChangeSaysWhoKeptItFromItsBeginning(t *testing.T) {
	const another, own = "another program has been writing in the state for ", "another call of this program has held the state for "
	nothing := func(*Tx) error { return nil }
	for name, test := range map[string]struct {
		looks, writes, leaves time.Duration // of this program, of another one, and of the caller
		says                  string
	}{
		"another program":                      {writes: time.Minute, says: another + "5s: "},
		"a call of this one":                   {looks: time.Minute, says: own + "5s: "},
		"a call of this one, and then":         {looks: 3010 * time.Millisecond, writes: time.Minute, says: another + "2s: "},
		"another, for a caller who left":       {writes: time.Minute, leaves: time.Second},
		"a call of this one, for one who left": {looks: time.Minute, leaves: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t bubble) {
				dir := t.TempDir()
				s, other := enter(t.T, Open, dir), enter(t.T, OpenBeside, dir)
				ctx, ends := context.WithTimeout(t.Context(), cmp.Or(test.leaves, time.Hour))
				defer ends()
				if test.writes > 0 {
					tx, err := other.db.Begin()
					if err != nil {
						t.Fatal(err)
					}
					defer tx.Rollback() //nolint:errcheck // it only holds the store
				}
				var looks sync.WaitGroup
				defer looks.Wait()
				if test.looks > 0 {
					began := make(chan struct{})
					looks.Go(func() {
						s.View(t.Context(), func(*View) error { close(began); t.pass(test.looks); return nil }) //nolint:errcheck // it only holds the connection
					})
					<-began
				}
				err := s.Update(ctx, nothing)
				if err == nil || !strings.Contains(err.Error(), test.says) {
					t.Errorf("the error is %v; want one that says %q", err, test.says)
				}
				if test.says == own+"5s: " {
					wants(t.T, err, context.DeadlineExceeded)
				}
				if test.says == "" && err != nil && (strings.Contains(err.Error(), another) || strings.Contains(err.Error(), own)) {
					t.Errorf("a caller who left hears %v", err)
				}
			})
		})
	}
}

// TestACallBehindAnotherSaysWhoKeepsBoth: the one before it has the connection, and waits for
// another program too. What is told is of now, and not of a wait that is over.
func TestACallBehindAnotherSaysWhoKeepsBoth(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s, other := enter(t.T, Open, dir), enter(t.T, OpenBeside, dir)
		tx, err := other.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback() //nolint:errcheck // it only holds the store
		var calls sync.WaitGroup
		waits := func() {
			calls.Go(func() {
				const want = "another program has been writing in the state for 5s: "
				if err := s.Update(t.Context(), func(*Tx) error { return nil }); err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("the error is %v; want one that says %q", err, want)
				}
			})
		}
		waits()
		t.pass(time.Second) // It has the connection, and those that come now are behind it.
		waits()
		waits()
		calls.Wait()
		t.pass(time.Hour)
		waits()
		calls.Wait()
		began := time.Now()
		time.AfterFunc(2*time.Second, func() { tx.Rollback() }) //nolint:errcheck // the wait below ends by it
		update(t.T, s, func(*Tx) error {                        // It has waited for the other program, which writes no more.
			for _, want := range []string{"another program has been writing in the state for 2s: ", "another call of this program has held the state for 1s: "} {
				if err := s.keeper.blamed(t.Context(), began, context.DeadlineExceeded); !strings.Contains(err.Error(), want) {
					t.Errorf("behind one that writes the error is %v; want one that says %q", err, want)
				}
				t.pass(time.Second)
			}
			return nil
		})
	})
}

// TestACallBehindManyOthersSaysHowLongTheyKeptIt, all of them together, though each one has the
// state for a moment.
func TestACallBehindManyOthersSaysHowLongTheyKeptIt(t *testing.T) {
	inBubble(t, func(t bubble) {
		s, errs := enter(t.T, Open, t.TempDir()), make(chan error, 20)
		for range cap(errs) {
			go func() {
				errs <- s.Update(t.Context(), func(*Tx) error { t.pass(1100 * time.Millisecond); return nil })
			}()
		}
		blamed := 0
		for range cap(errs) {
			err := <-errs
			if err == nil || !strings.HasPrefix(err.Error(), "begin a transaction: ") {
				continue // It had its turn.
			}
			blamed++
			if want := "another call of this program has held the state for 5s: "; !strings.Contains(err.Error(), want) {
				t.Errorf("the error is %v; want one that says %q", err, want)
			}
		}
		if blamed < 10 {
			t.Errorf("%d calls waited until their limit; want more", blamed)
		}
		began := time.Now()
		t.pass(limit)
		s.keeper.asks() // The last of them has the connection just now, and no answer yet.
		if err := s.keeper.blamed(t.Context(), began, context.DeadlineExceeded); !strings.Contains(err.Error(), "another call of this program has held the state for 5s: ") {
			t.Errorf("as another one asks, the error is %v", err)
		}
	})
}

// TestAStartSaysThatAnotherProgramHoldsTheState at each step where it may be so.
// Only a store that has no log yet is held from who connects, as the copy of a former
// one when it has just taken its name.
func TestAStartSaysThatAnotherProgramHoldsTheState(t *testing.T) {
	for name, test := range map[string]struct {
		journal, holds string
		by             map[string]opener
	}{
		"it writes, before a move":        {"WAL", "BEGIN IMMEDIATE", map[string]opener{"open": controller(first, second)}},
		"it writes, and there is no log":  {"DELETE", "BEGIN IMMEDIATE", doors(first)},
		"it reads, and there is no log":   {"DELETE", "BEGIN; SELECT * FROM host", doors(first)},
		"it lets nobody read, and no log": {"DELETE", "BEGIN EXCLUSIVE", doors(first)},
	} {
		for door, by := range test.by {
			t.Run(name+"/"+door, func(t *testing.T) {
				inBubble(t, func(t bubble) {
					dir := lived(t.T, first)
					byHand(t.T, dir, "PRAGMA journal_mode = "+test.journal)
					other, err := sql.Open("sqlite", filepath.Join(dir, File))
					if err != nil {
						t.Fatal(err)
					}
					defer other.Close()
					other.SetMaxOpenConns(1)
					if _, err := other.Exec(test.holds); err != nil {
						t.Fatal(err)
					}
					if door == "read only" && test.holds != "BEGIN EXCLUSIVE" {
						closed(t.T, enter(t.T, by, dir))
						return
					}
					if err := refused(t.T, by, dir); !strings.Contains(err.Error(), "another program holds the state") {
						t.Errorf("the start ends with %v", err)
					}
				})
			})
		}
	}
}

// slow is SQLite where a connection takes long, as one that reads a large log does.
type slow struct {
	driver.Connector
	wait func()
}

func (s slow) Connect(ctx context.Context) (driver.Conn, error) {
	defer s.wait()
	return s.Connector.Connect(ctx)
}

// TestALargeLogHasTheTimeThatItNeeds: SQLite reads all that a kill left in it, before
// the first answer.
func TestALargeLogHasTheTimeThatItNeeds(t *testing.T) {
	for _, mode := range []string{makes, writes, reads} {
		t.Run(mode, func(t *testing.T) {
			inBubble(t, func(t bubble) {
				large := seam.Put(func(sqlite driver.Connector) driver.Connector {
					return slow{sqlite, func() { t.pass(2 * limit) }}
				})
				dir, began := lived(t.T, form1), time.Now()
				if got := enter(t.T, knows(door{mode: mode, between: large}, form1), dir).Instance(); got != "lived" {
					t.Errorf("the store has the instance %q", got)
				}
				if took := time.Since(began); took < 2*limit {
					t.Errorf("the store took %s, so nothing was slow", took)
				}
			})
		})
	}
}

// TestAnotherProgramIsKnownByEachOfItsNumbers has SQLite refuse a change of what
// another program changed since it was read, by another number than a plain wait.
func TestAnotherProgramIsKnownByEachOfItsNumbers(t *testing.T) {
	dir := t.TempDir()
	s, other := enter(t, Open, dir), enter(t, OpenBeside, dir)
	late, err := s.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true}) // so it does not wait before it reads
	if err != nil {
		t.Fatal(err)
	}
	defer late.Rollback() //nolint:errcheck // nothing of it is to stay
	if _, err := late.Exec("SELECT * FROM host"); err != nil {
		t.Fatal(err)
	}
	update(t, other, func(tx *Tx) error { return rename(tx, "since then") })
	_, err = late.Exec("UPDATE host SET instance = 'late'")
	if code(err) == sqlite3.SQLITE_BUSY || !busy(err) {
		t.Errorf("%v has the number %d, and is of another program: %t", err, code(err), busy(err))
	}
	if err := new(keeper).blamed(t.Context(), time.Now(), err); !strings.Contains(err.Error(), "another program has been writing") {
		t.Errorf("a change that ends with it says %v", err)
	}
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
