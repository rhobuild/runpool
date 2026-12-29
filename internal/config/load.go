// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/regularfile"
)

// Path is where the configuration is, unless --config names another file.
const Path = "/etc/runpool/config.yaml"

// Load reads the configuration that path names, for a machine of this architecture. Its
// error has at once all that keeps Runpool from starting: first what 1.x left, which is a
// *migration.RequiredError, and then what is wrong with the file, which is document.Problems. A
// file of 1.x has other fields, so none of them is judged.
//
// State is the folder of the state volume, and environ has the form of os.Environ. Of
// both only names are looked at, and no variable says anything of the configuration.
func Load(path, state, architecture string, environ []string) (*File, error) {
	f, other, err := fromFile(path, architecture)
	required := migration.Check(other, state, environ)
	switch {
	case required == nil:
		return f, err
	case err == nil, other == migration.APIVersionV1:
		return nil, required
	}
	return nil, fmt.Errorf("%w\n\n%w", required, err)
}

// fromFile reads a file as parse does. A link is followed wherever it leads: whoever
// starts Runpool names the file, and Kubernetes mounts each one as a link.
func fromFile(path, architecture string) (f *File, other string, err error) {
	data, err := Read(path)
	if err != nil {
		return nil, "", err
	}
	return parse(path, data, architecture)
}

// Read gives the text of the configuration that path names, whatever it says, or what keeps it from
// being read and what to do.
func Read(path string) ([]byte, error) {
	data, _, err := regularfile.Read(document.MaxBytes, regularfile.Machine{}, path)
	if err != nil {
		return nil, document.Problems{{Place: document.Place{File: path}, What: whyNotRead(err, path)}}
	}
	return data, nil
}

// whyNotRead says what keeps the configuration from being read, and what to do.
func whyNotRead(err error, path string) string {
	other, isOther := errors.AsType[*regularfile.NotRegular](err)
	switch {
	case isOther && other.Mode.IsDir():
		return "it is a folder. Docker makes one when the file that it has to mount is not on the machine: remove the folder there, " +
			"put the file in its place, and make the container again with " + compose.Up + " --force-recreate"
	case isOther:
		return "it is a pipe, a socket or a device, and the configuration has to be a regular file"
	case errors.Is(err, regularfile.ErrChanged):
		return "it changed while it was read: start Runpool again once the file is written"
	case errors.Is(err, fs.ErrNotExist) && isLink(os.Lstat, path):
		return "it is a link to a file that is not here: put the file itself in its place, or mount the one that the link names too"
	case errors.Is(err, fs.ErrNotExist):
		return "there is no such file: put the configuration there, or name its file with --config"
	case errors.Is(err, fs.ErrPermission):
		return whyClosed(path, "")
	}
	return "it cannot be read: " + bySystem(err).Error()
}
