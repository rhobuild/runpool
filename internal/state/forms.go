// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

//go:embed forms/000001.sql
var form1 string

// forms gives the text of each form of the store. The number of one is its
// place, from 1, and each moves forward what the one before it made. sqlc reads
// the same files, so the queries are written against these tables. One that a
// release had never changes: what comes after it is a file of its own.
func forms() []string { return []string{form1} }

// forward moves a store that has a former form to the last one, after a copy of
// what it was. All that it lacks and the new number are one change, so the file
// has at each moment the whole form of one version.
//
// A table is made again by dropping it, and with the keys on SQLite would then
// empty what points at it. So the change goes by a connection that judges no
// key, since inside a change SQLite ignores that switch, and all are judged at
// its end. It has the time that it needs: a store that is larger than a limit
// could never move.
func forward(ctx context.Context, path string, has int, forms []string) error {
	db, err := connect(path, moves)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // after a commit there is nothing to undo, and that is its error
	// From here on nobody else writes, so the copy lacks nothing that was told as
	// done.
	if err := keep(ctx, path, has, len(forms)); err != nil {
		return fmt.Errorf("copy it first: %w", err)
	}
	if err := change(ctx, tx, has, forms); err != nil {
		// The store stays as it was. A copy more of it would only take the room that
		// the former version needs.
		return errors.Join(err, forget(copyBefore(path, len(forms))))
	}
	return tx.Commit()
}

// change makes the forms that a store lacks, and judges the keys after them.
func change(ctx context.Context, tx *sql.Tx, has int, forms []string) error {
	if err := build(ctx, tx, has, forms); err != nil {
		return err
	}
	var from, to string
	switch err := tx.QueryRowContext(ctx, `SELECT "table", parent FROM pragma_foreign_key_check`).Scan(&from, &to); {
	case err == nil:
		return fmt.Errorf("it would leave a row of %s that points at none of %s", from, to)
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return nil
}

// build makes each form that a store lacks, in the change of its caller, and
// writes the number of the last.
func build(ctx context.Context, tx sqlitedb.DBTX, has int, forms []string) error {
	for i, form := range forms[has:] {
		if _, err := tx.ExecContext(ctx, form); err != nil {
			return fmt.Errorf("form %d: %w", has+i+1, err)
		}
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(forms)))
	return err
}
