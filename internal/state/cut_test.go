// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// cutInAChange gives the files of a store that has no log, as the copy of a former
// store has none yet when it takes its name. SQLite keeps there a journal beside it,
// which stays when a change is cut. This one makes the file longer.
func cutInAChange(t *testing.T) (files map[string]string, loops int) {
	return cutIn(t, "text || text")
}

// cutIn is cutInAChange of a long table, by what it writes there.
func cutIn(t *testing.T, text string) (files map[string]string, loops int) {
	t.Helper()
	dir := lived(t, form1)
	loops = rootOf(t, dir, "loops")
	byHand(t, dir, `PRAGMA journal_mode = DELETE; CREATE TABLE long (text TEXT) STRICT;
		INSERT INTO long WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100) SELECT hex(zeroblob(1000)) FROM n`)
	db, err := sql.Open("sqlite", filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// With no room in memory the change is in the file before its end, where its pages
	// do not fit together.
	if _, err := db.Exec("PRAGMA cache_size = 1; BEGIN; UPDATE host SET instance = 'half'; UPDATE long SET text = " + text); err != nil {
		t.Fatal(err)
	}
	return contents(t, dir), loops
}

func TestAChangeThatWasCutIsUndoneBeforeTheStoreIsJudged(t *testing.T) {
	files, loops := cutInAChange(t)
	cut := folder(t, files)
	if _, _, _, err := numbers(t.Context(), filepath.Join(cut, File), reads); err == nil {
		t.Fatal("nothing was cut")
	}
	if got := enter(t, controller(form1), cut).Instance(); got != "lived" {
		t.Errorf("the store has the instance %q", got)
	}
	files[File] = string(broken(files[File], loops))
	wants(t, refused(t, controller(form1), folder(t, files)), ErrDamaged)
}

// TestAChangeThatWasCutIsUndoneOrTold: a controller undoes it, and so does a command that
// writes beside one. The other two leave the folder as it is: one only reads, and one does
// not have the instance yet.
func TestAChangeThatWasCutIsUndoneOrTold(t *testing.T) {
	for change, text := range map[string]string{"that made the file longer": "text || text", "of the same length": "hex(randomblob(1000))"} {
		files, _ := cutIn(t, text)
		for name, by := range doors(form1) {
			t.Run(change+"/"+name, func(t *testing.T) {
				dir := folder(t, files)
				before := contents(t, dir)
				if name == "open" || name == "beside" {
					if got := enter(t, by, dir).Instance(); got != "lived" {
						t.Errorf("the store has the instance %q", got)
					}
					return
				}
				wants(t, refused(t, by, dir), ErrCut)
				unchanged(t, dir, before)
			})
		}
	}
}
