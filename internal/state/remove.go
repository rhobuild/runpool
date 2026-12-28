// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"path/filepath"
)

// Remove is the last step of an uninstall: it closes the store and deletes it,
// with its copies. The file of the lock stays. The store is closed also when it
// fails, and then it is opened and removed again, as after a cut: until all the
// rest is gone, the file is there and whole.
//
// It waits for what goes on, as Close does, so no change calls it. Only a store
// that keeps every controller out is removed.
func (s *Store) Remove(ctx context.Context) error {
	s.running.Lock()
	defer s.running.Unlock()
	if s.lock == nil {
		return errors.New("a store is removed only by who keeps the controllers out")
	}
	return errors.Join(s.remove(ctx), s.end())
}

func (s *Store) remove(ctx context.Context) error {
	// While somebody else has the store open, what was changed last stays beside
	// the file, and the file without it could be half of a change. So all of it
	// goes to the file first.
	var busy bool
	var frames, moved int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &moved); err != nil {
		return err
	}
	if busy {
		return errors.New("another command reads the state: try again when it has ended")
	}
	if err := s.db.Close(); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	all, err := backups(dir)
	if err != nil {
		return err
	}
	rest := filesOf(s.path)[1:] // all but the store itself, which goes last
	for _, b := range all {
		rest = append(rest, b.path)
	}
	for _, step := range [][]string{rest, {s.path}} {
		if err := errors.Join(forget(step...), toDisk(dir)); err != nil {
			return err
		}
	}
	return nil
}
