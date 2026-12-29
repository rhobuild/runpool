// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// limit ends a call on a store that does not answer, its wait included. SQLite
// hears it between two calls to the disk, and not in a commit: a disk that hangs
// holds the call for as long as it hangs, and only Watch tells of it.
const limit = 5 * time.Second

var errClosing = errors.New("the store is being closed")

// Watch has begins called as each View and each Update begins, from now on, and what it
// gave as that one ends. Behind one that hangs every other ends at its limit, as it does
// behind many that are slow, so no error says that one never ends. Neither of the two
// functions may call the store.
func (s *Store) Watch(begins func() (ends func())) { s.told.Store(&begins) }

// View is one look at the store: all that it reads is of one moment. It is good
// until the function that it was given to returns.
type View struct {
	ctx context.Context
	tx  *statements
	q   *sqlitedb.Queries
}

// Tx is one change of the store, and reads what a View does. Only a Tx can
// write, so nothing is written outside a transaction.
type Tx struct {
	View
	now time.Time // the one moment of all that it writes, in whole milliseconds
}

// View gives do a look at the store. It waits for nobody who writes by another
// Store, and for whatever goes on by this one. Its error names the file, with what to
// do when that is damaged, and says of a limit that the disk may be slow.
func (s *Store) View(ctx context.Context, do func(*View) error) error {
	return s.located(s.view(ctx, do))
}

func (s *Store) view(ctx context.Context, do func(*View) error) error {
	return s.transact(ctx, true, func(v View) error { return do(&v) })
}

// Update gives do a change of the store, which stays whole or not at all. An
// error, of do or of the store, says that nothing of it stayed, and the one of
// do is given as it is. The first statement that fails ends the change, also
// when do goes on. One case is open: when the disk fails as the change is kept,
// this program does not find it, and the next start may, unless another one was
// kept since.
//
// While do runs it has the only connection, so it calls neither Update, View nor
// Intact: they would wait for it until their limit. It does not call Close, which
// waits for do.
func (s *Store) Update(ctx context.Context, do func(*Tx) error) error {
	return s.transact(ctx, false, func(v View) error {
		return do(&Tx{v, time.Now().UTC().Truncate(time.Millisecond)})
	})
}

func (s *Store) transact(caller context.Context, readOnly bool, do func(View) error) (err error) {
	if begins := s.told.Load(); begins != nil {
		defer (*begins)()()
	}
	if !s.running.TryRLock() {
		return errClosing
	}
	defer s.running.RUnlock()
	ctx, cancel := context.WithTimeout(caller, limit)
	defer cancel()
	asked := time.Now()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", s.keeper.blamed(caller, asked, err))
	}
	defer conn.Close()
	if readOnly {
		// From here on it waits for the disk alone. The error of a change is given as it is.
		defer func() {
			if err != nil && ctx.Err() != nil && caller.Err() == nil {
				err = fmt.Errorf("the state gave no answer in %s, as when its disk is slow or hangs: %w", limit, err)
			}
		}()
	} else {
		s.keeper.asks()
	}
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil && !readOnly {
		err = s.keeper.blamed(caller, asked, err)
	}
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", err)
	}
	s.keeper.begins()
	// Before the answer, also after a panic: the end of the context would do it
	// too, but a moment later.
	defer tx.Rollback() //nolint:errcheck // after a commit there is nothing to undo, and that is its error
	s.undone.Store(false)
	// A door with no lock may be open while a newer version moves the store, and
	// what this one would write or read is then of tables that are no longer so.
	var form int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&form); err != nil {
		return fmt.Errorf("ask for its form: %w", err)
	}
	if form != s.form {
		return fmt.Errorf("%w (it was of form %d when it was opened, and is of form %d)", ErrNewer, s.form, form)
	}
	given := &statements{tx: tx, undone: &s.undone}
	if err := do(View{ctx, given, sqlitedb.New(given)}); err != nil {
		return err
	}
	if given.notice(ctx); given.failed != nil {
		return fmt.Errorf("a statement failed, and ended the transaction: %w", given.failed)
	}
	if err := tx.Commit(); err != nil {
		if ended := context.Cause(ctx); ended != nil {
			err = ended // it says why, where database/sql says only that the transaction is over
		}
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// keeper is who keeps a call from its beginning. The connection is of this program alone,
// so who waits for it waits for another call. That one has it while it waits for another
// program to write no more, and then all of them wait for that program.
type keeper struct {
	mu     sync.Mutex
	waits  time.Time // since when whoever has the connection waits for another program to write no more, or none
	theirs time.Time // since when another program kept it waiting, the last time that one did
	ours   time.Time // and since when none does
}

// shortest is the least time that the error of a call that could not begin tells apart. Each
// change asks whether another program writes, and an answer that comes sooner was no wait:
// after many short changes a call would else blame the last of them alone, for no time at all.
const shortest = time.Second / 10

// asks is of whoever has the connection, before it may write. One that waited in vain leaves
// the wait to the next one.
func (k *keeper) asks() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.waits.IsZero() {
		k.waits = time.Now()
	}
}

// begins is of whoever has the connection, once it has its transaction.
func (k *keeper) begins() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.another() {
		k.theirs, k.ours = k.waits, time.Now()
	}
	k.waits = time.Time{}
}

func (k *keeper) another() bool { return !k.waits.IsZero() && time.Since(k.waits) >= shortest }

// blamed says of a call that could not begin who keeps it now, and for how long of its wait.
// That of SQLite is as long as the limit of a call, so either may end first. One that its
// caller left sooner says nothing of others.
func (k *keeper) blamed(caller context.Context, asked time.Time, err error) error {
	if !busy(err) && (caller.Err() != nil || !errors.Is(err, context.DeadlineExceeded)) {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	const program = "another program has been writing in the state"
	who, since := "another call of this program has held the state", k.ours
	switch {
	case k.another() || busy(err):
		who, since = program, k.waits
	case time.Since(k.ours) < shortest: // The other program has only just let it go.
		who, since = program, k.theirs
	}
	if since.After(asked) {
		asked = since
	}
	return fmt.Errorf("%s for %s: %w", who, time.Since(asked).Round(shortest), err)
}
