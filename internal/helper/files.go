// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// deliver puts each file of the profile in its place. One below the home of the user is
// his, and so is each folder that is made for it there, since programs write beside what
// they read there. Any other is root's, and whoever may enter its folder reads it.
//
// Nothing of the image runs yet, so what is seen of a path stays true.
func (p place) deliver(ctx context.Context, o protocol.Order, id identity) error {
	home := p.withoutLinks(homeOf(o, id))
	for _, one := range o.Files {
		if ctx.Err() != nil {
			return fmt.Errorf("the files of the profile: %w", context.Cause(ctx))
		}
		if err := p.deliverOne(one, home, id); err != nil {
			return fmt.Errorf("the file %s: %w", one.To, err)
		}
	}
	return nil
}

func (p place) deliverOne(one protocol.File, home string, id identity) error {
	to := filepath.Join(p.root, one.To)
	if err := p.makeFolders(filepath.Dir(one.To), home, id); err != nil {
		return err
	}
	// The file takes the place of what the image has there. To write through that would
	// change what a link leads to, or a file that has another name too.
	switch there, err := os.Lstat(to); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case there.IsDir():
		return errors.New("there is a folder in its place")
	default:
		if err := os.Remove(to); err != nil {
			return err
		}
	}
	if err := copyNew(to, one.From); err != nil {
		return err
	}
	owner, mode := identity{}, fs.FileMode(0o644)
	if isIn(filepath.Dir(to), home) {
		owner, mode = id, 0o600
	}
	if one.Execute {
		mode |= mode >> 2 & 0o111 // for whoever may read it
	}
	return p.give(to, mode, owner)
}

// makeFolders makes the folders that lack on the way to a file. A link on the way is
// refused: the file would lie in another place than the one that was judged, such as one
// that the engine fills. So is a folder that keeps the user from a file of his home, since
// no program would say that it did not find it.
func (p place) makeFolders(way, home string, id identity) error {
	ofHome := isIn(filepath.Join(p.root, way), home)
	at := p.root
	for name := range strings.SplitSeq(strings.Trim(way, "/"), "/") {
		if name == "" {
			continue // The file lies in the root itself.
		}
		at = filepath.Join(at, name)
		there, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			owner := identity{}
			if isIn(at, home) {
				owner = id
			}
			if err := os.Mkdir(at, 0o700); err != nil {
				return err
			}
			if err := p.give(at, 0o755, owner); err != nil {
				return err
			}
		case err != nil:
			return err
		case there.Mode().Type() == fs.ModeSymlink:
			return leads(at)
		case !there.IsDir():
			return fmt.Errorf("%s is no folder", at)
		case ofHome:
			may, err := has(id, 0o111, at)
			if err != nil {
				return err
			}
			if !may {
				return fmt.Errorf("%s is closed to the user %s, whose home the file is for", at, id.name)
			}
		}
	}
	return nil
}

// leads says that a link is on the way to a file, and where it leads.
func leads(link string) error {
	to, err := os.Readlink(link)
	if err != nil {
		return err
	}
	return fmt.Errorf("%s is a link to %q, and a file goes only where its own path says: give it the path without links", link, to)
}

// give hands over what was just made. The mode is set by itself, since the one that a file
// is made with loses what the process keeps back.
func (p place) give(path string, mode fs.FileMode, owner identity) error {
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	return p.chown(path, int(owner.user), int(owner.group))
}

// copyNew copies a file to a place where there is none. Half a copy ends the capsule, so
// nobody finds it.
func copyNew(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
