// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package image makes the one image of Runpool, for each architecture that it runs
// on, out of finished files: it compiles nothing. The same files give the same bytes
// on any machine, because the program that builds it is pinned too and no time but
// the one of the commit enters.
package image

import (
	"context"
	"crypto/rand"
	"debug/buildinfo"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/tools/again"
	"github.com/rhobuild/runpool/v2/tools/oci"
)

// Docker runs one docker command and gives back what it wrote on standard output.
// What it wrote on standard error is shown.
type Docker func(ctx context.Context, arguments ...string) (string, error)

// buildkit is the program that puts the image together. The one that a machine has
// would do it in another way on each machine.
const buildkit = "docker.io/moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c"

// RemoveTime is what the end of a build has to take its builder away. Who stops a build
// waits for longer than it.
const RemoveTime = time.Minute

// Architectures are those that the image has, in Go's words.
func Architectures() []string { return []string{"amd64", "arm64"} }

// Programs are those that this repository compiles for the image.
func Programs() []string { return []string{"runpool", "runpool-helper"} }

// Folder is where the files of one architecture are, from the root of the repository.
// The Dockerfile names it too.
func Folder(root, architecture string) string {
	return filepath.Join(root, "dist", "linux", architecture)
}

// from is the line of the Dockerfile that names the base, by its name and its digest.
var from = regexp.MustCompile(`(?m)^FROM ((\S+)@(sha256:[0-9a-f]{64}))\r?$`)

// base is the image that ours lies on.
type base struct{ whole, name, digest string }

func baseOf(dockerfile string) (base, error) {
	text, err := os.ReadFile(dockerfile)
	if err != nil {
		return base{}, err
	}
	found := from.FindAllStringSubmatch(string(text), -1)
	if len(found) != 1 {
		return base{}, fmt.Errorf("%s has %d bases with a digest, and not one", dockerfile, len(found))
	}
	return base{whole: found[0][1], name: found[0][2], digest: found[0][3]}, nil
}

// Build makes the image from the Dockerfile of a repository and the files in Folder,
// judges it, and writes it as a tar of the image layout. It gives its digest. An image
// that is not what it has to be is not left there. What ships has all the Architectures,
// and who only runs it on one machine may ask for that one.
func Build(ctx context.Context, docker Docker, root, output string, architectures ...string) (digest string, err error) {
	of, err := originOf(root, architectures, buildinfo.ReadFile)
	if err != nil {
		return "", err
	}
	return of.build(ctx, docker, root, output, architectures)
}

func (o origin) build(ctx context.Context, docker Docker, root, output string, architectures []string) (digest string, err error) {
	dockerfile := filepath.Join(root, "Dockerfile")
	under, err := baseOf(dockerfile)
	if err != nil {
		return "", err
	}
	says := o.words(under)
	work, err := os.MkdirTemp(filepath.Dir(output), ".image-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	builder, remove, err := newBuilder(ctx, docker)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, remove()) }()

	build := func(ctx context.Context, more ...string) error {
		_, err := docker(ctx, append([]string{
			"buildx", "build", "--builder", builder, "--platform", platforms(architectures), "--provenance=false", "--sbom=false",
			"--build-arg", "BUILDKIT_MULTI_PLATFORM=1", // an index also for one architecture, which BuildKit leaves out otherwise
		}, more...)...)
		return err
	}
	bare, whole := filepath.Join(work, "base.tar"), filepath.Join(work, "image.tar")
	// The base comes alone and may be asked for again. After it, a build that fails
	// says something of this tree, and has one try.
	alone := filepath.Join(work, "Dockerfile")
	if err := os.WriteFile(alone, []byte("FROM "+under.whole+"\n"), 0o600); err != nil { //nolint:forbidigo // no reader can find half of it
		return "", err
	}
	if err := again.Do(ctx, func(why string) { fmt.Fprintln(os.Stderr, why) }, func(ctx context.Context) error {
		return build(ctx, "--file", alone, "--output", "type=oci,dest="+bare, work)
	}); err != nil {
		return "", fmt.Errorf("bring the base: %w", err)
	}
	if err := build(ctx, "--call", "check", "--file", dockerfile, root); err != nil {
		return "", fmt.Errorf("the rules of Docker refuse %s: %w", dockerfile, err)
	}
	if err := build(ctx, append(says.flags(),
		"--build-arg", "SOURCE_DATE_EPOCH="+strconv.FormatInt(o.time.Unix(), 10),
		"--output", "type=oci,rewrite-timestamp=true,dest="+whole, "--file", dockerfile, root)...); err != nil {
		return "", err
	}
	below, err := oci.Open(bare)
	if err != nil {
		return "", err
	}
	made, err := oci.Open(whole)
	if err != nil {
		return "", err
	}
	if err := judge(made, below, root, architectures, says, o.time); err != nil {
		return "", fmt.Errorf("the image is not what it has to be: %w", err)
	}
	return made.Digest(), os.Rename(whole, output)
}

func platforms(architectures []string) string {
	var all []string
	for _, architecture := range architectures {
		all = append(all, "linux/"+architecture)
	}
	return strings.Join(all, ",")
}

// newBuilder starts the pinned BuildKit in a container of its own, with nothing of
// another build in it, and gives what takes both away.
func newBuilder(ctx context.Context, docker Docker) (name string, remove func() error, err error) {
	if _, err := docker(ctx, "pull", "--quiet", buildkit); err != nil {
		return "", nil, fmt.Errorf("bring the builder: %w", err)
	}
	name = "runpool-image-" + strings.ToLower(rand.Text())
	remove = func() error {
		ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), RemoveTime) //nolint:forbidigo // the builder goes also when the build was stopped
		defer cancel()
		if _, err := docker(ending, "buildx", "rm", "--force", name); err != nil {
			return fmt.Errorf("remove the builder %s: %w", name, err)
		}
		return nil
	}
	if _, err := docker(ctx, "buildx", "create", "--name", name, "--driver", "docker-container",
		"--driver-opt", "image="+buildkit, "--bootstrap"); err != nil {
		return "", nil, errors.Join(fmt.Errorf("start the builder: %w", err), remove())
	}
	return name, remove, nil
}

// words are the labels of each image and the annotations of the index, by the names
// that the Open Container Initiative gives them.
type words map[string]string

// flags give the words to docker, in one order.
func (w words) flags() []string {
	var all []string
	for name, value := range w {
		all = append(all, "--label="+name+"="+value, "--annotation=index:"+name+"="+value)
	}
	slices.Sort(all)
	return all
}
