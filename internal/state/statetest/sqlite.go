// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package statetest

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
)

// connector makes connections of SQLite that fail as the plan says.
type connector struct {
	driver.Connector
	plan *plan
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	made, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	to := made.(connection)
	if _, err := to.ExecContext(ctx, unshared, nil); err != nil {
		return nil, errors.Join(err, to.Close())
	}
	return &conn{connection: to, plan: c.plan, kept: map[string]statement{}}, nil
}

// unshared has SQLite ask the system for no lock in each transaction, and wait for no disk. Both are for
// other programs and for a loss of power, and a store of a test has neither. What it writes is the same.
const unshared = "PRAGMA locking_mode = exclusive; PRAGMA synchronous = off"

// connection is all that database/sql may ask of a connection of SQLite. It asks
// only for what it finds, and does without the rest in another way.
type connection interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	Serialize() ([]byte, error)
	IsReadOnly(schema string) (bool, error)
}

// atOnce is the context of what SQLite does in no time of a bubble, so that no limit ends meanwhile. To
// listen for its end takes a goroutine for each statement. database/sql listens between two of them.
func atOnce(ctx context.Context) context.Context {
	return context.WithoutCancel(ctx) //nolint:forbidigo // a stop finds the statement over, and not at its middle
}

type conn struct {
	connection
	plan   *plan
	tx     driver.Tx            // the last that began
	writes []string             // the names of its statements that write, each once in a row
	kept   map[string]statement // those that SQLite has read, and nil for one that is running
}

func (c *conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	call := Writes
	if opts.ReadOnly {
		call = Reads
	}
	fault := c.plan.came(call)
	if fault != nil && fault.form != done {
		return nil, fault.answer(ctx)
	}
	began, err := c.connection.BeginTx(atOnce(ctx), opts)
	if err != nil {
		return nil, err
	}
	c.tx, c.writes = began, nil
	return &tx{Tx: began, conn: c, ctx: ctx, writes: call == Writes, late: fault}, nil
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.asks(ctx, query); err != nil {
		return nil, err
	}
	if s := c.takes(query); s != nil {
		defer c.keeps(query, s)
		return s.ExecContext(atOnce(ctx), args)
	}
	return c.connection.ExecContext(atOnce(ctx), query, args)
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := c.asks(ctx, query); err != nil {
		return nil, err
	}
	if s := c.takes(query); s != nil {
		read, err := s.QueryContext(atOnce(ctx), args)
		if err != nil {
			c.keeps(query, s)
			return nil, err
		}
		return &rows{Rows: read, conn: c, ctx: ctx, over: func() { c.keeps(query, s) }}, nil
	}
	read, err := c.connection.QueryContext(atOnce(ctx), query, args)
	if err != nil {
		return nil, err
	}
	return &rows{Rows: read, conn: c, ctx: ctx, over: func() {}}, nil
}

// asks is of a statement, whose name sqlc writes in a line before it. The first one of a file has an
// empty line between the two.
func (c *conn) asks(ctx context.Context, query string) error {
	line, statement, _ := strings.Cut(query, "\n")
	if named, is := strings.CutPrefix(line, "-- name: "); is && !strings.HasPrefix(strings.TrimSpace(statement), "SELECT") {
		name, _, _ := strings.Cut(named, " ")
		c.writes = slices.Compact(append(c.writes, name))
	}
	return c.fail(ctx, Statements)
}

// fail is the error of a statement or of a row, if it has one. SQLite has then
// ended the transaction by itself, as it does on a disk that is full or fails,
// and would keep alone whatever is asked next.
func (c *conn) fail(ctx context.Context, call Call) error {
	fault := c.plan.came(call)
	if fault == nil {
		return nil
	}
	err := fault.answer(ctx)
	c.tx.Rollback() //nolint:errcheck // the test has the error that it asked for
	return err
}

type tx struct {
	driver.Tx
	conn   *conn
	ctx    context.Context
	writes bool
	late   *Fault // the one of its beginning that reaches its end
}

func (t *tx) Commit() error {
	fault := t.late
	if t.writes {
		if own := t.conn.plan.came(Commits, t.conn.writes...); own != nil {
			fault = own
		}
	}
	if fault == nil || fault.form == hangs {
		if err := t.Tx.Commit(); err != nil || !t.writes {
			return err
		}
		if fault != nil { // The change is kept once the disk goes on, whatever the context of the call says.
			<-fault.goesOn
		}
		return t.conn.plan.keep(t.conn.Serialize)
	}
	with, unread := t.conn.Serialize()
	err := fault.answer(t.ctx)
	t.Tx.Rollback() //nolint:errcheck // the test has the error that it asked for
	if t.writes && fault.form == done {
		without, unreadToo := t.conn.Serialize()
		if failed := errors.Join(unread, unreadToo); failed != nil {
			return failed
		}
		t.conn.plan.lose(with, without)
	}
	return err
}

type rows struct {
	driver.Rows
	conn  *conn
	ctx   context.Context
	first bool   // it was given
	over  func() // is told once they are closed
}

func (r *rows) Close() error {
	defer r.over()
	return r.Rows.Close()
}

func (r *rows) Next(row []driver.Value) error {
	if r.first {
		if err := r.conn.fail(r.ctx, Rows); err != nil {
			return err
		}
	}
	r.first = true
	return r.Rows.Next(row)
}
