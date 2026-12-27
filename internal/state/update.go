// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// limit ends a call on a store that does not answer, its wait included. SQLite
// hears it between two calls to the disk, and not in a commit: a disk that hangs
// holds the call for as long as it hangs.
const limit = 5 * time.Second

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
// Store, and for whatever goes on by this one.
func (s *Store) View(ctx context.Context, do func(*View) error) error {
	return s.transact(ctx, true, func(v View) error { return do(&v) })
}

// Update gives do a change of the store, which stays whole or not at all. An
// error, of do or of the store, says that nothing of it stayed, and the one of
// do is given as it is. The first statement that fails ends the change, also
// when do goes on. One case is open: when the disk fails as the change is kept,
// this program does not find it, and the next start may, unless another one was
// kept since.
//
// While do runs it has the only connection, so it calls neither Update nor View:
// they would wait for it until their limit. It does not call Close, which waits for
// do.
func (s *Store) Update(ctx context.Context, do func(*Tx) error) error {
	return s.transact(ctx, false, func(v View) error {
		return do(&Tx{v, time.Now().UTC().Truncate(time.Millisecond)})
	})
}

func (s *Store) transact(caller context.Context, readOnly bool, do func(View) error) error {
	if !s.running.TryRLock() {
		return errors.New("the store is being closed")
	}
	defer s.running.RUnlock()
	ctx, cancel := context.WithTimeout(caller, limit)
	defer cancel()
	// The connection is of this program alone, so who waits for it waits for another
	// call, and who has it waits for other programs.
	conn, err := s.db.Conn(ctx)
	if errors.Is(err, context.DeadlineExceeded) && caller.Err() == nil {
		err = fmt.Errorf("another call of this program has held the state for %s: %w", limit, err)
	}
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", err)
	}
	defer conn.Close()
	asked := time.Now()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if !readOnly {
		err = outwaited(caller, asked, err)
	}
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", err)
	}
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

// outwaited says of a change that could not begin that another program writes, and
// for how long it waited. The wait of SQLite is as long as the limit of a call, so
// either may end first. One that its caller left sooner says nothing of others.
func outwaited(caller context.Context, asked time.Time, err error) error {
	if !busy(err) && (caller.Err() != nil || !errors.Is(err, context.DeadlineExceeded)) {
		return err
	}
	return fmt.Errorf("another program has been writing in the state for %s: %w", time.Since(asked).Round(time.Second/10), err)
}
