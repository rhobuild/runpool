// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"

	"modernc.org/sqlite"
)

// statements are those of one transaction, up to the first that fails, which
// ends it. After some errors, as that of a full disk, SQLite has ended it by
// itself, and would keep each later statement alone: half of a change.
type statements struct {
	tx     *sql.Tx
	undone *atomic.Bool // since the transaction began
	failed error
}

func (s *statements) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.notice(ctx)
	result, err := s.tx.ExecContext(ctx, query, args...)
	s.judge(err)
	return result, err
}

func (s *statements) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	s.notice(ctx)
	rows, err := s.tx.QueryContext(ctx, query, args...)
	s.judge(err)
	return rows, err
}

func (s *statements) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	s.notice(ctx)
	row := s.tx.QueryRowContext(ctx, query, args...)
	s.judge(row.Err())
	return row
}

// PrepareContext is asked of whatever the generated code runs on, and that code
// prepares nothing.
func (s *statements) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("a statement that is prepared would fail with nobody to see it")
}

// notice sees that SQLite has ended the transaction while rows were read. Only
// whoever reads them has that error, and he may hide it.
func (s *statements) notice(ctx context.Context) {
	if s.undone.Load() {
		s.judge(cmp.Or(context.Cause(ctx), errUndone))
	}
}

var errUndone = errors.New("a read failed after its first row, and SQLite ended the transaction")

// judge ends the transaction after an error. database/sql then refuses all that
// is asked of it.
func (s *statements) judge(err error) {
	if err == nil || s.failed != nil {
		return
	}
	s.failed = err
	s.tx.Rollback() //nolint:errcheck // SQLite may have ended it already, and that is its error
}

// telling makes connections that call undone each time that SQLite goes back to
// what there was before a transaction, asked or not.
type telling struct {
	driver.Connector
	undone func()
}

func (t telling) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := t.Connector.Connect(ctx)
	if err == nil {
		conn.(sqlite.HookRegisterer).RegisterRollbackHook(t.undone)
	}
	return conn, err
}
