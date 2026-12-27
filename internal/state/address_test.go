// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"path/filepath"
	"testing"
)

// TestEveryConnectionIsDurable asks what SQLite has in force, and asks each
// question of a connection of its own.
func TestEveryConnectionIsDurable(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	for name, by := range openers {
		want := map[string]string{"busy_timeout": "5000", "journal_mode": "wal", "temp_store": "2"} // 2 is MEMORY
		if name != "read only" {
			want["synchronous"], want["foreign_keys"], want["journal_size_limit"] = "2", "1", "4194304" // 2 is FULL
		}
		s := enter(t, by, dir)
		s.db.SetMaxIdleConns(0)
		for pragma, want := range want {
			var got string
			if err := s.db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s: %s is %s; want %s", name, pragma, got, want)
			}
		}
		closed(t, s)
	}
}

// TestAMoveIsDurableAndJudgesNoKey: a form that makes a table again drops the one
// that others point at.
func TestAMoveIsDurableAndJudgesNoKey(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	db, err := connect(filepath.Join(dir, File), moves)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{db: db}
	for pragma, want := range map[string]string{"busy_timeout": "5000", "journal_mode": "wal", "journal_size_limit": "4194304", "synchronous": "2", "foreign_keys": "0", "temp_store": "2"} {
		holds(t, s, "PRAGMA "+pragma, want)
	}
}
