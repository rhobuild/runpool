// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// intact has SQLite read every page of a store, compare each index with its table,
// and look for the row at which each key points. One with a damaged page opens like
// any other, and serves until somebody asks for what is in it. One with an index that
// lacks rows, as a disk that lost a write leaves it, serves without them and says
// nothing, and so does one that lost the target of a scale set.
//
// It goes by a connection that cannot write, so what is damaged stays as it was
// found. By such a one SQLite judges the types of a row and what may not be NULL,
// and no CHECK. It has the time that it needs: with a limit, a store that is large
// for its disk could never start.
func intact(ctx context.Context, path string) error {
	err := intactBy(ctx, path, reads)
	if code(err) == sqlite3.SQLITE_READONLY_ROLLBACK {
		// A change was cut, and its pages say nothing until who writes has undone it.
		err = intactBy(ctx, path, writes)
	}
	return err
}

func intactBy(ctx context.Context, path, mode string) error {
	db, err := connect(path, mode)
	if err != nil {
		return err
	}
	defer db.Close()
	fault, err := firstFault(ctx, db)
	if code(err)&0xff == sqlite3.SQLITE_ERROR {
		// The check is one text, so what SQLite does not understand is of the store, as a
		// table whose definition was damaged.
		return fmt.Errorf("%w (%w)", ErrDamaged, err)
	}
	if err != nil {
		return err
	}
	if fault != "" {
		return fmt.Errorf("%w (%s)", ErrDamaged, fault)
	}
	_, err = instanceOf(ctx, sqlitedb.New(db))
	return err
}

// takesChanges refuses a store whose first page asks for a later SQLite. This one opens
// it for reading alone, whatever it was asked for, and says so at the first change.
func takesChanges(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(sqlite any) error {
		readOnly, err := sqlite.(interface {
			IsReadOnly(schema string) (bool, error)
		}).IsReadOnly("main")
		if readOnly {
			return fmt.Errorf("%w (its first page asks for a later SQLite)", ErrDamaged)
		}
		return err
	})
}

// firstFault gives what SQLite finds wrong first in a file, or nothing. Damage that
// keeps it from the check itself comes as an error.
func firstFault(ctx context.Context, db *sql.DB) (string, error) {
	var found string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&found); err != nil {
		return "", err
	}
	if found == "ok" {
		return strayRow(ctx, db)
	}
	// A fault of a page comes below a line that names the database.
	return strings.TrimPrefix(found, "*** in database main ***\n"), nil
}

// strayRow says which row points at none, if there is one. SQLite judges a key as it
// writes, and only for a program that has asked it to.
func strayRow(ctx context.Context, db sqlitedb.DBTX) (string, error) {
	var from, to string
	err := db.QueryRowContext(ctx, `SELECT "table", parent FROM pragma_foreign_key_check`).Scan(&from, &to)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("a row of %s that points at none of %s", from, to), nil
}
