// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package state is what Runpool remembers from one start to the next: one file
// of SQLite, in a folder that the operator keeps, which says to which instance
// it belongs. It holds no secret.
//
// There are four ways in, and one alone makes a store or moves it to a newer form.
// That one is of the controller, and has two names: OpenOn is Open on a machine that
// others share. A command that takes its place keeps every controller out, and has a way
// of its own. Each refuses the folder that internal/migration knows, and a file that this
// package does not know, before it changes anything.
package state

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

const (
	// File is the store in its folder.
	File = "state.db"
	// mark is the application_id of the file, RUNP in ASCII. The number of its
	// form is its user_version.
	mark = 0x52554E50
)

var (
	// ErrNoState is of a folder with no store, and with nothing that one left.
	ErrNoState = errors.New("there is no state of Runpool here: the controller makes it at its first start, with `" + compose.Up + "`")
	// ErrOnlyCopy is of a folder that has the copy of a former store, and no store.
	ErrOnlyCopy = errors.New("there is no state here, but there is a copy of a former one")
	// ErrOnlyLog is of a folder that has the log of a store, and no store.
	ErrOnlyLog = errors.New("there is no state here, but there is the log of one")
	// ErrNotOurs is of a file that another program made, or whose first page is
	// damaged. That page is where a store says whose it is, so nothing tells the two
	// apart.
	ErrNotOurs = errors.New("this is not a state of Runpool, or its beginning is damaged, and it was not changed: " +
		"if Runpool worked in this folder, copy it whole first; if not, give Runpool a folder of its own")
	// ErrDamaged is of a store in which SQLite finds a fault, or that does not say
	// which instance it is of, or that has a row with a text that cannot be read. It
	// promises no repair: one that opens again may have lost its instance and all that
	// it knew.
	ErrDamaged = errors.New("the state is damaged: stop Runpool and copy its whole folder before anything else")
	// ErrOlder is of a store that this version has not moved forward yet.
	ErrOlder = errors.New("an older version of Runpool wrote this state: the controller of this version moves it forward when it starts, with `" + compose.Up + "`")
	// ErrCut is of a store with a journal beside it, by which SQLite undoes a change that a
	// kill cut. One that was a copy until now has it where others have a log. Its pages say
	// nothing for sure until then, and whoever only looks undoes nothing.
	ErrCut = errors.New("a change of this state was cut before its end: the controller undoes it when it starts, with `" + compose.Up + "`")
	// ErrNewer is of a store that a newer version made or moved forward.
	ErrNewer = errors.New("a newer version of Runpool wrote this state, and it was not changed: start that version, or a newer one")
)

// Store is an open store. Its methods may be called at the same time.
type Store struct {
	path     string
	db       *sql.DB
	lock     *os.File  // none when the door asks for none
	claimed  io.Closer // the instance, when there is a machine to have it on
	form     int       // the one that it had when it was opened
	instance string
	running  sync.RWMutex // each call reads it, and Close writes it
	undone   atomic.Bool  // SQLite undid a transaction since the last one began
	keeper   keeper
	told     atomic.Pointer[func() (ends func())] // as Watch was given it, or nil
}

// door is what a way in may do, before it gives the store and after.
type door struct {
	mode    string // reads, writes or makes
	locks   bool   // it keeps every other controller out
	between seam.Between
	on      Machine                // whom the store asks for its instance and for room, or nil
	asks    func(dir string) error // the disk of a folder whether it has room, or nil for tryRoom
}

// Open is of the controller: it keeps every other one out of the folder, makes
// the store at its first start, refuses one that has a damaged page or says no
// instance, and moves forward the one of a former version.
func Open(ctx context.Context, dir string) (*Store, error) { return OpenOn(ctx, dir, nil) }

// OpenOn is Open on a machine that others share. The store claims its instance there before
// it is moved, and has it until it is closed. When the disk has no room for what SQLite makes
// beside a store, the machine is asked for some, and the store is opened once more. All the
// while the folder is held. No other failure asks for room, and neither does a folder that
// has no store yet, which has nothing to free.
func OpenOn(ctx context.Context, dir string, on Machine) (*Store, error) {
	return open(ctx, dir, door{mode: makes, locks: true, on: on}, forms())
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

// OpenThrough is OpenOn for the package statetest, which stands between the store
// and SQLite. To any other package it is OpenOn, since what it takes more is made in
// this folder alone.
func OpenThrough(ctx context.Context, dir string, between seam.Between, on Machine) (*Store, error) {
	return open(ctx, dir, door{mode: makes, locks: true, between: between, on: on}, forms())
}

func open(ctx context.Context, dir string, by door, forms []string) (*Store, error) {
	if err := migration.CheckVolume(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, File)
	if by.mode != makes {
		// The lock is a file, so a folder that is the wrong one is left before it.
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", dir, cmp.Or(nothingLeft(ctx, path), ErrNoState))
		}
	}
	s := &Store{path: path}
	if by.locks {
		lock, err := hold(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, by.judge(path, err))
		}
		s.lock = lock
	}
	err := by.judge(path, because(path, s.enter(ctx, by, forms)))
	if err != nil && by.mode == makes {
		err = s.enterFreeing(ctx, by, forms, err)
	}
	if err == nil {
		err = s.claim(ctx, by.on, s.instance) // one that was only made now
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, errors.Join(err, s.Close()))
	}
	return s, nil
}

