// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"io"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Machine is where a controller works, beside others and on a disk that is also theirs.
// Its store asks it as soon as it knows its instance.
type Machine interface {
	// Claim has the instance for this program alone until what it gives is closed. With an
	// error the store stays closed. A folder that was copied has the instance of the first
	// one, and a lock of its own.
	Claim(ctx context.Context, instance string) (io.Closer, error)
	// Free makes room on the disk, of what this instance has there. Whether there is any
	// then is for the store to find out. A controller alone asks for it.
	Free(ctx context.Context, instance string)
}

// claimFirst has the instance of a store before anything there changes. A move changes it,
// and so does SQLite once it may write: as it closes such a store it takes the log into the
// file, also for who is refused the instance.
func (s *Store) claimFirst(ctx context.Context, on Machine, how string) error {
	db, err := connect(s.path, how)
	if err != nil {
		return err
	}
	defer db.Close()
	instance, err := instanceOf(ctx, sqlitedb.New(db))
	if wasCut(err) {
		return ErrCut
	}
	if err != nil {
		return err
	}
	return s.claim(ctx, on, instance)
}

// claim has the instance of a store, once, when there is a machine to ask.
func (s *Store) claim(ctx context.Context, on Machine, instance string) (err error) {
	if on != nil && s.claimed == nil {
		s.claimed, err = on.Claim(ctx, instance)
	}
	return err
}
