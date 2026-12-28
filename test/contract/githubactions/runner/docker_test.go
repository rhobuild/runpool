// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/runner"
)

// GitHub's own program starts in its image, with the rights that a real Docker gives it, and
// finds its credential. With one that cannot be decoded it says so and ends, before it asks
// anything of GitHub.
func TestGitHubsRunnerReadsItsCredentialOnARealDocker(t *testing.T) {
	if os.Getenv("RUNPOOL_DOCKER_CONTRACT") == "" {
		t.Skip("set RUNPOOL_DOCKER_CONTRACT=1 to run against a real Docker")
	}
	image, err := runner.Image("../../capsule/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	e, err := docker.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	p := runner.On(e, func(line string) { t.Log(line) })
	work, stop := context.WithTimeout(t.Context(), 4*time.Minute)
	defer stop()
	if err = p.Open(work, image); err == nil {
		err = p.Start(work, stop, "runpool-no-credential", secret.Hide("not-a-credential"))
	}
	if err == nil {
		<-work.Done()
	}
	why := p.Close(t.Context())
	if err != nil {
		t.Errorf("the runner did not start: %v", err)
	}
	if why == nil || !strings.Contains(why.Error(), "ended with 1 ") || !strings.Contains(why.Error(), "Base-64") {
		t.Errorf("the runner does not refuse its credential: %v", why)
	}
}
