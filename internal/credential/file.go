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
	"strings"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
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

// reader is a user that opens files, and the disk that they are on.
type reader struct {
	regularfile.Reader
	on regularfile.Disk
}

func thisProcess() reader { return reader{regularfile.ThisProcess(), regularfile.Machine{}} }

func (r reader) read(path string, othersMayRead bool) (secret.Text, error) {
	text, err := r.readIf(path, func(info fs.FileInfo) error {
		switch {
		case othersMayRead:
			return nil
		case r.Modeless:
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

// openRegular opens a regular file, or says what is wrong with the one of a secret. What
// is there and is no file has nothing to type: the mode of a file would close a folder
// to its owner.
func (r reader) openRegular(path string) (*os.File, fs.FileInfo, error) {
	file, info, err := regularfile.Open(r.on, path)
	if !r.Modeless && errors.Is(err, fs.ErrPermission) {
		return nil, nil, r.whyClosed(path)
	}
	if _, other := errors.AsType[*regularfile.NotRegular](err); other {
		return nil, nil, fmt.Errorf("secret file %s is not a regular file", path)
	}
	return file, info, err
}

func contents(file io.Reader, path string) ([]byte, error) {
	data, err := regularfile.AtMost(maxSecretFileBytes, file)
	if err != nil {
		return nil, err
	}
	if len(data) > maxSecretFileBytes {
		return nil, fmt.Errorf("secret file %s exceeds the %d-byte limit", path, maxSecretFileBytes)
	}
	return data, nil
}

// whyClosed says what keeps the reader out of a file, and what opens it.
func (r reader) whyClosed(path string) error {
	path = filepath.Clean(path)
	at, info := r.Closed(r.on, path)
	switch {
	case info == nil:
		return &Unreadable{Path: path, Why: AnotherRule, Reader: r.User, Group: r.Group}
	case at == path:
		return r.unreadable(path, ClosedFile, info)
	}
	closed := r.unreadable(path, ClosedFolder, info)
	closed.Folder = at
	return closed
}

func (r reader) unreadable(path string, why Reason, info fs.FileInfo) *Unreadable {
	owner, _ := regularfile.Owner(info)
	return &Unreadable{Path: path, Why: why, Mode: info.Mode().Perm(), Owner: owner, Reader: r.User, Group: r.Group}
}
