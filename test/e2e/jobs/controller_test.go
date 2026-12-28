// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	adapter "github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/summary"
)

const (
	runpool = "RUNPOOL_IMAGE_CONTRACT" // names the image of Runpool that the engine has
	data    = "/var/lib/runpool"       // is where the container has the folder of the state
	// configuration has the room of two jobs on a machine of GitHub, which has 4 processors and
	// 16 GB. Of its disk GitHub promises 14 GB.
	configuration = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, freeDisk: 2GiB}
profiles: [{name: %[1]s, cpu: 1.5, memory: 6GiB, labels: [%[2]s]}]
targets: [{urls: [%[3]q], credential: github, profiles: [%[1]s]}]
credentials: [{name: github, githubApp: {clientID: %[4]q, installationID: %[5]d, privateKeyFile: /etc/runpool/key}}]
`
)

// controller is Runpool in its container, with what an operator gives it.
type controller struct {
	*gitHub
	engine *adapter.Engine
	image  string
	folder string // what the container is given of this machine
	id     string // of the container
	last   seen   // the state as it was read last
}

// newController makes the container and does not start it.
func newController(ctx context.Context, t *testing.T, at *gitHub) *controller {
	t.Helper()
	image := os.Getenv(runpool)
	if image == "" {
		t.Skip("set " + runpool + " to an image of Runpool that the engine has: this starts containers with every right there")
	}
	e, err := adapter.NewEngine(ctx)
	at.must(t, err)
	t.Cleanup(func() { e.Close() })
	c := &controller{gitHub: at, engine: e, image: image, folder: t.TempDir()}
	// The controller is root with no right to pass over a mode. So its key belongs to root, and
	// anybody may write in the folder of its state, from which this test takes the files away.
	dir, given, key := c.folder+"/state", c.folder+"/given", c.folder+"/given/key"
	c.must(t, errors.Join(os.Mkdir(dir, 0o755), os.Chmod(dir, 0o777), os.Mkdir(given, 0o755), os.WriteFile(key, []byte(at.app.Key.Reveal()), 0o600)))
	c.run(ctx, t, "sudo", "-n", "chown", "root:root", key)
	t.Setenv("CGO_ENABLED", "0") // The image has no library of C.
	c.run(ctx, t, "go", "build", "-o", c.folder+"/program", "./program")
	c.id = c.run(ctx, t, "docker", "create", "--label=io.runpool.controller=true", "--network=host", "--restart=always", "--stop-timeout=45",
		"--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--volume=/var/run/docker.sock:/var/run/docker.sock",
		"--volume="+dir+":"+data, "--volume="+given+":"+filepath.Dir(config.Path)+":ro",
		"--volume="+c.folder+"/program:/program:ro", "--entrypoint=/program", c.image, config.Path, data)
	t.Cleanup(func() { c.leave(t) })
	return c
}

// serve starts the controller for a repository, with one label beside the profile, and waits until
// it takes jobs.
func (c *controller) serve(ctx context.Context, t *testing.T, of place.Address, label string) {
	t.Helper()
	url, installation := c.place.Target(of)
	text := fmt.Sprintf(configuration, c.mark, label, url, c.app.ID, installation)
	c.must(t, os.WriteFile(filepath.Join(c.folder, "given", filepath.Base(config.Path)), []byte(text), 0o644))
	c.run(ctx, t, "docker", "start", c.id)
	c.until(ctx, t, "the controller takes jobs", 12*time.Minute, func(ctx context.Context) (bool, error) {
		now, err := c.state(ctx)
		return now.Host.Admission.State == state.AdmissionOpen &&
			slices.ContainsFunc(now.Images, func(i state.Image) bool { return i.State == state.ImageCurrent }) &&
			slices.ContainsFunc(now.ScaleSets, func(s state.ScaleSet) bool {
				return s.State == state.ScaleSetServing && s.Target.URL == url && slices.ContainsFunc(s.Labels, func(l state.Label) bool { return l.Name == label })
			}), err
	})
}

// stop ends the controller as an operator does. After 45 seconds Docker would kill it, and tell
// another code.
func (c *controller) stop(ctx context.Context, t *testing.T) {
	t.Helper()
	began := time.Now()
	c.run(ctx, t, "docker", "stop", c.id)
	summary.Tell(t, "the controller stopped in %s", time.Since(began).Round(time.Second))
	if how := c.run(ctx, t, "docker", "inspect", "--format={{.State.ExitCode}} {{.RestartCount}}", c.id); how != "0 0" {
		t.Errorf("the code of its end, and how often Docker had started it again, are %s; want 0 0", how)
	}
	now, err := c.state(ctx)
	c.must(t, err)
	if a := now.Host.Admission; a.State != state.AdmissionClosed || a.Code != "stopping" {
		t.Errorf("a controller that stopped leaves the machine as %s, by %q", a.State, a.Code)
	}
}

// seen is what the program tells of the state.
type seen struct {
	Instance  string
	Host      state.Host
	ScaleSets []state.ScaleSet
	Runners   []state.Runner
	Images    []state.Image
}

// state asks a container of its own, so it may be asked while no controller runs.
func (c *controller) state(ctx context.Context) (now seen, err error) {
	said, err := run(ctx, "docker", "run", "--rm", "--network=none", "--volume="+c.folder+"/state:"+data,
		"--volume="+c.folder+"/program:/program:ro", "--entrypoint=/program", c.image, data)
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
	ctx, enough := context.WithTimeout(ctx, limit)
	defer enough()
	err := again(ctx, func(ctx context.Context) error {
		how, err := run(ctx, "docker", "inspect", "--format={{.State.Status}} {{.RestartCount}}", c.id)
		if err == nil && how != "running 0" {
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
		t.Fatal(c.public(fmt.Sprintf("%s: this did not come in %s, of the %s that it had: %v", what, took, limit, err)))
	}
	summary.Tell(t, "%s, after %s", what, took)
}

// leave takes away the controller and all that its instance has here, also when the state that names
// it cannot be read any more. When the test failed it first tells what corrects the failure with no
// second run.
func (c *controller) leave(t *testing.T) {
	ctx, done := after(t)
	defer done()
	_, unread := c.state(ctx)
	c.check(t, unread)
	if t.Failed() {
		log, silent := exec.CommandContext(ctx, "docker", "logs", "--tail=150", c.id).CombinedOutput()
		there, unlisted := run(ctx, "docker", "ps", "--all", "--format={{.Names}}: {{.Status}}")
		for i := range c.last.ScaleSets {
			c.last.ScaleSets[i].Target.GitHubID = 0 // GitHub tells by it which repository this is.
		}
		held, unwritten := json.MarshalIndent(c.last, "", " ")
		t.Log(c.public(fmt.Sprintf("the controller said:\n%s\nthe containers are:\n%s\nthe state held:\n%s", log, there, held)))
		c.check(t, errors.Join(silent, unlisted, unwritten))
	}
	_, stays := run(ctx, "docker", "rm", "--force", c.id)
	left, unlisted := c.engine.Owned(ctx, engine.Owner{Instance: c.last.Instance})
	c.check(t, errors.Join(stays, unlisted, engine.RemoveAll(ctx, c.engine, left)))
}

// after is the time that what was made has to leave, once its test has ended.
func after(t *testing.T) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Minute) //nolint:forbidigo // the test has ended, and what it made has to leave
}

// again asks each few seconds until nothing is wrong. When its context ends it gives the last two
// errors, since that of the end says nothing of what was asked.
func again(ctx context.Context, ask func(context.Context) error) error {
	for last := error(nil); ; {
		err := ask(ctx)
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return errors.Join(err, last)
		}
		last = err
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// run is for a command without which the test cannot go on.
func (c *controller) run(ctx context.Context, t *testing.T, name string, args ...string) string {
	t.Helper()
	said, err := run(ctx, name, args...)
	c.must(t, err)
	return said
}

// run gives what a command answers, and with an error what it said of it.
func run(ctx context.Context, name string, args ...string) (string, error) {
	said, err := exec.CommandContext(ctx, name, args...).Output()
	if failed, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("%s %s: %w: %s", name, args[0], err, failed.Stderr)
	}
	return strings.TrimSpace(string(said)), err
}
