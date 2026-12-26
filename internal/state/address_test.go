// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import "testing"

// TestEveryConnectionIsDurable asks what SQLite has in force, and asks each
// question of a connection of its own.
func TestEveryConnectionIsDurable(t *testing.T) {
	dir := t.TempDir()
	closed(t, enter(t, Open, dir))
	for name, by := range openers {
		want := map[string]string{"busy_timeout": "5000", "journal_mode": "wal"}
		if name != "read only" {
			want["synchronous"], want["foreign_keys"] = "2", "1" // 2 is FULL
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