// enter judges the file by a connection that cannot write, and only then takes
// the one that may: to connect for writing changes a file already.
func (s *Store) enter(ctx context.Context, by door, forms []string) error {
	mode, how := by.mode, reads
	if by.locks && mode != makes {
		// SQLite leaves two files beside a store that it only reads, and a command in the
		// place of the controller may be refused after this look. The other mode leaves
		// nothing. It takes no lock, so it is for who holds the folder.
		how = untouched
	}
	form, err := look(ctx, s.path, how, len(forms))
	former := 0 < form && form < len(forms)
	switch {
	case err != nil:
		return err
	case form == 0:
		if err := nothingLeft(ctx, s.path); err != nil || mode != makes {
			return cmp.Or(err, ErrNoState)
		}
	case former && mode != makes:
		return fmt.Errorf("%w (it is of form %d, and this version needs %d)", ErrOlder, form, len(forms))
	}
	if mode != reads {
		if err := writable(s.path); err != nil {
			return err
		}
	}
	if mode == makes && form > 0 {
		// While a damaged store says which instance it is of, a command reads what it
		// can of it, and an uninstall removes it.
		if err := intact(ctx, s.path); err != nil {
			return err
		}
	}
	if by.locks && form > 0 {
		if err := s.claimFirst(ctx, by.on, how); err != nil {
			return err
		}
	}
	if how == untouched {
		// SQLite changes the first page of a store that was a copy until now before it finds
		// no room for the files beside it.
		if err := by.room(s.path); err != nil {
			return err
		}
	}
	if former {
		if err := forward(ctx, s.path, form, forms); err != nil {
			return fmt.Errorf("move it from form %d to form %d: %w", form, len(forms), err)
		}
	}
	if s.db, err = connectTelling(s.path, mode, func() { s.undone.Store(true) }, by.between); err != nil {
		return err
	}
	// The first read of a connection goes through the whole log that a kill left. It
	// has the time that it needs, and the calls after it are held to their limit.
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version"); err != nil {
		return err
	}
	if form == 0 {
		if err := s.create(ctx, forms); err != nil {
			return err
		}
	}
	s.form = len(forms)
	if err := s.view(ctx, func(v *View) (err error) {
		s.instance, err = instanceOf(v.ctx, v.q)
		return err
	}); err != nil || mode != makes {
		return err
	}
	return spare(filepath.Dir(s.path), s.form)
}

// look gives the number of the form of a store, or 0 when there is none: no
// file, or one in which a start was cut before it had made its store. The mode is one
// that only reads.
func look(ctx context.Context, path, mode string, known int) (int, error) {
	switch file, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return 0, nil
	case err != nil:
		return 0, err
	case !file.Mode().IsRegular():
		// What a link leads to is in a folder that the lock does not hold.
		return 0, fmt.Errorf("%w (it is a link, a folder or another thing that is no file)", ErrNotOurs)
	case file.Size() == 0:
		// SQLite deletes the log beside such a file, also when it may only read.
		return 0, nil
	}
	id, form, tables, err := numbers(ctx, path, mode)
	if wasCut(err) {
		// SQLite makes a new file with a journal beside it, which stays when the
		// start is cut there. Only who writes may undo it, and nobody writes before
		// the file is judged, so it is judged as it is.
		id, form, tables, err = numbers(ctx, path, alone)
	}
	switch {
	case code(err) == sqlite3.SQLITE_NOTADB, code(err) == sqlite3.SQLITE_ERROR:
		// The second is of a file whose first page asks for a later SQLite.
		return 0, fmt.Errorf("%w (%w)", ErrNotOurs, err)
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
// leaves a file that the next one takes for none. Then it empties the log: until
// SQLite does, the file alone does not say that it is a store, and whoever loses
// its log would begin another instance.
func (s *Store) create(ctx context.Context, forms []string) error {
	id := make([]byte, 4)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := build(tx.ctx, tx.tx, 0, forms); err != nil {
			return err
		}
		if err := tx.q.AddHost(tx.ctx, hex.EncodeToString(id)); err != nil {
			return err
		}
		_, err := tx.tx.ExecContext(tx.ctx, fmt.Sprintf("PRAGMA application_id = %d", mark))
		return err
	}); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// instanceOf reads which instance a store is of. It is written as the store is
// made, so one that does not say it has lost its row, or the table, also when SQLite
// finds nothing wrong in its pages.
func instanceOf(ctx context.Context, q *sqlitedb.Queries) (string, error) {
	instance, err := q.Instance(ctx)
	if errors.Is(err, sql.ErrNoRows) || code(err) == sqlite3.SQLITE_ERROR {
		return "", fmt.Errorf("%w (it does not say which instance it is of: %w)", ErrDamaged, err)
	}
	return instance, err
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
	// The instance goes before the folder, so whoever comes into the folder finds it free.
	if s.claimed != nil {
		failed = append(failed, s.claimed.Close())
		s.claimed = nil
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
