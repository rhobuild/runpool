// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"modernc.org/sqlite/vfs"
)

// The modes in which SQLite opens a file, by its own names. The third alone makes
// one that is not there. The last three are of no store that is given to a caller:
// one reads the bytes of the file and looks at no other beside it, one reads the file
// with its log and makes nothing beside them, and one writes with no key judged, to
// move a store to another form.
const (
	reads     = "ro"
	writes    = "rw"
	makes     = "rwc"
	alone     = "immutable"
	untouched = "untouched"
	moves     = "moves"
)

// addressOf says which file to open and how, in the form that the driver reads.
// What it asks for is asked of each connection, so none is ever without it.
//
//   - busy_timeout: wait for whoever writes, and no longer than limit.
//   - temp_store(memory): what SQLite sorts, or may have to undo, is in memory. It
//     would be in a folder for temporary files, and a container whose root is
//     read-only may have none, or one that is smaller than the store.
//   - _txlock=immediate: a change waits before it reads and not after, when it
//     would hold something that has changed since.
//   - journal_mode(wal): who reads and who writes do not wait for each other.
//   - journal_size_limit: the log grows while somebody reads, and gives back what
//     is over this once it was emptied. SQLite empties it at 1,000 pages by itself,
//     which are a little less.
//   - synchronous(full): what was told as done is there after a power cut. On
//     macOS, where no controller serves, the disk may still hold it in its cache.
//   - foreign_keys: SQLite judges them only when it is asked, and moves does not.
//   - vfs, locking_mode(exclusive): SQLite keeps the index of the log in memory, where
//     it makes a file otherwise, only for a program that has the store for itself. The
//     files of onlyRead take no lock of the system, so to another program it is so in
//     name alone, and none waits. In this one a second such connection to the store
//     waits for the first, and is refused after busy_timeout.
//   - ignore_check_constraints: intact judges no row by a CHECK, and by a connection that
//     may write it would.
//
// The path is absolute, since the first part of a relative one would be the name
// of a server, and is escaped, since a folder may have a ? or a # in its name.
func addressOf(path, mode string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	ask := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)", "temp_store(memory)"}}
	switch mode {
	case alone:
		ask.Set("mode", reads)
		ask.Set("immutable", "1")
	case untouched:
		files, err := onlyRead()
		if err != nil {
			return "", err
		}
		ask.Set("mode", writes)
		ask.Set("vfs", files)
		ask.Add("_pragma", "locking_mode(exclusive)")
		ask.Add("_pragma", "ignore_check_constraints(1)")
	case writes, makes, moves:
		keys := "foreign_keys(1)"
		if mode == moves {
			ask.Set("mode", writes)
			keys = "foreign_keys(0)"
		}
		ask.Set("_txlock", "immediate")
		for _, pragma := range []string{"journal_mode(wal)", "journal_size_limit(4194304)", "synchronous(full)", keys} {
			ask.Add("_pragma", pragma)
		}
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: ask.Encode()}).String(), nil
}

// onlyRead gives the name by which SQLite knows the files of the machine as ones that it
// may write, and that take no change. It reads less of a store that it may not write: no
// CHECK of a table, and not that the first page asks for a later SQLite. The program has
// one for all its connections.
var onlyRead = sync.OnceValues(func() (string, error) {
	name, _, err := vfs.Register(files{})
	return name, err
})

type files struct{}

// Open gives the log that a store lacks as an empty one, since SQLite would make it.
func (files) Open(name string, flags vfs.OpenFlag) (vfs.File, vfs.OpenFlag, error) {
	file, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) && strings.HasSuffix(name, "-wal") {
		file, err = os.Open(os.DevNull)
	}
	if err != nil {
		return nil, flags, err
	}
	return unchanging{file}, flags, nil
}

func (files) Delete(string, bool) error { return fs.ErrPermission }

func (files) Access(name string, _ vfs.AccessFlag) (bool, error) {
	_, err := os.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (files) FullPathname(name string) (string, error) { return filepath.Abs(name) }

// unchanging is a file that refuses each change. SQLite would take the log into the store
// as it closes it, and goes on when it cannot.
type unchanging struct{ *os.File }

func (unchanging) WriteAt([]byte, int64) (int, error) { return 0, fs.ErrPermission }
func (unchanging) Truncate(int64) error               { return fs.ErrPermission }
func (unchanging) Sync(vfs.SyncFlag) error            { return nil }

func (u unchanging) Size() (int64, error) {
	about, err := u.Stat()
	if err != nil {
		return 0, err
	}
	return about.Size(), nil
}
