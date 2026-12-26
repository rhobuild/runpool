// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/tools/build/iptables"
)

// Gather completes the files of one architecture, whose programs are in Folder already:
// it writes their licences anew, and gives every file the rights that it has in the
// image, which would otherwise be those that the machine gives to a new file.
//
// Every file gets the time of now as well. The build lowers a time that is later than
// the commit to the one of the commit, and leaves an earlier one, such as that of an
// iptables that was compiled before. Then the bytes would hang from that hour.
func Gather(ctx context.Context, run Go, root, architecture string) error {
	folder := Folder(root, architecture)
	texts := filepath.Join(folder, "licences")
	if err := os.RemoveAll(texts); err != nil {
		return err
	}
	var compiled []string
	for _, name := range Programs() {
		compiled = append(compiled, filepath.Join(folder, name))
	}
	if err := Licences(ctx, run, compiled, texts); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(texts, "runpool"), 0o755); err != nil {
		return err
	}
	for _, name := range []string{"LICENSE", "NOTICE"} {
		text, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return err
		}
		if err := atomicfile.Replace(filepath.Join(texts, "runpool", name), text, 0o644, -1, -1); err != nil {
			return err
		}
	}
	for _, top := range contents() {
		err := filepath.WalkDir(filepath.Join(folder, top), func(name string, entry fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case entry.Type() == fs.ModeSymlink:
				return relink(name)
			case entry.IsDir() || entry.Type().IsRegular():
				now := time.Now()
				return errors.Join(os.Chmod(name, rights(entry)), os.Chtimes(name, now, now))
			}
			return fmt.Errorf("%s is neither a file, a folder nor a link", name)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// relink makes a link again, since Go sets the time of what a link names and not the
// one of the link.
func relink(name string) error {
	to, err := os.Readlink(name)
	if err != nil {
		return err
	}
	if err := os.Remove(name); err != nil {
		return err
	}
	return os.Symlink(to, name)
}

// rights are those that a file of ours has in the image. Nobody but root writes, and
// what is no program is not to be run.
func rights(entry fs.DirEntry) fs.FileMode {
	switch {
	case entry.Type() == fs.ModeSymlink:
		return 0o777
	case entry.IsDir() || slices.Contains(append(Programs(), iptables.Program), entry.Name()):
		return 0o755
	}
	return 0o644
}
