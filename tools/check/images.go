// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/tools/again"
)

// shipped is an image that a release publishes.
type shipped struct {
	name    string // of its folder in build/
	program string // where it has the program that `go run ./tools/build` compiled
	alone   bool   // no other program is in it, and so no shell
}

var (
	controller = shipped{"controller", "/usr/local/bin/runpool", true}
	capsule    = shipped{"capsule", "/usr/local/bin/capsule-supervisor", false}
	images     = []shipped{controller, capsule}
)

// tagOf is the name that an image has on the computer that judged it.
func tagOf(name string) string { return "runpool-check:" + name }

// anyPlatform is what docker runs with: the platform that a person set for other
// work would give an image that holds the program of another machine.
var anyPlatform = []string{"DOCKER_DEFAULT_PLATFORM="}

// from is a line that names the base of a stage: its platform when the line has one, the
// base, and the name of the stage. On Windows, Git may end the line with a return too.
var from = regexp.MustCompile(`(?m)^FROM (--platform=\S+ )?(\S+)(?: AS (\S+))?\r?$`)

// judgeImages builds the images and compares them with the programs that were
// compiled for them. It needs an engine of Docker, so it runs by its name alone.
// It leaves no container, and two images whose names the next call takes over.
func judgeImages(ctx context.Context, t *tree, _ asked) verdict {
	return t.hold(ctx, images...)
}

// hold judges some of the images. Each one that it read stays, by its name.
func (t *tree) hold(ctx context.Context, some ...shipped) verdict {
	v := verdict{unit: "images"}
	platform, none, err := t.engine(ctx)
	if none != "" {
		v.left = []string{"the images, since " + none}
	}
	if v.err = err; platform == "" {
		return v
	}
	if _, v.problems, v.err = t.compile(ctx, platform); len(v.problems) > 0 || v.err != nil {
		return v
	}
	for _, one := range some {
		found, err := t.image(ctx, platform, one)
		v.add(found...)
		if v.err = err; err != nil {
			return v
		}
		v.read++
	}
	return v
}

// engine gives the platform of the engine that answers here, or why none does.
func (t *tree) engine(ctx context.Context) (platform, none string, err error) {
	o, err := t.start(ctx, t.root, anyPlatform, "docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
	said := strings.TrimSpace(o.stdout)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "", "this computer has no docker", nil
	case err != nil:
		return "", "", err
	case o.code != 0:
		return "", "no engine of Docker answers: " + o.said(), nil
	case !strings.HasPrefix(said, "linux/"):
		return "", "the engine of Docker is of " + said + " and they are of Linux", nil
	}
	return said, "", nil
}

// pull brings an image with more than one try, since what then uses it has one: a
// build can fail for a fault of the tree.
func (t *tree) pull(ctx context.Context, image string, flags ...string) error {
	order := slices.Concat([]string{"pull", "--quiet"}, flags, []string{image})
	return again.Do(ctx, func(string) {}, func(ctx context.Context) error {
		_, err := t.run(ctx, anyPlatform, "docker", order...)
		return err
	})
}

// pullBases brings each image that a stage of a Dockerfile begins from. A stage may also
// begin from an earlier one, which is in no registry. An image that two stages have comes
// once, for the platform of the first: the store overlay2 refuses a digest that it has for
// another platform. The build then brings what the second needs.
func (t *tree) pullBases(ctx context.Context, file string) error {
	text, err := os.ReadFile(t.path(file))
	if err != nil {
		return err
	}
	lines := from.FindAllStringSubmatch(string(text), -1)
	if lines == nil {
		return fmt.Errorf("%s names no base", file)
	}
	var known []string
	for _, line := range lines {
		platform, base, stage := strings.Fields(line[1]), line[2], line[3]
		if !slices.Contains(known, base) {
			if err := t.pull(ctx, base, platform...); err != nil {
				return err
			}
		}
		known = append(known, stage, base)
	}
	return nil
}

// image builds one, whose bases are brought before, and tells what is wrong in it.
func (t *tree) image(ctx context.Context, platform string, one shipped) ([]problem, error) {
	file := "build/" + one.name + "/Dockerfile"
	if err := t.pullBases(ctx, file); err != nil {
		return nil, err
	}
	found, builds, err := t.dockerfile(ctx, file)
	if err != nil || !builds {
		return found, err
	}
	id, program, others, err := t.contents(ctx, file, one)
	if err != nil {
		return found, err
	}
	for _, other := range others {
		found = append(found, problem{path: file, what: "the image has a program beside its own: " + other})
	}
	built, err := os.ReadFile(t.path("dist/" + platform + "/" + path.Base(one.program)))
	switch {
	case err != nil:
		return found, err
	case program == nil:
		return append(found, problem{path: file, what: "the image has no " + one.program}), nil
	case !bytes.Equal(program, built):
		return append(found, problem{path: file, what: one.program + " of the image is not the program that was compiled"}), nil
	case !one.alone: // its suites start it, since it needs rights that no check has
		return found, nil
	}
	o, err := t.inside(ctx, id, "version", "--json")
	if err == nil && o.code != 0 {
		found = append(found, problem{path: file, what: fmt.Sprintf("the image does not start: version --json ended with %d", o.code),
			detail: strings.Split(o.said(), "\n")})
	}
	return found, err
}

// advice is what Docker says of a Dockerfile before it builds it.
type advice struct {
	Warnings []struct {
		RuleName, Detail, URL string
		Location              location
	}
	BuildError *struct {
		Message  string
		Location location
	}
}

