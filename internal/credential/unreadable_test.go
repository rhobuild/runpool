// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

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

	"github.com/rhobuild/runpool/v2/internal/config"
)

// entry is a file or a folder that a test describes, so that it may be of any
// user, whoever runs the test.
type entry struct {
	mode         fs.FileMode
	owner, group uint32
}

func (e entry) Name() string       { return "" }
func (e entry) Size() int64        { return 0 }
func (e entry) Mode() fs.FileMode  { return e.mode }
func (e entry) ModTime() time.Time { return time.Time{} }
func (e entry) IsDir() bool        { return false }
func (e entry) Sys() any           { return &syscall.Stat_t{Uid: e.owner, Gid: e.group} }

// refused is a user whom the system lets open nothing. What is not among the
// entries is a folder of root that anybody passes through, and one with no mode
// is not even described.
func refused(uid uint32, groups []int, entries map[string]entry) reader {
	return reader{
		uid: uid, gid: uint32(groups[0]), groups: groups,
		open: func(path string) (*os.File, error) {
			return nil, &fs.PathError{Op: "open", Path: path, Err: syscall.EACCES}
		},
		stat: func(path string) (fs.FileInfo, error) {
			at, ok := entries[path]
			if !ok {
				at = entry{mode: 0o755}
			}
			if at.mode == 0 {
				return nil, &fs.PathError{Op: "stat", Path: path, Err: syscall.EACCES}
			}
			return at, nil
		},
	}
}

// TestAnUnreadableFileSaysWhatToType: the error of the system is a "permission
// denied", which says neither whose the file is nor what opens it.
func TestAnUnreadableFileSaysWhatToType(t *testing.T) {
	const folder, file = "/run/secrets/runpool", "/run/secrets/runpool/token"
	const own, only = "sudo chown root:root " + file, "sudo chmod 600 " + file
	for _, test := range []struct {
		name, path string
		by         reader
		why        Reason
		says       string
		typed      []string
	}{
		{"a file of another user", file, refused(0, []int{0}, map[string]entry{file: {0o600, 1000, 1000}}),
			ClosedFile, "root, with no capability to pass over a mode, cannot open the secret file " + file +
				": it belongs to user 1000 and has the mode 0600", []string{own, only}},
		{"a file of the reader", file, refused(0, []int{0}, map[string]entry{file: {0o200, 0, 0}}),
			ClosedFile, "it belongs to user 0 and has the mode 0200", []string{own, only}},
		{"a file that is closed to the group of the reader", file, refused(0, []int{0, 7}, map[string]entry{file: {0o604, 1000, 7}}),
			ClosedFile, "it belongs to user 1000 and has the mode 0604", []string{own, only}},
		{"a reader that is not root", file, refused(1001, []int{1001}, map[string]entry{file: {0o600, 0, 0}}),
			ClosedFile, "user 1001 cannot open", []string{"sudo chown 1001 " + file, only}},
		{"a closed folder", file, refused(0, []int{0}, map[string]entry{folder: {0o700, 1000, 1000}}),
			ClosedFolder, "the folder " + folder + " belongs to user 1000 and has the mode 0700",
			[]string{own, only, "sudo chgrp root " + folder, "sudo chmod ug+x " + folder}},
		{"a closed folder and a reader that is not root", file, refused(1001, []int{1002, 7}, map[string]entry{folder: {0o700, 0, 0}}),
			ClosedFolder, "user 1001 cannot reach", []string{"sudo chown 1001 " + file, only, "sudo chgrp 1002 " + folder, "sudo chmod ug+x " + folder}},
		{"a closed folder with others below", folder + "/github/token", refused(0, []int{0}, map[string]entry{folder: {0o700, 1000, 1000}}),
			ClosedFolder, "the folder " + folder + " belongs", []string{
				"sudo chown root:root " + folder + "/github/token", "sudo chmod 600 " + folder + "/github/token",
				"sudo chgrp root " + folder + " " + folder + "/github", "sudo chmod ug+x " + folder + " " + folder + "/github"}},
		{"a path with a space and a quote", "/run/it's a token", refused(0, []int{0}, map[string]entry{"/run/it's a token": {0o600, 1000, 1000}}),
			ClosedFile, "the secret file /run/it's a token", []string{`sudo chown root:root '/run/it'\''s a token'`, `sudo chmod 600 '/run/it'\''s a token'`}},
		{"modes that let it in", file, refused(0, []int{0}, map[string]entry{file: {0o600, 0, 0}}), AnotherRule, "SELinux", nil},
		{"a link to a closed place", file, refused(0, []int{0}, map[string]entry{file: {}}), AnotherRule, "a link", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.by.read(test.path, false)
			closed, ok := errors.AsType[*Unreadable](err)
			if !ok || closed.Why != test.why || !strings.Contains(err.Error(), test.says) {
				t.Fatalf("got %v; want %s, and that it says %q", err, test.why, test.says)
			}
			if typed := closed.Commands(test.path); !slices.Equal(typed, test.typed) {
				t.Errorf("the commands are %q; want %q", typed, test.typed)
			}
			if said := strings.Join(test.typed, " && "); !strings.HasSuffix(err.Error(), said) || test.typed == nil && strings.Contains(err.Error(), "sudo") {
				t.Errorf("the error is %q; want its commands at the end: %q", err, said)
			}
		})
	}
}

// TestTheCommandsHaveThePathOfTheHost, for the file and for each folder: who
// knows the mounts of the container gives the one of the file.
func TestTheCommandsHaveThePathOfTheHost(t *testing.T) {
	const inside = "/run/secrets/runpool/github/token"
	_, err := refused(0, []int{0}, map[string]entry{"/run/secrets/runpool": {0o700, 1000, 1000}}).read(inside, false)
	closed, ok := errors.AsType[*Unreadable](err)
	if !ok {
		t.Fatalf("got %v", err)
	}
	want := []string{
		"sudo chown root:root '/srv/my files/secrets/github/token'",
		"sudo chmod 600 '/srv/my files/secrets/github/token'",
		"sudo chgrp root '/srv/my files/secrets' '/srv/my files/secrets/github'",
		"sudo chmod ug+x '/srv/my files/secrets' '/srv/my files/secrets/github'",
	}
	if typed := closed.Commands("/srv/my files/secrets/github/token"); !slices.Equal(typed, want) {
		t.Errorf("the commands are %q; want %q", typed, want)
	}
}

// TestARefusalOfAModeSaysWhoOwnsIt: a file that is only closed to others opens to
// its owner alone, and the controller may be another user.
func TestARefusalOfAModeSaysWhoOwnsIt(t *testing.T) {
	for owner, want := range map[uint32]string{0: "refuses; chmod 600, or", 1000: "chown it to uid 0 and chmod 600, or"} {
		err := checkSecretFileMetadata("/run/secrets/token", 0o644, owner, 0, config.CredentialFilePermissionsOwnerOnly)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a file of user %d: %v; want it to say %q", owner, err, want)
		}
	}
}
