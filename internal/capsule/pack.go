// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"archive/tar"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// Where the image of the controller holds what it gives to a capsule.
const (
	helperFile  = "runpool-helper"
	toolsFolder = "runpool-tools"
)

// pack writes a plain tar with what a capsule is given before it starts: the helper, its
// order, the programs that the Docker inside needs and the files of the profile. files is
// the root of the controller's own image. All of it is root's, and nobody else may write it.
func pack(out io.Writer, files fs.FS, order protocol.Order, given []File) error {
	text, err := order.Encode()
	if err != nil {
		return err
	}
	archive := tar.NewWriter(out)
	if err := folder(archive, path.Dir(protocol.HelperPath)); err != nil {
		return err
	}
	if err := put(archive, &tar.Header{Typeflag: tar.TypeReg, Name: protocol.Path, Mode: 0o600, Size: int64(len(text))}, strings.NewReader(string(text))); err != nil {
		return err
	}
	if err := file(archive, files, helperFile, protocol.HelperPath); err != nil {
		return err
	}
	if err := putFiles(archive, given); err != nil {
		return err
	}
	err = fs.WalkDir(files, toolsFolder, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := protocol.BinFolder + strings.TrimPrefix(name, toolsFolder)
		if entry.IsDir() {
			return folder(archive, to)
		}
		if entry.Type() != fs.ModeSymlink {
			return file(archive, files, name, to)
		}
		target, err := fs.ReadLink(files, name)
		if err != nil {
			return err
		}
		return put(archive, &tar.Header{Typeflag: tar.TypeSymlink, Name: to, Linkname: target, Mode: 0o777}, nil)
	})
	if err != nil {
		return err
	}
	return archive.Close()
}

func folder(archive *tar.Writer, to string) error {
	return put(archive, &tar.Header{Typeflag: tar.TypeDir, Name: to + "/", Mode: 0o755}, nil)
}

// file copies one that is a program for all, or that all may read.
func file(archive *tar.Writer, files fs.FS, from, to string) error {
	open, err := files.Open(from)
	if err != nil {
		return err
	}
	defer open.Close()
	info, err := open.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", from)
	}
	return put(archive, &tar.Header{Typeflag: tar.TypeReg, Name: to, Mode: int64(info.Mode().Perm() & 0o755), Size: info.Size()}, open)
}

func put(archive *tar.Writer, header *tar.Header, content io.Reader) error {
	header.Name, header.Format = strings.TrimPrefix(header.Name, "/"), tar.FormatPAX
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("%s: %w", header.Name, err)
	}
	if content == nil {
		return nil
	}
	if _, err := io.Copy(archive, content); err != nil {
		return fmt.Errorf("%s: %w", header.Name, err)
	}
	return nil
}
