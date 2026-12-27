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
)

// nothingLeft refuses a folder that has no store, and has something of one. Whoever
// began an instance there would leave to nobody what the former one made in Docker
// and at GitHub. Runpool leaves no folder so: an uninstall deletes the store last.
func nothingLeft(ctx context.Context, path string) error {
	if err := noLog(path); err != nil {
		return err
	}
	return noCopy(ctx, filepath.Dir(path))
}

// noLog refuses the log of a store that is gone, or was cut to nothing. It has what
// was changed last, and SQLite would delete it. The log is asked for first: a store
// that is made meanwhile has its first page before it has a log.
func noLog(path string) error {
	log, err := sizeOf(path + "-wal")
	if err != nil || log == 0 {
		return err
	}
	store, err := sizeOf(path)
	if err != nil || store > 0 {
		return err
	}
	return fmt.Errorf("%w: copy the whole folder before anything else; to begin as a new instance, move %s-wal away", ErrOnlyLog, File)
}

// sizeOf gives the bytes of a file, and 0 when there is none.
func sizeOf(path string) (int64, error) {
	file, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return file.Size(), nil
}

// noCopy refuses the copy of a former store, which a later version would take away.
// Whoever goes back to it passes by here, between two steps.
func noCopy(ctx context.Context, dir string) error {
	all, err := backups(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var last backup
	for _, b := range all {
		if !b.half && b.next > last.next {
			last = b
		}
	}
	if last.path == "" {
		return nil
	}
	goOn := "to go on from it, " + putBack(last.path)
	if id, form, _, err := numbers(ctx, last.path, alone); err != nil || id != mark || form < 1 {
		// Under the name of the store it would be refused, or taken for none.
		goOn = filepath.Base(last.path) + " does not open as a state, so copy the whole folder before anything else"
	}
	return fmt.Errorf("%w: %s; to begin as a new instance, move it away", ErrOnlyCopy, goOn)
}
