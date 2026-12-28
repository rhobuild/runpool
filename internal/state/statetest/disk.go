// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package statetest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
)

// OnDisk gives state.OpenOn on a disk that has no room for as long as full says
// so. What fails there is the last step of an opening, and the store judges the rest of
// its folder as it does on any disk. Once it is open it writes, however full the disk.
func OnDisk(full func() bool) func(ctx context.Context, dir string, on state.Machine) (*state.Store, error) {
	return func(ctx context.Context, dir string, on state.Machine) (*state.Store, error) {
		return state.OpenThrough(ctx, dir, seam.Put(func(sqlite driver.Connector) driver.Connector {
			return disk{sqlite, full}
		}), on)
	}
}

// disk makes connections of SQLite while it has room.
type disk struct {
	driver.Connector
	full func() bool
}

func (d disk) Connect(ctx context.Context) (driver.Conn, error) {
	if d.full() {
		return nil, noRoom(ctx)
	}
	return d.Connector.Connect(ctx)
}

// noRoom is the error of SQLite itself for a disk that is full, from a store in memory
// that may have no page more.
func noRoom(ctx context.Context) error {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA max_page_count = 1; CREATE TABLE any (thing); CREATE TABLE more (thing)"); err == nil {
		err = fmt.Errorf("SQLite found room for more than one page")
	}
	return err
}
