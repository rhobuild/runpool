// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"net/url"
	"path/filepath"
)

// The modes in which SQLite opens a file, by its own names. The third alone makes
// one that is not there. The last reads the bytes of the file and looks at no
// other beside it, so it is for a look and not for a store.
const (
	reads  = "ro"
	writes = "rw"
	makes  = "rwc"
	alone  = "immutable"
)

// address says which file to open and how, in the form that the driver reads.
// What it asks for is asked of each connection, so none is ever without it.
//
//   - busy_timeout: wait for whoever writes, and no longer than limit.
//   - _txlock=immediate: a change waits before it reads and not after, when it
//     would hold something that has changed since.
//   - journal_mode(wal): who reads and who writes do not wait for each other.
//   - synchronous(full): what was told as done is there after a power cut. On
//     macOS, where no controller serves, the disk may still hold it in its cache.
//   - foreign_keys: SQLite does not judge them unless it is asked.
//
// The path is absolute, since the first part of a relative one would be the name
// of a server, and is escaped, since a folder may have a ? or a # in its name.
func address(path, mode string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	ask := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)"}}
	switch mode {
	case alone:
		ask.Set("mode", reads)
		ask.Set("immutable", "1")
	case writes, makes:
		ask.Set("_txlock", "immediate")
		for _, pragma := range []string{"journal_mode(wal)", "synchronous(full)", "foreign_keys(1)"} {
			ask.Add("_pragma", pragma)
		}
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: ask.Encode()}).String(), nil
}
