// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/regularfile"
)

// whyClosed says what keeps Runpool from a path that the system did not let it open, and
// how to open that alone: a folder on the way may have other things of the machine in it,
// so no other account is let in. The names below a folder that is given are not told.
func whyClosed(path, below string) string {
	runpool := regularfile.ThisProcess()
	at, info := runpool.Closed(regularfile.Machine{}, path)
	switch {
	case info == nil:
		return "the system does not let Runpool read it, and no mode on the way says why: look for an access list, a link to a closed place, " +
			"or a security module such as SELinux"
	case at == filepath.Clean(path) && info.IsDir():
		return "Runpool may not read it: on the machine, let everybody read it and pass through it with chmod a+rx"
	case at == filepath.Clean(path):
		return "Runpool may not read it: on the machine, let everybody read it with chmod a+r. No secret belongs in it"
	}
	folder := "the folder " + at
	if below != "" && strings.HasPrefix(at, below+string(filepath.Separator)) {
		folder = "a folder on the way to it, below " + below
	}
	return fmt.Sprintf("Runpool may not pass through %s: on the machine, where it may have another path, give that folder to the group "+
		"of Runpool with chgrp %d, and let the group pass with chmod ug+x", folder, runpool.Group)
}

// isLink says whether a name that leads to nothing is there, as a link.
func isLink(lstat func(name string) (fs.FileInfo, error), name string) bool {
	info, err := lstat(name)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

// bySystem is what the system says of a file, without the path of it.
func bySystem(err error) error {
	if at, is := errors.AsType[*fs.PathError](err); is {
		return at.Err
	}
	return err
}
