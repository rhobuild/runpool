// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// replace puts the program of version 2 over the one of the image, which still has that of 1.x. This file,
// its one call and compose.override.yaml leave once the image has it too.
func (c *controller) replace(ctx context.Context, t *testing.T) {
	t.Helper()
	const more = "compose.override.yaml"
	text, err := os.ReadFile(more)
	c.must(ctx, t, err)
	c.must(ctx, t, os.WriteFile(filepath.Join(c.folder, more), text, 0o644))
	build := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(c.folder, "runpool"), "./runpool")
	build.Env = append(os.Environ(), "CGO_ENABLED=0") // The image has no library of C.
	if said, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the program of version 2: %v\n%s", err, said)
	}
}
