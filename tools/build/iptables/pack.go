// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// PackName is the file of a release that has the sources, and the folder that
// it opens into.
const (
	PackName   = packFolder + ".tar.gz"
	packFolder = "runpool-sources"
)

// recipe is this package, as the program was built with it.
//
//go:embed *.go
var recipe embed.FS

// Pack writes what whoever gets the program may ask for by its licences: the
// exact archives, and how the program is made from them.
func Pack(ctx context.Context, client *http.Client, to io.Writer) error {
	return pack(ctx, client, Sources(), to)
}

func pack(ctx context.Context, client *http.Client, sources []Source, to io.Writer) error {
	files := map[string][]byte{"README.md": []byte(explain())}
	for _, s := range sources {
		archive, err := fetch(ctx, client, s)
		if err != nil {
			return err
		}
		files["archives/"+s.Archive()] = archive
	}
	own, err := recipe.ReadDir(".")
	if err != nil {
		return err
	}
	for _, one := range own {
		if files["recipe/"+one.Name()], err = recipe.ReadFile(one.Name()); err != nil {
			return err
		}
	}
	small := gzip.NewWriter(to)
	all := tar.NewWriter(small)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: packFolder + "/" + name, Mode: 0o644, Size: int64(len(files[name]))}
		if err := all.WriteHeader(header); err != nil {
			return err
		}
		if _, err := all.Write(files[name]); err != nil {
			return err
		}
	}
	return errors.Join(all.Close(), small.Close())
}

// explain tells the recipe to whoever has the pack: by the command of the
// repository, and step by step for whoever has nothing but Docker.
func explain() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# The sources of %s\n\n", Program)
	b.WriteString("The image of Runpool has this one static program in `/runpool-tools`, with the names of\niptables. " +
		"`archives/` holds the exact sources that it is built from, each one unmodified, and\n`recipe/` the Go package that builds it, " +
		"`tools/build/iptables` of <https://github.com/rhobuild/runpool>.\n\n" +
		"In that repository, at the tag of the release that this file is from, the command is:\n\n" +
		"```sh\ngo run ./tools/build iptables -architecture amd64\n```\n")
	for _, t := range targets {
		fmt.Fprintf(&b, "\n## For %s, step by step\n\nIn a container of `%s`,\nwith `archives/` in `%s`. The program is then `%s`, and its SHA-256 is\n`%s`.\n\n```sh\n",
			t.architecture, t.image, work, built(), t.sha256)
		for _, s := range steps(t, 1) {
			fmt.Fprintf(&b, "cd %s && %s\n", s.folder, strings.Join(s.command, " "))
		}
		b.WriteString("```\n")
	}
	return b.String()
}
