// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// A copy has the number of the form that came after it. Until it was judged it
// has another name, beside which SQLite keeps a journal while it writes.
const (
	copyName = "before-form-%d.db"
	unjudged = ".partial"
)

var copyPattern = regexp.MustCompile(`^before-form-(\d+)\.db(\.partial(?:-journal)?)?$`)

// copyBefore names the copy of a store of before a form.
func copyBefore(path string, form int) string {
	return filepath.Join(filepath.Dir(path), fmt.Sprintf(copyName, form))
}

// keep writes a copy of a store as it is, for whoever has to go back to the
// version that wrote it. It takes its name when it is whole and on the disk, and
// takes the place of the one that a former try left: the store lived on since.
func keep(ctx context.Context, path string, has, next int) (err error) {
	// SQLite would read a relative path that begins with file: as an address.
	whole, err := filepath.Abs(copyBefore(path, next))
	if err != nil {
		return err
	}
	half := whole + unjudged
	if err := forget(half, half+"-journal"); err != nil {
		return err
	}
	// A copy that fails may have filled the disk, where the former version could
	// not start again.
	defer func() { err = errors.Join(err, forget(half, half+"-journal")) }()
	db, err := connect(path, reads)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", half); err != nil {
		return err
	}
	if err := sound(ctx, half, has); err != nil {
		return fmt.Errorf("the copy is not sound: %w", err)
	}
	if err := toDisk(half); err != nil {
		return err
	}
	if err := os.Rename(half, whole); err != nil {
		return err
	}
	return toDisk(filepath.Dir(whole))
}

// sound judges a copy: that it is ours, of the form that the store had, and that
// SQLite finds nothing wrong in its pages.
func sound(ctx context.Context, path string, form int) error {
	id, has, _, err := numbers(ctx, path, reads)
	if err != nil {
		return err
	}
	if id != mark || has != form {
		return fmt.Errorf("it has the mark %#x and form %d; want %#x and %d", id, has, mark, form)
	}
	db, err := connect(path, reads)
	if err != nil {
		return err
	}
	defer db.Close()
	fault, err := firstFault(ctx, db)
	if err != nil || fault == "" {
		return err
	}
	return errors.New(fault)
}

// putBack says how a copy takes the place of the store. The log goes too: SQLite
// would read it into the copy, which would then have what the store had.
func putBack(copied string) string {
	return fmt.Sprintf("delete %[1]s, %[1]s-wal and %[1]s-shm, and rename %[2]s to %[1]s", File, filepath.Base(copied))
}

// wayBack says how a former version gets its store again, when the copy that it
// can open is still there.
func wayBack(ctx context.Context, path string, form, known int) string {
	copied := copyBefore(path, form)
	id, has, _, err := numbers(ctx, copied, alone)
	if err != nil || id != mark || has > known {
		return ""
	}
	return ". To go back, which loses what was done since: stop Runpool, " + putBack(copied)
}

// backup is a file of the folder that holds a copy, or one that was cut.
type backup struct {
	path string
	next int // the form that the store took after it
	half bool
}

func backups(dir string) ([]backup, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var all []backup
	for _, entry := range entries {
		name := copyPattern.FindStringSubmatch(entry.Name())
		if name == nil {
			continue
		}
		if next, err := strconv.Atoi(name[1]); err == nil { // a larger number is no form
			all = append(all, backup{filepath.Join(dir, entry.Name()), next, name[2] != ""})
		}
	}
	return all, nil
}

// spare takes away the copies of before the forms that the store has left behind,
// so that one stays. Those of a version that knows more are for it to judge.
func spare(dir string, form int) error {
	all, err := backups(dir)
	if err != nil {
		return err
	}
	for _, b := range all {
		if b.half || b.next < form {
			if err := forget(b.path); err != nil {
				return err
			}
		}
	}
	return nil
}

// forget deletes files, and is content when one is not there.
func forget(paths ...string) error {
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// toDisk waits until the disk has a file, or the names of a folder, so that a
// power cut takes back neither. A test puts another in its place to see when.
var toDisk = func(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
