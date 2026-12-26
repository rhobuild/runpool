// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package state is what Runpool remembers from one start to the next: one file
// of SQLite, in a folder that the operator keeps, which says to which instance
// it belongs. It holds no secret.
//
// There are four ways in, and one alone makes a store or moves it to a newer form.
// Each refuses the folder that internal/migration knows, and a file that this
// package does not know, before it changes anything.
package state

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
)

const (
	// File is the store in its folder.
	File = "state.db"
	// mark is the application_id of the file, RUNP in ASCII. The number of its
	// form is its user_version.
	mark = 0x52554E50
)

var (
	// ErrNoState is of a folder where no store was ever finished.
	ErrNoState = errors.New("there is no state of Runpool here: `runpool serve` makes it at its first start")
	// ErrNotOurs is of a file that another program made.
	ErrNotOurs = errors.New("this file is not the state of Runpool, and was not changed: give Runpool a folder of its own")
	// ErrOlder is of a store that this version has not moved forward yet.
	ErrOlder = errors.New("an older version of Runpool wrote this state: `runpool serve` of this version moves it forward when it starts")
	// ErrNewer is of a store that a newer version made or moved forward.
	ErrNewer = errors.New("a newer version of Runpool wrote this state, and it was not changed: start that version, or a newer one")
)

// Store is an open store. Its methods may be called at the same time.
type Store struct {
	path     string
	db       *sql.DB
	lock     *os.File // none when the door asks for none
	form     int      // the one that it had when it was opened
	instance string
	running  sync.RWMutex // each call reads it, and Close writes it
	undone   atomic.Bool  // SQLite undid a transaction since the last one began
}

// door is what a way in may do, before it gives the store and after.
type door struct {
	mode    string // reads, writes or makes
	locks   bool   // it keeps every other controller out
	between seam.Between
}

// Open is of the controller: it keeps every other one out of the folder, makes
// the store at its first start, and moves forward the one of a former version.
func Open(ctx context.Context, dir string) (*Store, error) {
	return open(ctx, dir, door{mode: makes, locks: true}, forms())
}

// OpenExisting is of a command that takes the place of the controller. It keeps
// every controller out, as Open does, and makes and moves nothing.
func OpenExisting(ctx context.Context, dir string) (*Store, error) {
	return open(ctx, dir, door{mode: writes, locks: true}, forms())
}

// OpenBeside is of a command that writes while the controller runs.
func OpenBeside(ctx context.Context, dir string) (*Store, error) {
	return open(ctx, dir, door{mode: writes}, forms())
}

// OpenReadOnly is of a command that only tells what there is. SQLite itself
// refuses to write what is opened this way.
func OpenReadOnly(ctx context.Context, dir string) (*Store, error) {
	return open(ctx, dir, door{mode: reads}, forms())
}

// OpenThrough is Open for the package statetest, which stands between the store
// and SQLite. To any other package it is Open, since what it takes is made in
// this folder alone.
func OpenThrough(ctx context.Context, dir string, between seam.Between) (*Store, error) {
	return open(ctx, dir, door{mode: makes, locks: true, between: between}, forms())
}

func open(ctx context.Context, dir string, by door, forms []string) (*Store, error) {
	if err := migration.Volume(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, File)
	if by.mode != makes {
		// The lock is a file, so a folder that is the wrong one is left before it.
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", dir, ErrNoState)
		}
	}
	s := &Store{path: path}
	if by.locks {
		lock, err := hold(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		s.lock = lock
	}
	if err := s.enter(ctx, by.mode, by.between, forms); err != nil {
		return nil, fmt.Errorf("%s: %w", path, errors.Join(because(path, err), s.Close()))
	}
	return s, nil
}

// enter judges the file by a connection that cannot write, and only then takes
// the one that may: to connect for writing changes a file already.
func (s *Store) enter(ctx context.Context, mode string, between seam.Between, forms []string) error {
	form, err := look(ctx, s.path, len(forms))
	former := 0 < form && form < len(forms)
	switch {
	case err != nil:
		return err
	case form == 0 && mode != makes:
		return ErrNoState
	case former && mode != makes:
		return fmt.Errorf("%w (it is of form %d, and this version needs %d)", ErrOlder, form, len(forms))
	}
	if mode != reads {
		if err := writable(s.path); err != nil {
			return err
		}
	}
	if former {
		if err := forward(ctx, s.path, form, forms); err != nil {
			return fmt.Errorf("move it from form %d to form %d: %w", form, len(forms), err)
		}
	}
	if s.db, err = connectTelling(s.path, mode, func() { s.undone.Store(true) }, between); err != nil {
		return err
	}
	if form == 0 {
		if err := s.create(ctx, forms); err != nil {
			return err
		}
	}
	s.form = len(forms)
	if err := s.View(ctx, func(v *View) (err error) {
		s.instance, err = v.q.Instance(v.ctx)
		return err
	}); err != nil || mode != makes {
		return err
	}
	return spare(filepath.Dir(s.path), s.form)
}

