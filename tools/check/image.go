// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	making "github.com/rhobuild/runpool/v2/tools/build/image"
	"github.com/rhobuild/runpool/v2/tools/build/iptables"
	"github.com/rhobuild/runpool/v2/tools/oci"
)

// built is where `go run ./tools/build image` leaves the image of version 2.
const built = "dist/runpool-image.tar"

// imageLimit is under callLimit, since the job that makes this call has twelve minutes and
// makes the image before it.
const imageLimit = 8 * time.Minute

// judgeImage says of the image what its own making cannot. What it holds was judged
// there, by its bytes. That each program runs, on this architecture and with no library
// beside it, only an engine can say; and that nothing of this folder nor of an earlier
// build is in it, only another build, from a clean checkout.
func judgeImage(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "programs"}
	image, err := oci.Open(t.path(built))
	if errors.Is(err, fs.ErrNotExist) {
		v.left = []string{"the image, since there is none: go run ./tools/build image makes it"}
		return v
	}
	platform, none, down := t.engine(ctx)
	if none != "" {
		v.left = []string{"the image, since " + none}
	}
	if v.err = errors.Join(err, down); v.err != nil || none != "" {
		return v
	}
	commit, err := t.commit(ctx)
	if err != nil {
		v.err = err
		return v
	}
	again := make(chan verdict, 1)
	go func() { again <- t.remake(ctx, image.Digest()) }()
	v = t.starts(ctx, image, strings.TrimPrefix(platform, "linux/"), commit)
	second := <-again
	v.add(second.problems...)
	v.err = errors.Join(v.err, second.err)
	return v
}

// remake makes the image again from a clone of this commit in another folder, with an
// empty build cache, and compares the two. The clone gets the iptables that this tree
// has, which has a build and a checksum of its own.
func (t *tree) remake(ctx context.Context, first string) (v verdict) {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return verdict{err: err}
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	// Its builder is a container with every right, and what takes it away has a limit.
	clone := &tree{root: filepath.Join(folder, "clone"), patience: making.RemoveTime + 10*time.Second}
	if _, v.err = t.run(ctx, nil, "git", "clone", "--quiet", "--no-local", t.root, clone.root); v.err != nil {
		return v
	}
	for _, architecture := range making.Architectures() {
		tools := filepath.ToSlash(filepath.Join(making.Folder(".", architecture), "runpool-tools"))
		if v.err = os.CopyFS(clone.path(tools), os.DirFS(t.path(tools))); v.err != nil {
			return v
		}
	}
	empty := "GOCACHE=" + filepath.Join(folder, "cache")
	if _, v.err = clone.run(ctx, append([]string{empty}, anyPlatform...), "go", "run", "./tools/build", "image"); v.err != nil {
		return v
	}
	second, err := oci.Open(clone.path(built))
	if err != nil {
		return verdict{err: err}
	}
	if second.Digest() != first {
		v.add(problem{path: "Dockerfile", what: "the image is " + first + ", and a clean checkout of its commit gives " + second.Digest()})
	}
	return v
}

// starts runs each program of the image on the engine of this computer.
func (t *tree) starts(ctx context.Context, image *oci.Layout, architecture, commit string) verdict {
	v := verdict{unit: "programs"}
	name := tagOf("image")
	if v.err = t.load(ctx, image, architecture, name); v.err != nil {
		return v
	}
	version := ""
	for _, source := range iptables.Sources() {
		if source.Name == "iptables" {
			version = source.Version
		}
	}
	for _, one := range []struct {
		program, says string
		arguments     []string
		code          int
	}{
		{"/runpool", `"` + commit + `"`, []string{"version", "--json"}, 0},
		{"/runpool-helper", "usage: runpool-helper capsule", nil, protocol.NoRunner},
		{"/runpool-tools/iptables", "iptables v" + version + " (nf_tables)", []string{"--version"}, 0},
	} {
		o, err := t.inside(ctx, append([]string{"--entrypoint", one.program, name}, one.arguments...)...)
		if err != nil {
			v.err = err
			return v
		}
		v.read++
		if o.code != one.code || !strings.Contains(o.stdout+o.stderr, one.says) {
			v.add(problem{path: "Dockerfile", what: fmt.Sprintf("%s of the image ended with %d and did not say %q", one.program, o.code, one.says),
				detail: strings.Split(o.said(), "\n")})
		}
	}
	return v
}

// load gives the image of one architecture to the engine, under a name.
func (t *tree) load(ctx context.Context, image *oci.Layout, architecture, name string) error {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	archive := filepath.Join(folder, "image.tar")
	to, err := os.Create(archive)
	if err != nil {
		return err
	}
	if err := errors.Join(image.Archive(architecture, name, to), to.Close()); err != nil {
		return err
	}
	_, err = t.run(ctx, anyPlatform, "docker", "load", "--quiet", "--input", archive)
	return err
}
