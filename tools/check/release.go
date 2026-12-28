// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// commit is the one that this tree has.
func (t *tree) commit(ctx context.Context) (string, error) {
	o, err := t.run(ctx, nil, "git", "rev-parse", "HEAD")
	return strings.TrimSpace(o.stdout), err
}

// leave writes the proof of a machine where its job looks for it.
func (t *tree) leave(proof cell.Proof) error {
	text, err := json.MarshalIndent(proof, "", "  ")
	if err != nil {
		return err
	}
	return t.write("dist/"+cell.ProofFile, string(text)+"\n")
}

// released judges the two images of a release that a registry has, and gives the
// SHA-256 of the program that the controller's has. They are not built again, so each
// is compared with this tree: the controller says what it is, and the supervisor of the
// capsule is the one that is compiled here. It logs in nowhere, since whoever uses a
// release does not either.
func (t *tree) released(ctx context.Context, platform string, of cell.Release) (program string, v verdict) {
	v = verdict{unit: "images"}
	if _, v.problems, v.err = t.compile(ctx, platform); len(v.problems) > 0 || v.err != nil {
		return "", v
	}
	program, found, err := t.releasedController(ctx, of)
	v.add(found...)
	if v.err = err; err != nil {
		return "", v
	}
	found, v.err = t.releasedCapsule(ctx, platform, of)
	v.add(found...)
	if v.err == nil {
		v.read = 2
	}
	return program, v
}

// releasedController asks the controller for its version, its commit and its capsule,
// and looks for a program beside it, such as a shell. It gives the SHA-256 of the
// program, which a release publishes as a file of its own too.
func (t *tree) releasedController(ctx context.Context, of cell.Release) (program string, found []problem, err error) {
	if err := t.pull(ctx, of.Controller); err != nil {
		return "", nil, err
	}
	program, others, err := t.programsOf(ctx, of.Controller)
	if err != nil {
		return "", nil, err
	}
	say := func(format string, args ...any) {
		found = append(found, problem{path: of.Controller, what: fmt.Sprintf(format, args...)})
	}
	for _, other := range others {
		say("the image has a program beside its own: %s", other)
	}
	o, err := t.inside(ctx, of.Controller, "version", "--check-release", of.Version)
	if err != nil {
		return program, found, err
	}
	if o.code != 0 {
		say("the image is not the release %s: %s", of.Version, o.said())
		return program, found, nil // what does not start says no more
	}
	if o, err = t.inside(ctx, of.Controller, "version", "--json"); err != nil {
		return program, found, err
	}
	var is struct {
		Commit  string
		Capsule string `json:"capsule_image"`
	}
	if err := json.NewDecoder(strings.NewReader(o.stdout)).Decode(&is); err != nil {
		return program, found, fmt.Errorf("read what %s says of itself: %w", of.Controller, err)
	}
	if is.Commit != of.Commit {
		say("the image is of the commit %q, and this tree is %s", is.Commit, of.Commit)
	}
	if is.Capsule != of.Capsule {
		say("the image starts the capsule %q, and the release has %s", is.Capsule, of.Capsule)
	}
	return program, found, nil
}

// releasedCapsule compares the supervisor of the capsule with the compiled one. The
// suites start the rest of the image.
func (t *tree) releasedCapsule(ctx context.Context, platform string, of cell.Release) ([]problem, error) {
	if err := t.pull(ctx, of.Capsule); err != nil {
		return nil, err
	}
	program, err := t.cat(ctx, of.Capsule, of.Capsule, capsule.program)
	if err != nil {
		return nil, err
	}
	built, err := os.ReadFile(t.path("dist/" + platform + "/" + path.Base(capsule.program)))
	if err != nil || bytes.Equal(program, built) {
		return nil, err
	}
	return []problem{{path: of.Capsule, what: capsule.program + " of the image is not the program that this tree compiles"}}, nil
}

// programsOf gives the SHA-256 of the program of the controller, and the programs in its
// image that are not its own. Docker lists the files of an image by a build that adds
// nothing to it, which leaves no container.
func (t *tree) programsOf(ctx context.Context, image string) (sum string, others []string, err error) {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	alone := &tree{root: folder}
	if err := alone.write("Dockerfile", "FROM "+image+"\n"); err != nil {
		return "", nil, err
	}
	_, program, others, err := t.unpacked(ctx, controller.program, folder, "build", "--quiet", "--file", filepath.Join(folder, "Dockerfile"))
	return fmt.Sprintf("%x", sha256.Sum256(program)), others, err
}
