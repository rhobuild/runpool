// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/engine"
	adapter "github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/status"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/summary"
)

const (
	runpool = "RUNPOOL_IMAGE_CONTRACT" // names the image of Runpool that the engine has
	// configuration has the room of two jobs on a machine of GitHub, which has 4 processors and 16 GB. Of its
	// disk GitHub promises 14 GB. Jobs ask for the first profile by its name, and for the other by its label.
	configuration = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, freeDisk: 2GiB}
profiles:
- {name: %[1]s, cpu: 1.5, memory: 6GiB}
- {name: %[1]s-moves, cpu: 1.5, memory: 6GiB, labels: [%[2]s]}
credentials: [{name: github, githubApp: {clientID: %[3]q, installationID: %[4]d, privateKeyFile: /run/secrets/runpool/key}}]
targets:
`
	starts = 90 * time.Second // that a start has, until the controller takes jobs
)

// controller is Runpool as an operator has it: a folder with the delivered Compose file, and beside it
// the configuration and the secret. It has a project and a volume of its own.
type controller struct {
	*gitHub
	clock  *clock
	engine *adapter.Engine
	folder string
	wants  []status.ScaleSet // by the address, the profile and a label of each one that the configuration has now
	id     string            // of the container that serves
	last   status.Document   // as it was read last
	had    []string          // the images that were here before
	jobs   []*job            // that were queued
	moved  time.Time         // when it served by the second file
	rest   string            // the command that removes the instance and its scale sets, until it has
}

// newController puts the files in their places, and starts nothing.
func newController(ctx context.Context, t *testing.T, k *clock, at *gitHub) *controller {
	t.Helper()
	e, err := adapter.NewEngine(ctx)
	at.must(ctx, t, err)
	t.Cleanup(func() { e.Close() })
	c := &controller{gitHub: at, clock: k, engine: e, folder: t.TempDir()}
	if c.bare(ctx, t); t.Failed() { // All that is here later is of this test then, and it removes that.
		t.FailNow()
	}
	c.had = c.images(ctx, t)
	t.Setenv("RUNPOOL_IMAGE", os.Getenv(runpool))
	t.Setenv("COMPOSE_PROJECT_NAME", c.mark)
	t.Cleanup(func() { c.leave(t) })
	delivered, err := os.ReadFile("../../../deploy/compose/compose.yaml")
	c.must(ctx, t, err)
	// The controller is root with no right to pass over a mode. So the secret belongs to root, and
	// anybody may open its folder, from which this test takes it away.
	secrets := filepath.Join(c.folder, "secrets")
	key := filepath.Join(secrets, "key")
	c.must(ctx, t, errors.Join(os.WriteFile(filepath.Join(c.folder, "compose.yaml"), delivered, 0o644),
		os.Mkdir(secrets, 0o755), os.WriteFile(key, []byte(at.app.Key.Reveal()), 0o600)))
	c.run(ctx, t, "sudo -n chown root:root "+key)
	c.replace(ctx, t)
	return c
}

// configure writes the configuration: repository A has both profiles, the second one with this label, and each
// other repository that is named has the first one.
func (c *controller) configure(ctx context.Context, t *testing.T, label string, others ...place.Address) {
	t.Helper()
	url, installation := c.place.Target(place.RepositoryA)
	text := fmt.Sprintf(configuration, c.mark, label, c.app.ID, installation)
	target := func(url string, profiles ...string) {
		text += fmt.Sprintf("- {urls: [%q], credential: github, profiles: [%s]}\n", url, strings.Join(profiles, ", "))
	}
	set := func(url, profile, label string) status.ScaleSet {
		return status.ScaleSet{URL: url, Profile: profile, Labels: []status.Label{{Name: label}}}
	}
	target(url, c.mark, c.moves())
	c.wants = []status.ScaleSet{set(url, c.mark, c.mark), set(url, c.moves(), label)}
	for _, other := range others {
		url, _ := c.place.Target(other)
		target(url, c.mark)
		c.wants = append(c.wants, set(url, c.mark, c.mark))
	}
	c.must(ctx, t, os.WriteFile(filepath.Join(c.folder, "config.yaml"), []byte(text), 0o644))
}

// moves is the name of the profile whose label the second file changes.
func (c *controller) moves() string { return c.mark + "-moves" }

// doctor holds that nothing keeps a controller from serving here, and that the look leaves nothing. The
// next steps show whether it is right, so they come also when it finds something.
func (c *controller) doctor(ctx context.Context, t *testing.T) {
	t.Helper()
	began := time.Now()
	said, err := c.types(ctx, compose.Run+" doctor")
	c.check(ctx, t, err)
	summary.Tell(t, "doctor ended after %s", time.Since(began).Round(time.Second))
	t.Log(c.place.Public(said)) // with what it warns of
	c.bare(ctx, t)
}

// up starts the controller, and waits until it takes jobs. It also begins one that is there and does not run.
func (c *controller) up(ctx context.Context, t *testing.T) {
	t.Helper()
	c.run(ctx, t, compose.Up)
	c.id = c.run(ctx, t, "docker ps --all --quiet --no-trunc --filter=label="+project+c.mark+" --filter=label="+oneOff+"False")
	c.serves(ctx, t)
}

// serves waits until the status says that the controller takes the jobs of its whole configuration, and
// Docker that it is healthy.
func (c *controller) serves(ctx context.Context, t *testing.T) {
	t.Helper()
	c.until(ctx, t, "the controller takes jobs and is healthy", starts, func(ctx context.Context) (bool, error) {
		health, err := c.types(ctx, "docker inspect --format={{.State.Health.Status}} "+c.id)
		if err != nil || health != "healthy" {
			return false, err
		}
		now, err := c.status(ctx)
		return err == nil && now.Controller == status.Running && now.Host != nil && now.Host.Admission.State == state.AdmissionOpen &&
			slices.ContainsFunc(now.RunnerImages, func(i status.RunnerImage) bool { return i.State == state.ImageCurrent }) &&
			!slices.ContainsFunc(c.wants, func(w status.ScaleSet) bool { return !takes(now, w) }), err
	})
}

// takes says whether the status has a scale set that takes jobs as this one would.
func takes(now status.Document, want status.ScaleSet) bool {
	return slices.ContainsFunc(now.ScaleSets, func(s status.ScaleSet) bool {
		return s.State == state.ScaleSetServing && s.URL == want.URL && s.Profile == want.Profile &&
			slices.ContainsFunc(s.Labels, func(l status.Label) bool { return l.Name == want.Labels[0].Name })
	})
}

// stop ends the controller. After the grace period of the Compose file Docker would kill it, and tell
// another code.
func (c *controller) stop(ctx context.Context, t *testing.T) {
	t.Helper()
	began := time.Now()
	c.run(ctx, t, "docker compose stop")
	summary.Tell(t, "the controller stopped in %s", time.Since(began).Round(time.Second))
	if how := c.run(ctx, t, "docker inspect --format={{.State.ExitCode}}/{{.RestartCount}} "+c.id); how != "0/0" {
		t.Errorf("the code of its end, and how often Docker had started it again, are %s; want 0/0", how)
	}
	now, err := c.status(ctx)
	c.must(ctx, t, err)
	if h := now.Host; now.Controller != status.Stopped || h == nil || h.Admission.State != state.AdmissionClosed || h.Admission.Code == nil || *h.Admission.Code != "stopping" {
		t.Error(c.place.Public("after a stop the controller is " + string(now.Controller) + ", and its machine is " + shown(h)))
	}
}

// status is asked in a container of its own, so it answers also while no controller runs.
func (c *controller) status(ctx context.Context) (now status.Document, err error) {
	said, err := c.types(ctx, compose.Run+" status --json")
	if err == nil {
		err = json.Unmarshal([]byte(said), &now)
	}
	if err == nil {
		c.last = now
	}
	return now, err
}

// until waits for what a running controller does, and ends the test when it does not come.
func (c *controller) until(ctx context.Context, t *testing.T, what string, limit time.Duration, is func(context.Context) (bool, error)) {
	t.Helper()
	began := time.Now()
	limited, enough := context.WithTimeout(ctx, limit)
	defer enough()
	err := again(limited, func(ctx context.Context) error {
		how, err := c.types(ctx, "docker inspect --format={{.State.Status}}/{{.RestartCount}} "+c.id)
		if err == nil && how != "running/0" {
			enough()
			return fmt.Errorf("the controller ended by itself: %s", how)
		}
		so, unknown := is(ctx)
		if err = errors.Join(err, unknown); err == nil && !so {
			err = errors.New("it is not so")
		}
		return err
	})
	took := time.Since(began).Round(time.Second)
	if err != nil {
		c.must(ctx, t, fmt.Errorf("%s: this did not come in %s, of the %s that it had: %w", what, took, limit, err))
	}
	summary.Tell(t, "%s, after %s", what, took)
}

// has is what an instance made on this machine. No other one than that of this test was here.
func (c *controller) has(ctx context.Context) ([]engine.Object, error) {
	return c.engine.Owned(ctx, engine.Owner{Instance: engine.AnyInstance})
}

// bare holds that no instance has anything on this machine.
func (c *controller) bare(ctx context.Context, t *testing.T) {
	t.Helper()
	left, err := c.has(ctx)
	c.must(ctx, t, err)
	for _, one := range left {
		t.Error(c.place.Public(fmt.Sprintf("this machine has the %s %s of the instance %s; want nothing of any", one.Kind, one.Name, one.Owner.Instance)))
	}
}
