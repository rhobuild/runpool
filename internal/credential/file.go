// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// maxSecretFileBytes bounds what a wrong mount can make the controller hold. A
// token or a key is many orders of magnitude smaller.
const maxSecretFileBytes = 1 << 20

// Read gives the secret that a file holds, without the space around it. It
// refuses a file whose mode gives anything to its group or to others, unless
// othersMayRead. What it may not open, or refuses for its mode, is an
// *Unreadable, which has the commands that correct it. On a system whose modes do not
// say who may read a file, none is read unless othersMayRead.
func Read(path string, othersMayRead bool) (secret.Text, error) {
	return thisProcess().read(path, othersMayRead)
}

// ReadIf gives the secret that a file holds, without the space around it, once
// accept has let its mode and its owner pass. A file with nothing in it gives the
// zero Text. It is for the configuration of 1.x, which has rules of its own for a
// mode, and leaves with it.
func ReadIf(path string, accept func(fs.FileInfo) error) (secret.Text, error) {
	return thisProcess().readIf(path, accept)
}

// reader is a user that opens files, and what it asks the system. Its groups
// have the one that it runs as, which is gid.
type reader struct {
	uid, gid uint32
	groups   []int
	modeless bool // the mode of a file does not say who may read it
	open     func(path string) (*os.File, error)
	stat     func(path string) (fs.FileInfo, error)
}

func thisProcess() reader {
	groups, err := os.Getgroups()
	if err != nil {
		groups = nil // the group that it runs as is still known
	}
	return reader{
		uid: uint32(os.Geteuid()), gid: uint32(os.Getegid()), groups: append(groups, os.Getegid()), modeless: modeless, stat: os.Stat,
		// Without O_NONBLOCK a pipe holds whoever opens it until somebody
		// writes there. It changes nothing for a regular file.
		open: func(path string) (*os.File, error) { return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) },
	}
}

func (r reader) read(path string, othersMayRead bool) (secret.Text, error) {
	text, err := r.readIf(path, func(info fs.FileInfo) error {
		switch {
		case othersMayRead:
			return nil
		case r.modeless:
			return fmt.Errorf("this system does not say who may read the secret file %s; unsafeFilePermissions has it read all the same", path)
		case info.Mode().Perm()&0o077 != 0:
			return r.unreadable(path, OpenToOthers, info)
		}
		return nil
	})
	if err == nil && text.IsZero() {
		err = fmt.Errorf("secret file %s is empty", path)
	}
	return text, err
}

// readIf reads by the descriptor that accept judged, so the bytes are those of the
// file whose mode and owner passed.
func (r reader) readIf(path string, accept func(fs.FileInfo) error) (secret.Text, error) {
	file, info, err := r.openRegular(path)
	if err != nil {
		return secret.Text{}, err
	}
	defer file.Close()
	if err := accept(info); err != nil {
		return secret.Text{}, err
	}
	data, err := contents(file, path)
	return secret.Hide(strings.TrimSpace(string(data))), err
}

// openRegular opens a regular file, and says what it is by the descriptor that
// will be read: a path may lead to another file from one moment to the next.
func (r reader) openRegular(path string) (*os.File, fs.FileInfo, error) {
	file, err := r.open(path)
	if !r.modeless && errors.Is(err, fs.ErrPermission) {
		return nil, nil, r.whyClosed(path)
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil {
		err = regular(path, info)
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

func regular(path string, info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("secret file %s is not a regular file", path)
	}
	return nil
}

func contents(file io.Reader, path string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxSecretFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSecretFileBytes {
		return nil, fmt.Errorf("secret file %s exceeds the %d-byte limit", path, maxSecretFileBytes)
	}
	return data, nil
}

// whyClosed says what keeps the reader out: the first folder on the way that does
// not let it pass, or the file itself. What is there and is no file has no command:
// the mode of a file would close a folder to its owner.
func (r reader) whyClosed(path string) error {
	path = filepath.Clean(path)
	way := []string{path}
	for at := path; at != filepath.Dir(at); at = filepath.Dir(at) {
		way = append(way, filepath.Dir(at))
	}
	for _, at := range slices.Backward(way) {
		info, err := r.stat(at)
		if err != nil {
			break
		}
		if at == path {
			if err := regular(path, info); err != nil {
				return err
			}
			if !r.may(0o4, info) {
				return r.unreadable(path, ClosedFile, info)
			}
		}
		if at != path && !r.may(0o1, info) {
			closed := r.unreadable(path, ClosedFolder, info)
			closed.Folder = at
			return closed
		}
	}
	return &Unreadable{Path: path, Why: AnotherRule, Reader: r.uid, Group: r.gid}
}

// may says whether a mode gives the reader what it needs, one bit of the three.
// The system looks at the bits of the owner, of the group or of the others,
// whichever the reader is first, and at no more.
func (r reader) may(need fs.FileMode, info fs.FileInfo) bool {
	owner, group := ownership(info)
	switch {
	case owner == r.uid:
		need <<= 6
	case slices.Contains(r.groups, int(group)):
		need <<= 3
	}
	return info.Mode()&need != 0
}

func (r reader) unreadable(path string, why Reason, info fs.FileInfo) *Unreadable {
	owner, _ := ownership(info)
	return &Unreadable{Path: path, Why: why, Mode: info.Mode().Perm(), Owner: owner, Reader: r.uid, Group: r.gid}
}