// look gives the number of the form of a store, or 0 when there is none: no
// file, or one in which a start was cut before it had made its store.
func look(ctx context.Context, path string, known int) (int, error) {
	switch file, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return 0, nil
	case err != nil:
		return 0, err
	case !file.Mode().IsRegular():
		// What a link leads to is in a folder that the lock does not hold.
		return 0, fmt.Errorf("%w (it is a link, a folder or another thing that is no file)", ErrNotOurs)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	id, form, tables, err := numbers(ctx, path, reads)
	var failure *sqlite.Error
	if errors.As(err, &failure) && failure.Code() == sqlite3.SQLITE_READONLY_ROLLBACK {
		// SQLite makes a new file with a journal beside it, which stays when the
		// start is cut there. Only who writes may undo it, and nobody writes before
		// the file is judged, so it is judged as it is.
		id, form, tables, err = numbers(ctx, path, alone)
	}
	switch {
	case errors.As(err, &failure) && failure.Code() == sqlite3.SQLITE_NOTADB:
		return 0, ErrNotOurs
	case err != nil:
		return 0, err
	case id == 0 && form == 0 && tables == 0:
		return 0, nil
	case id != mark || form < 1:
		return 0, ErrNotOurs
	case form > known:
		return 0, fmt.Errorf("%w (it is of form %d, and this version knows up to %d)%s", ErrNewer, form, known, wayBack(ctx, path, form, known))
	}
	return form, nil
}

// numbers reads what tells whose a file is. One statement sees one moment, also
// while a controller makes the store.
func numbers(ctx context.Context, path, mode string) (id, form, tables int, err error) {
	db, err := connect(path, mode)
	if err != nil {
		return 0, 0, 0, err
	}
	defer db.Close()
	err = db.QueryRowContext(ctx, `SELECT application_id, user_version, (SELECT count(*) FROM sqlite_schema)
		FROM pragma_application_id, pragma_user_version`).Scan(&id, &form, &tables)
	return id, form, tables, err
}

// create makes the store whole or not at all, so that a start that was cut
// leaves a file that the next one takes for none.
func (s *Store) create(ctx context.Context, forms []string) error {
	id := make([]byte, 4)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	return s.Update(ctx, func(tx *Tx) error {
		if err := build(tx.ctx, tx.tx, 0, forms); err != nil {
			return err
		}
		if err := tx.q.AddHost(tx.ctx, hex.EncodeToString(id)); err != nil {
			return err
		}
		_, err := tx.tx.ExecContext(tx.ctx, fmt.Sprintf("PRAGMA application_id = %d", mark))
		return err
	})
}

// Instance is the name of this store among all others, 8 hexadecimal digits
// that never change. What Runpool makes in Docker and at GitHub carries it.
func (s *Store) Instance() string { return s.instance }

// Close waits for the changes and the looks that go on, ends the store and lets
// the next controller in, in that order. A sql.DB alone closes at once, and what
// goes on would still write.
func (s *Store) Close() error {
	s.running.Lock()
	defer s.running.Unlock()
	return s.end()
}

func (s *Store) end() error {
	var failed []error
	if s.db != nil {
		failed = append(failed, s.db.Close())
	}
	if s.lock != nil {
		failed = append(failed, release(s.lock))
		s.lock = nil
	}
	return errors.Join(failed...)
}

// connect gives the one connection of a store. The pool makes it at the first
// question, and makes it again the same way when it is lost.
func connect(path, mode string) (*sql.DB, error) {
	return connectTelling(path, mode, func() {}, seam.Between{})
}

// connectTelling is connect for who has to hear when SQLite undoes a transaction.
func connectTelling(path, mode string, undone func(), between seam.Between) (*sql.DB, error) {
	at, err := addressOf(path, mode)
	if err != nil {
		return nil, err
	}
	connector, err := sqlite.NewConnector(at)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(between.Connector(telling{connector, undone}))
	db.SetMaxOpenConns(1)
	return db, nil
}
