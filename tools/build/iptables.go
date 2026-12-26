// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/tools/again"
	"github.com/rhobuild/runpool/v2/tools/build/iptables"
)

// tools compiles the static iptables, with its names, its licences and its
// notice, into the folder that the image copies.
func tools(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("build iptables", flag.ExitOnError)
	architecture := flags.String("architecture", runtime.GOARCH, "the architecture to build for")
	output := flags.String("output", "", "the new folder to write (default dist/linux/ARCHITECTURE/runpool-tools)")
	archive := flags.String("archive", "", "a tar to write of that folder, for a place that keeps no link and no right to run")
	parse(flags, arguments)
	if *output == "" {
		*output = filepath.Join("dist", "linux", *architecture, "runpool-tools")
	}
	if err := iptables.Build(ctx, docker, http.DefaultClient, *architecture, *output); err != nil {
		return err
	}
	fmt.Println(filepath.ToSlash(*output))
	if *archive == "" {
		return nil
	}
	return keep(*archive, func(to io.Writer) error { return pack(*output, to) })
}

// sources writes the pack that a release gives with the program.
func sources(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("build sources", flag.ExitOnError)
	output := flags.String("output", filepath.Join("dist", iptables.PackName), "the file to write")
	parse(flags, arguments)
	return keep(*output, func(to io.Writer) error { return iptables.Pack(ctx, http.DefaultClient, to) })
}

// pack writes the tar of a folder, with its links as they are.
func pack(folder string, to io.Writer) error {
	all := tar.NewWriter(to)
	return errors.Join(all.AddFS(os.DirFS(folder)), all.Close())
}

// keep writes a file once its whole content is there, and tells its name.
func keep(path string, write func(io.Writer) error) error {
	var content bytes.Buffer
	if err := write(&content); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := atomicfile.Replace(path, content.Bytes(), 0o644, -1, -1); err != nil {
		return err
	}
	fmt.Println(filepath.ToSlash(path))
	return nil
}

// docker runs one docker command and gives its standard output. A pull is tried
// again, since a registry that is away for a moment says nothing of this tree.
func docker(ctx context.Context, arguments ...string) (string, error) {
	fmt.Fprintln(os.Stderr, "docker", strings.Join(arguments, " "))
	var out []byte
	one := func(ctx context.Context) (err error) {
		command := exec.CommandContext(ctx, "docker", arguments...)
		command.Stderr = os.Stderr
		out, err = command.Output()
		return err
	}
	var err error
	if arguments[0] == "pull" {
		err = again.Do(ctx, func(why string) { fmt.Fprintln(os.Stderr, why) }, one)
	} else {
		err = one(ctx)
	}
	return string(out), err
}
