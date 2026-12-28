// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package credential

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
)

// entry is a file or a folder that a test describes, so that it may be of any user.
type entry struct {
	mode  fs.FileMode
	owner uint32
}

func (e entry) Name() string       { return "" }
func (e entry) Size() int64        { return 0 }
func (e entry) Mode() fs.FileMode  { return e.mode }
func (e entry) ModTime() time.Time { return time.Time{} }
func (e entry) IsDir() bool        { return false }
func (e entry) Sys() any           { return &syscall.Stat_t{Uid: e.owner, Gid: e.owner} }

// described is a disk that opens nothing, where all but these is of root and lets anybody pass.
type described map[string]entry

func (described) OpenFile(path string, _ int, _ fs.FileMode) (*os.File, error) {
	return nil, &fs.PathError{Op: "open", Path: path, Err: syscall.EACCES}
}

func (d described) Stat(path string) (fs.FileInfo, error) {
	if at, is := d[path]; is {
		return at, nil
	}
	return entry{mode: 0o755}, nil
}

// TestAnUnreadableFileSaysWhatToType: the "permission denied" of the system says neither whose the
// file is nor what opens it. The commands take the path of the host, which may be another.
func TestAnUnreadableFileSaysWhatToType(t *testing.T) {
	const folder, file = "/run/secrets/runpool", "/run/secrets/runpool/github/token"
	for name, test := range map[string]struct {
		user, group uint32
		on          described
		says        string
		host        string
		typed       []string
	}{
		"a file of another user": {0, 0, described{file: {0o600, 1000}},
			"root, with no capability to pass over a mode, cannot open the secret file " + file + ": it belongs to user 1000 and has the mode 0600",
			"/srv/it's a token", []string{`sudo chown root:root '/srv/it'\''s a token'`, `sudo chmod 600 '/srv/it'\''s a token'`}},
		"a folder that is closed, with another below": {1001, 1002, described{folder: {0o700, 1000}},
			"user 1001 cannot reach the secret file " + file + ": the folder " + folder + " belongs to user 1000 and has the mode 0700",
			"/srv/secrets/github/token", []string{"sudo chown 1001 /srv/secrets/github/token", "sudo chmod 600 /srv/secrets/github/token",
				"sudo chgrp 1002 /srv/secrets /srv/secrets/github", "sudo chmod ug+x /srv/secrets /srv/secrets/github"}},
		"a folder that is closed to root": {0, 0, described{"/run/secrets/runpool/github": {0o700, 1000}},
			"the folder /run/secrets/runpool/github belongs to user 1000",
			"/srv/token", []string{"sudo chown root:root /srv/token", "sudo chmod 600 /srv/token", "sudo chgrp root /srv", "sudo chmod ug+x /srv"}},
		"modes that let it in": {0, 0, described{}, "SELinux", "/srv/token", nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := reader{regularfile.Reader{User: test.user, Group: test.group, Groups: []int{int(test.group)}}, test.on}.read(file, false)
			closed, is := errors.AsType[*Unreadable](err)
			if !is || !strings.Contains(err.Error(), test.says) || !strings.HasSuffix(err.Error(), strings.Join(closed.Commands(file), " && ")) {
				t.Fatalf("got %v; want it to say %q, and its commands", err, test.says)
			}
			if typed := closed.Commands(test.host); !slices.Equal(typed, test.typed) {
				t.Errorf("the commands are %q; want %q", typed, test.typed)
			}
		})
	}
}
