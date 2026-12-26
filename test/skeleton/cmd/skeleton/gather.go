// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
)

// source is the folder of the skeleton, from the root of the repository.
const source = "test/skeleton"

// programs are what the image holds beside the static iptables, by their packages.
// What goes beside a job is the product's own, so that this tries what ships.
var programs = []string{
	"./" + source + "/cmd/runpool", "./cmd/runpool-helper", "./" + source + "/cmd/gateway", "./" + source + "/cmd/stand-in",
}

// gather builds the programs and puts all that the image is made from in one
// new folder: the image is then built from finished files alone.
func gather(ctx context.Context, m machine.Machine, architecture, tools, output string) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(output, 0o755); err != nil {
		return err
	}
	build := exec.CommandContext(ctx, "go", append([]string{"build", "-trimpath", "-ldflags=-s -w", "-o", output}, programs...)...)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+architecture)
	build.Stdout, build.Stderr = m.Log, m.Log
	if err := build.Run(); err != nil {
		return fmt.Errorf("build the programs: %w", err)
	}
	for _, name := range []string{"Dockerfile", "ubuntu.Dockerfile"} {
		text, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			return err
		}
		if err := atomicfile.Replace(filepath.Join(output, name), text, 0o644, -1, -1); err != nil {
			return err
		}
	}
	return os.CopyFS(filepath.Join(output, "runpool-tools"), os.DirFS(tools))
}