type location struct {
	Ranges []struct{ Start struct{ Line int } }
}

func (l location) line() int {
	if len(l.Ranges) == 0 {
		return 0
	}
	return l.Ranges[0].Start.Line
}

// dockerfile gives what the rules of Docker refuse in one, and whether it can be
// read to its end, without which there is nothing to build.
func (t *tree) dockerfile(ctx context.Context, file string) (found []problem, builds bool, err error) {
	o, err := t.start(ctx, t.root, anyPlatform, "docker", "build", "--call", "check,format=json", "--file", file, ".")
	if err != nil {
		return nil, false, err
	}
	var says advice
	err = json.NewDecoder(strings.NewReader(o.stdout)).Decode(&says)
	for _, one := range says.Warnings {
		found = append(found, problem{path: file, line: one.Location.line(),
			what: fmt.Sprintf("%s (%s)", one.Detail, one.RuleName), detail: []string{one.URL}})
	}
	if wrong := says.BuildError; wrong != nil {
		return append(found, problem{path: file, line: wrong.Location.line(), what: wrong.Message}), false, nil
	}
	if err != nil || o.code != 0 && len(found) == 0 {
		return nil, false, fmt.Errorf("docker build --call check of %s ended with %d: %s", file, o.code, o.said())
	}
	return found, true, nil
}

// contents builds an image and gives its identity, the program that it holds, which
// is nil when it has none, and the others. The identity is what names it from here
// on, because another call may take its tag.
// An image that is alone has nothing in it that could say what it holds, so Docker
// writes its files beside it. The other is asked itself, for it has more than 1 GB.
func (t *tree) contents(ctx context.Context, file string, one shipped) (id string, program []byte, others []string, err error) {
	args := []string{"build", "--quiet", "--file", file, "--tag", tagOf(one.name), "--output", "type=docker"}
	if one.alone {
		return t.unpacked(ctx, one.program, ".", args...)
	}
	o, err := t.run(ctx, anyPlatform, "docker", append(args, ".")...)
	if err != nil {
		return "", nil, nil, err
	}
	id = strings.TrimSpace(o.stdout)
	program, err = t.cat(ctx, file, id, one.program)
	return id, program, nil, err
}

// cat asks an image for one of its files, which is nil when it has none. The first
// name is the one by which a person knows the image.
func (t *tree) cat(ctx context.Context, named, image, file string) ([]byte, error) {
	o, err := t.inside(ctx, "--entrypoint", "cat", image, file)
	switch {
	case err != nil || o.code == 1: // the code of cat for a file that is not there
		return nil, err
	case o.code != 0:
		return nil, fmt.Errorf("cat in the image of %s ended with %d: %s", named, o.code, o.said())
	}
	return []byte(o.stdout), nil
}

// unpacked makes one build of a folder, has Docker write the files of the image beside
// it, and reads them as programs does.
func (t *tree) unpacked(ctx context.Context, at, from string, build ...string) (id string, program []byte, others []string, err error) {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return "", nil, nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	files := filepath.Join(folder, "files.tar")
	o, err := t.run(ctx, anyPlatform, "docker", append(build, "--output", "type=tar,dest="+files, from)...)
	if err != nil {
		return "", nil, nil, err
	}
	archive, err := os.Open(files)
	if err != nil {
		return "", nil, nil, err
	}
	defer archive.Close()
	program, others, err = programs(archive, at)
	return strings.TrimSpace(o.stdout), program, others, err
}

// programs reads the files of an image and gives the bytes of one, and the path of
// each other that Linux could start. That is told by how a file begins and not by its
// rights: the base has pages and settings that anybody may run. A script does not
// count, since it starts only by a program that reads it.
func programs(archive io.Reader, at string) (body []byte, others []string, err error) {
	for files := tar.NewReader(archive); ; {
		file, err := files.Next()
		switch {
		case errors.Is(err, io.EOF):
			return body, others, nil
		case err != nil:
			return nil, nil, fmt.Errorf("read the files of the image: %w", err)
		case file.Typeflag != tar.TypeReg:
			continue
		}
		all, err := io.ReadAll(files)
		if err != nil {
			return nil, nil, fmt.Errorf("read the files of the image: %w", err)
		}
		if name := path.Join("/", file.Name); name == at {
			body = all
		} else if bytes.HasPrefix(all, []byte("\x7fELF")) {
			others = append(others, name)
		}
	}
}

// inside starts a container that Docker removes when its program ends, with no
// network. It gives the code of the program, and an error for the 125 by which Docker
// says that it started none.
func (t *tree) inside(ctx context.Context, args ...string) (output, error) {
	name := "runpool-check-" + strings.ToLower(rand.Text())
	o, err := t.start(ctx, t.root, anyPlatform, "docker",
		append([]string{"run", "--rm", "--pull", "never", "--network", "none", "--name", name}, args...)...)
	if err == nil && o.code == 125 {
		err = fmt.Errorf("docker run ended with 125: %s", o.said())
	}
	if ctx.Err() != nil {
		// The end of docker run is not the end of its container. It may have been
		// made and not started, and docker kill would refuse that one.
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second) //nolint:forbidigo // the call is over and the container is not
		defer cancel()
		_, removed := t.run(last, anyPlatform, "docker", "rm", "--force", "--volumes", name)
		err = errors.Join(err, removed)
	}
	return o, err
}
