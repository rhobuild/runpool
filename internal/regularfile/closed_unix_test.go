// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package regularfile

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
)

// thing is a file or a folder of any user, whoever runs the test.
type thing struct {
	fs.FileInfo
	mode         fs.FileMode
	owner, group uint32
}

func (t thing) Mode() fs.FileMode { return t.mode }
func (t thing) Sys() any          { return &syscall.Stat_t{Uid: t.owner, Gid: t.group} }

// things are a disk. What it does not have is a folder that anybody passes through.
type things map[string]thing

func (things) OpenFile(string, int, fs.FileMode) (*os.File, error) { return nil, fs.ErrPermission }

func (all things) Stat(path string) (fs.FileInfo, error) {
	one, is := all[path]
	if is && one.mode == 0 {
		return nil, fs.ErrPermission // it leads to a closed place
	}
	if !is {
		one.mode = fs.ModeDir | 0o755
	}
	return one, nil
}

// TestTheOneThatIsClosedIsFound, and nothing else is, so nobody opens more than that.
func TestTheOneThatIsClosedIsFound(t *testing.T) {
	const path = "/srv/runpool/files/a"
	runpool := Reader{User: 7, Group: 8, Groups: []int{8, 9}}
	for name, test := range map[string]struct {
		by   Reader
		on   things
		want string
	}{
		"a file of another user":                {runpool, things{path: {mode: 0o640, owner: 1, group: 1}}, path},
		"a file of its own":                     {runpool, things{path: {mode: 0o044, owner: 7, group: 9}}, path},
		"a file of one of its groups":           {runpool, things{path: {mode: 0o604, owner: 1, group: 9}}, path},
		"the first of two closed folders":       {runpool, things{"/srv/runpool": {mode: fs.ModeDir | 0o754}, "/srv/runpool/files": {mode: fs.ModeDir | 0o700}, path: {mode: 0o600}}, "/srv/runpool"},
		"a folder that it may read and no more": {runpool, things{"/srv/runpool/files": {mode: fs.ModeDir | 0o644}}, "/srv/runpool/files"},
		"nothing, by any mode":                  {runpool, things{path: {mode: 0o004}, "/srv/runpool": {mode: fs.ModeDir | 0o001}}, ""},
		"nothing that is seen":                  {runpool, things{path: {}}, ""},
		"nothing, where a mode says nothing":    {Reader{User: 7, Modeless: true}, things{path: {mode: 0o200, owner: 7}}, ""},
	} {
		at, info := test.by.Closed(test.on, path+"/")
		if at != test.want || (info == nil) != (test.want == "") {
			t.Errorf("%s: it says %q, %v; want %q", name, at, info, test.want)
		}
	}
}
