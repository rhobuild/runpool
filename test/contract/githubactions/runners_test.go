// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/runner"
)

// pinned has the image of GitHub's runner that the capsules of this tree are tried with.
const pinned = "../capsule/Dockerfile"

// runners are those of one test, on the Docker of this machine.
type runners struct{ *runner.Place }

func openRunners(t *testing.T) runners {
	t.Helper()
	// It has to be downloaded, and what a registry refuses is asked again.
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	image, err := runner.Image(pinned)
	if err != nil {
		t.Fatal(err)
	}
	on, err := docker.NewEngine(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { on.Close() })
	place := runner.On(on, func(line string) { t.Log(line) })
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := place.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := place.Open(ctx, image); err != nil {
		t.Fatal(err)
	}
	return runners{place}
}

// start starts a runner for a scale set. One that can bring nothing more ends the work with
// stop, and each wait for what only it brings.
func (r runners) start(t *testing.T, work context.Context, stop context.CancelFunc, gh *githubactions.Client, set int, name string) {
	t.Helper()
	registered, err := gh.NewRunner(work, set, name, "_work")
	if err != nil {
		t.Fatalf("register the runner %s: %v", name, err)
	}
	if err := r.Start(work, stop, name, registered.Encoded); err != nil {
		t.Fatal(err)
	}
}
