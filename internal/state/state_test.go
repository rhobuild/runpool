// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// opener is one of the four ways in.
type opener func(context.Context, string) (*Store, error)

var openers = map[string]opener{
	"open": Open, "existing": OpenExisting, "beside": OpenBeside, "read only": OpenReadOnly,
}

// enter opens a store that the test closes at its end, if it did not before.
func enter(t *testing.T, by opener, dir string) *Store {
	t.Helper()
	s, err := by(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// refused opens what has to be refused, and gives the error.
func refused(t *testing.T, by opener, dir string) error {
	t.Helper()
	s, err := by(t.Context(), dir)
	if err == nil {
		s.Close()
		t.Fatal("it was opened")
	}
	return err
}

func closed(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// folder makes one with these files in it.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// contents gives each file of a folder with its bytes.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		text, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = string(text)
	}
	return files
}

// byHand runs statements on the file of a store as another program would.
func byHand(t *testing.T, dir, statements string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(statements); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// bubble runs a test on a clock that moves only when nobody has work to do. The
// driver waits for a file by the clock of Go, so that wait costs no time either.
type bubble struct{ *testing.T }

func inBubble(t *testing.T, body func(bubble)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { body(bubble{t}) })
}

// pass lets the simulated clock go on. It belongs to a bubble, so nothing
// outside one can wait by it.
func (b bubble) pass(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
}

// rename writes, by hand, the one text that a store has.
func rename(tx *Tx, instance string) error {
	_, err := tx.tx.ExecContext(tx.ctx, "UPDATE host SET instance = ?", instance)
	return err
}

// named reads what a store says of itself now, and not when it was opened.
func named(t *testing.T, s *Store) string {
	t.Helper()
	var instance string
	if err := s.View(t.Context(), func(v *View) (err error) {
		instance, err = v.q.Instance(v.ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return instance
}

func wants(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("the error is %v; want %v", err, want)
	}
}

// copied puts the store of one folder, which nobody has open, in another.
func copied(t *testing.T, from, to string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(to, File), []byte(contents(t, from)[File]), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, base, name string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
