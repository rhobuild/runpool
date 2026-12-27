// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"net/url"
	"path/filepath"
)

// The modes in which SQLite opens a file, by its own names. The third alone makes
// one that is not there. The last two are of no store that is given to a caller:
// one reads the bytes of the file and looks at no other beside it, and one writes
// with no key judged, to move a store to another form.
const (
	reads  = "ro"
	writes = "rw"
	makes  = "rwc"
	alone  = "immutable"
	moves  = "moves"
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
