// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package regularfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Reader is a user that opens files. Its groups have the one that it runs as.
type Reader struct {
	User, Group uint32
	Groups      []int
	// Modeless is for a system whose modes do not say who may read a file.
	Modeless bool
}

// ThisProcess is the user that Runpool runs as.
func ThisProcess() Reader {
	groups, err := os.Getgroups()
	if err != nil {
		groups = nil // the group that it runs as is still known
	}
	return Reader{User: uint32(os.Geteuid()), Group: uint32(os.Getegid()), Groups: append(groups, os.Getegid()), Modeless: modeless}
}

// Closed finds what keeps the reader from a path that the system did not let it open:
// the first folder on the way whose mode does not let it pass, or else what is at the
// path, when its mode does not let it be read. There is no info when no mode says why:
// it may be an access list, a link to a closed place, or a security module.
func (r Reader) Closed(on Disk, path string) (at string, info fs.FileInfo) {
	if r.Modeless {
		return "", nil
	}
	path = filepath.Clean(path)
	way := []string{path}
	for at := path; at != filepath.Dir(at); at = filepath.Dir(at) {
		way = append(way, filepath.Dir(at))
	}
	for _, at := range slices.Backward(way) {
		info, err := on.Stat(at)
		if err != nil {
			break
		}
		need := fs.FileMode(0o1)
		if at == path {
			need = 0o4
		}
		if !r.may(need, info) {
			return at, info
		}
	}
	return "", nil
}

// may says whether a mode gives the reader what it needs, one bit of the three.
// The system looks at the bits of the owner, of the group or of the others,
// whichever the reader is first, and at no more.
func (r Reader) may(need fs.FileMode, info fs.FileInfo) bool {
	owner, group := Owner(info)
	switch {
	case owner == r.User:
		need <<= 6
	case slices.Contains(r.Groups, int(group)):
		need <<= 3
	}
	return info.Mode()&need != 0
}
