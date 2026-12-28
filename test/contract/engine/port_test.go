// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package engine_test holds a real Docker to what the port of internal/engine
// says, by the same cases that hold the fake engine of the other tests.
//
// It needs a Docker of the same machine: the image of its containers comes from
// this program, at an address of 127.0.0.1, and nothing comes from anywhere else.
// It makes networks, a container that changes the rules of its own ones and
// containers with every right, so it runs only where it is told to:
//
//	RUNPOOL_DOCKER_CONTRACT=1 go test ./test/contract/engine
package engine_test

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/tools/oci"
)

func TestDockerKeepsThePort(t *testing.T) {
	if os.Getenv("RUNPOOL_DOCKER_CONTRACT") == "" {
		t.Skip("set RUNPOOL_DOCKER_CONTRACT=1 to run against a real Docker")
	}
	machine := prepare(t)
	on := func(t *testing.T, judge func(t *testing.T, h enginetest.Host)) { judge(t, forOneCase(t, machine)) }
	t.Run("as every engine does", func(t *testing.T) { enginetest.Suite(t, on) })
	t.Run("where only a real one can fail", func(t *testing.T) { enginetest.RealSuite(t, on) })
	t.Run("and tells a controller its own container", func(t *testing.T) { on(t, findsItself) })
	t.Run("and lets one controller of an instance serve", func(t *testing.T) { on(t, servesAlone) })
}

// prepare gives the images of the guest to Docker, and takes them away at the end.
func prepare(t *testing.T) enginetest.Host {
	t.Helper()
	e, err := docker.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	architecture := command(t, nil, "version", "--format", "{{.Server.Arch}}")
	guest := compiled(t, architecture)
	public, name := served(t, architecture, map[string][]byte{enginetest.GuestPath: guest}, "", "")
	// Its layer is of no other image, so that Docker has to ask for it too.
	private, itsName := served(t, architecture, map[string][]byte{"/text": []byte(rand.Text())}, enginetest.PrivateUser, enginetest.PrivatePassword)
	leavesNo(t, e, itsName)
	health := `HEALTHCHECK --interval=100ms CMD ["` + enginetest.GuestPath + `", "` + enginetest.GuestCheck + `"]`
	return enginetest.Host{
		Engine: e, Architecture: architecture, Tag: public, Image: leavesNo(t, e, name), Private: private,
		Untagged: leavesNo(t, e, imported(t, guest)), Checked: leavesNo(t, e, imported(t, guest, "--change", health)),
	}
}

// served puts an image of one layer in a registry of its own, which asks for a user
// when there is one. It gives a tag of the image, and its name with its digest.
func served(t *testing.T, architecture string, layer map[string][]byte, user, password string) (tag, name string) {
	t.Helper()
	drawn := oci.Drawn{
		// A run that was killed leaves its image. With the same bytes this one would be
		// a second name of it, and Docker does not remove by its ID an image with two.
		Image:  oci.Image{Labels: map[string]string{"io.runpool.suite": rand.Text()}},
		Layers: []map[string][]byte{layer},
	}
	layout, err := oci.Scratch(t.TempDir(), map[string]oci.Drawn{architecture: drawn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	registry := httptest.NewServer(layout.Handler("guest", user, password))
	t.Cleanup(registry.Close)
	repository := strings.TrimPrefix(registry.URL, "http://") + "/guest"
	return repository + ":1", repository + "@" + layout.Digest()
}

// leavesNo takes an image away at the end, if it is there then.
func leavesNo(t *testing.T, e engine.Engine, image string) string {
	t.Cleanup(func() {
		if err := e.RemoveImage(context.Background(), image); err != nil && !errors.Is(err, engine.ErrNotFound) {
			t.Error(err)
		}
	})
	return image
}

// compiled is the guest for the machine of Docker, which a container starts with
// nothing beside it.
func compiled(t *testing.T, architecture string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "guest")
	build := exec.Command("go", "build", "-o", path, "./guest")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+architecture, "CGO_ENABLED=0")
	if said, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile the guest: %v\n%s", err, said)
	}
	program, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// imported makes an image that came from no registry, and gives its ID. Docker
// itself writes the settings that it is told, so a health check, of which the
// specification of images says nothing, is in the form that this Docker reads.
func imported(t *testing.T, guest []byte, settings ...string) string {
	t.Helper()
	var root bytes.Buffer
	w := tar.NewWriter(&root)
	header := &tar.Header{Name: strings.TrimPrefix(enginetest.GuestPath, "/"), Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(guest))}
	if err := w.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(guest); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return command(t, &root, append(append([]string{"import"}, settings...), "-")...)
}

// forOneCase gives a case an instance of its own, and the image that the one
// before may have taken away.
func forOneCase(t *testing.T, h enginetest.Host) enginetest.Host {
	t.Helper()
	h.Instance, h.Lost = "suite-"+strings.ToLower(rand.Text()), lost
	h.Place = func(kind engine.ObjectKind, name string, labels map[string]string) {
		args := []string{string(kind), "create"}
		for key, value := range labels {
			args = append(args, "--label", key+"="+value)
		}
		command(t, nil, append(args, name)...)
		t.Cleanup(func() { command(t, nil, string(kind), "rm", name) })
	}
	h.Bare = func(t *testing.T, image string, does ...string) (code int) {
		t.Helper()
		args := []string{"run", "--rm", "--network=none", "--name=" + h.Instance + "-bare", "--entrypoint=" + enginetest.GuestPath, image}
		_, err := ask(nil, append(args, does...)...)
		var ended *exec.ExitError
		if errors.As(err, &ended) && ended.ExitCode() != 125 { // which is that of Docker, for one that it did not run
			return ended.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	if _, err := h.Engine.Pull(t.Context(), h.Image, h.Architecture, nil); err != nil {
		t.Fatal(err)
	}
	return h
}

// command gives what the docker command answers. It has no code of the adapter,
// which is what is judged here.
func command(t *testing.T, in io.Reader, args ...string) string {
	t.Helper()
	answer, err := ask(in, args...)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func ask(in io.Reader, args ...string) (string, error) {
	c := exec.Command("docker", args...)
	// With no DOCKER_HOST it would go to the Docker of its own settings, and the
	// adapter goes to the one of the machine.
	c.Env = append(os.Environ(), "DOCKER_CONTEXT=default")
	var out, said bytes.Buffer
	c.Stdin, c.Stdout, c.Stderr = in, &out, &said
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, bytes.TrimSpace(said.Bytes()))
	}
	return strings.TrimSpace(out.String()), nil
}
