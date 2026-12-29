// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/rhobuild/runpool/v2/tools/build/image"
)

// whole makes the image: it compiles its programs, gathers their licences, puts the
// iptables beside them and has all of it built and judged.
func whole(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("build image", flag.ExitOnError)
	tools := flags.String("tools", "", "a folder with runpool-tools-ARCHITECTURE/runpool-tools.tar for each one, as `build iptables -archive` wrote it (default: what that verb left in dist)")
	only := flags.String("architecture", "", "the one that the image is for, when it only runs here (default: every one)")
	output := flags.String("output", filepath.Join("dist", "runpool-image.tar"), "the file to write, a tar of the image layout")
	parse(flags, arguments)
	architectures := image.Architectures()
	if *only != "" {
		if !slices.Contains(architectures, *only) {
			return fmt.Errorf("the image has no architecture %q: %q are those that it has", *only, architectures)
		}
		architectures = []string{*only}
	}
	settings, err := exact(ctx, ".")
	if err != nil {
		return err
	}
	for _, architecture := range architectures {
		if err := build(ctx, ".", "linux/"+architecture); err != nil {
			return err
		}
		if *tools != "" {
			archive := filepath.Join(*tools, "runpool-tools-"+architecture, "runpool-tools.tar")
			if err := unpack(archive, filepath.Join(image.Folder(".", architecture), "runpool-tools")); err != nil {
				return fmt.Errorf("%s: %w", archive, err)
			}
		}
		if err := image.Gather(ctx, image.GoCommand(settings...), ".", architecture); err != nil {
			return err
		}
	}
	digest, err := image.Build(ctx, docker, ".", *output, architectures...)
	if err != nil {
		return err
	}
	fmt.Println(filepath.ToSlash(*output), digest)
	return nil
}

// unpack writes anew the folder that pack put in a tar. Nothing is written outside it.
func unpack(archive, folder string) (err error) {
	from, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // it was only read
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for all := tar.NewReader(from); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := root.MkdirAll(filepath.FromSlash(path.Dir(header.Name)), 0o755); err != nil {
			return err
		}
		if err := entry(root, header, all); err != nil {
			return err
		}
	}
}

func entry(root *os.Root, header *tar.Header, content io.Reader) error {
	name := filepath.FromSlash(path.Clean(header.Name))
	switch header.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(name, 0o755)
	case tar.TypeSymlink:
		return root.Symlink(header.Linkname, name)
	case tar.TypeReg:
		to, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, header.FileInfo().Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(to, content)
		return errors.Join(err, to.Close())
	}
	return fmt.Errorf("%s is neither a file, a folder nor a link", header.Name)
}
