// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// machine is the one that the command runs on. A test gives it another root, and
// programs that only tell how they were called.
type machine struct {
	root     string // the folder that its files are in
	system   string // as Go names it
	user     int
	variable func(string) string
	key      func(context.Context) ([]byte, error)
	start    starter
	log      io.Writer
}

// starter runs a program that has to end with 0. What it writes goes to out, and
// its errors to log.
type starter func(ctx context.Context, out, log io.Writer, name string, args ...string) error

// mayChange refuses the computer of a person, whose engine this would replace,
// and a machine of ours, which the next job would find changed.
func (m machine) mayChange() error {
	if m.variable("GITHUB_ACTIONS") != "true" || m.variable("RUNNER_ENVIRONMENT") != "github-hosted" {
		return errors.New("it replaces the Docker of its machine, so it runs on one that GitHub hosts and throws away, and on no other")
	}
	if m.system != "linux" || m.user != 0 {
		return errors.New("it installs packages and starts a service, so it runs on Linux as root")
	}
	return nil
}

// do runs a program that changes the machine, and shows all that it says.
func (m machine) do(ctx context.Context, name string, args ...string) error {
	return m.start(ctx, m.log, m.log, name, args...)
}

// docker gives what the docker command answers.
func (m machine) docker(ctx context.Context, args ...string) ([]byte, error) {
	var out bytes.Buffer
	err := m.start(ctx, &out, m.log, "docker", args...)
	return out.Bytes(), err
}

func start(ctx context.Context, out, log io.Writer, name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	if _, err := fmt.Fprintln(log, "$", line); err != nil {
		return err
	}
	command := exec.CommandContext(ctx, name, args...)
	command.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive") // nobody is there to answer a package
	command.Stdout, command.Stderr = out, log
	command.WaitDelay = 5 * time.Second // what it started may outlive it and hold its output
	err := command.Run()
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	if err != nil {
		return fmt.Errorf("%s: %w", line, err)
	}
	return nil
}

// write puts a file on the machine, with the folder that it needs.
func (m machine) write(path string, text []byte) error {
	path = filepath.Join(m.root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.Replace(path, text, 0o644, -1, -1)
}

// ubuntu is the release of the machine, as the names of its packages have it.
type ubuntu struct {
	version  string // such as 24.04
	codename string // such as noble
}

func (m machine) release() (ubuntu, error) {
	text, err := os.ReadFile(filepath.Join(m.root, "etc/os-release"))
	if err != nil {
		return ubuntu{}, err
	}
	values := map[string]string{}
	for line := range strings.Lines(string(text)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		values[name] = strings.Trim(value, `"'`)
	}
	u := ubuntu{version: values["VERSION_ID"], codename: values["VERSION_CODENAME"]}
	if values["ID"] != "ubuntu" || u.version == "" || u.codename == "" {
		return ubuntu{}, fmt.Errorf("this is no Ubuntu that says its version: %q", values["PRETTY_NAME"])
	}
	return u, nil
}
