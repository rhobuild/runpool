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

// Intact gives ErrDamaged, with the first fault that it finds, for a store that no
// controller would serve. It reads all of it, and is for who has one by another door than
// that of the controller, which asks as it opens.
func (s *Store) Intact(ctx context.Context) error {
	if !s.running.TryRLock() {
		return errClosing
	}
	defer s.running.RUnlock()
	// It reads by a connection of its own, so a look tells first whether the store is still
	// open: with one that was closed, somebody else may have the folder.
	err := s.View(ctx, func(*View) error { return nil })
	if err == nil {
		err = intactBy(ctx, s.path, reads)
	}
	return because(s.path, err)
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

// firstFault gives what SQLite finds wrong first in a file, or nothing. Damage that
// keeps it from the check itself comes as an error.
func firstFault(ctx context.Context, db *sql.DB) (string, error) {
	var found string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&found); err != nil {
		return "", err
	}
	if found != "ok" {
		// A fault of a page comes below a line that names the database.
		return strings.TrimPrefix(found, "*** in database main ***\n"), nil
	}
	// SQLite opens a file of a later format for reading alone, whatever it was asked for, and
	// says so at the first change: https://sqlite.org/fileformat.html#file_format_version_numbers
	var later bool
	if err := db.QueryRowContext(ctx, "SELECT substr(data, 19, 1) > x'02' FROM sqlite_dbpage WHERE pgno = 1").Scan(&later); err != nil {
		return "", err
	}
	if later {
		return "its first page asks for a later SQLite", nil
	}
	return strayRow(ctx, db)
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
