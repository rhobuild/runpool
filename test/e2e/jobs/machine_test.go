// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	adapter "github.com/rhobuild/runpool/v2/internal/engine/docker"
)

const (
	// runpool names the image of Runpool that the engine has.
	runpool = "RUNPOOL_IMAGE_CONTRACT"
	// runner is GitHub's own image, as it publishes it.
	runner = "ghcr.io/actions/actions-runner:2.339.1@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f"
)

// machine is what a controller has on this one.
type machine struct {
	instance string
	engine   *adapter.Engine
	maker    capsule.Maker
	image    engine.Image
	uplink   engine.Network
	reach    egress.Reach
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	named := os.Getenv(runpool)
	if named == "" {
		t.Skip("set " + runpool + " to an image of Runpool that the engine has: this starts containers with every right there")
	}
	client, err := adapter.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	m := &machine{instance: "jobs-" + strings.ToLower(rand.Text())[:10], engine: client}
	if m.image, err = client.Pull(t.Context(), runner, runtime.GOARCH, nil); err != nil {
		t.Fatal(err)
	}
	if m.uplink, err = client.Uplink(t.Context(), m.instance); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.clear(t) })
	m.reach = reach(t, m.uplink.Range)
	m.maker = capsule.Maker{Engine: client, Image: ask(t, "image", "inspect", "--format", "{{.Id}}", named),
		Files: files(t, named), Architecture: runtime.GOARCH}
	return m
}

// files is what a capsule is given of the image of Runpool.
func files(t *testing.T, image string) fs.FS {
	t.Helper()
	folder := t.TempDir()
	id := ask(t, "create", image, "nothing")
	defer ask(t, "rm", "--volumes", id)
	for _, each := range []string{"runpool-helper", "runpool-tools"} {
		ask(t, "cp", id+":/"+each, filepath.Join(folder, each))
	}
	return os.DirFS(folder)
}

// reach is the internet, and nothing of this machine or of the networks that it is on.
func reach(t *testing.T, uplink netip.Prefix) egress.Reach {
	t.Helper()
	held, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	here := egress.Machine{Engine: []netip.Prefix{uplink}}
	for _, one := range held {
		prefix := netip.MustParsePrefix(one.String())
		here.Own = append(here.Own, netip.PrefixFrom(prefix.Addr(), prefix.Addr().BitLen()))
		here.Networks = append(here.Networks, prefix)
	}
	reached, err := here.Reach(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return reached
}

// job runs one capsule from its start to its end, and takes it away. Its trouble may have
// a name of GitHub's, so another tells it.
func (m *machine) job(ctx context.Context, t *testing.T, named string, credential capsule.Credential, trouble func(error)) ran {
	ctx, stop := context.WithTimeout(ctx, one)
	defer stop()
	result, heard := ran{runner: named}, make(chan time.Time, 1)
	result.state, result.err = m.maker.Run(ctx, capsule.Job{
		Instance: m.instance, Runner: named, Image: m.image, Wall: engine.WallNone, Uplink: m.uplink, Reach: m.reach,
		Limits: engine.Limits{Processors: 2e9, Memory: 6 << 30, Processes: 4096, Log: 8 << 20, Stop: 20 * time.Second},
	}, credential, capsule.Tell{
		Busy: func() {
			select {
			case heard <- time.Now():
			default: // it is said again each minute, and the first is the one that counts
			}
		},
		Trouble: trouble,
	})
	if result.err == nil {
		// The words of the helper have the first stream for themselves, and the runner has the second.
		log, err := exec.CommandContext(ctx, "docker", "logs", "--timestamps", "runpool-"+m.instance+"-"+named+"-"+string(engine.PartCapsule)).CombinedOutput()
		said, unread := line(string(log))
		if err != nil {
			unread = err
		}
		select {
		case word := <-heard:
			result.late, result.err = word.Sub(said), unread
		default:
			result.err = errors.New("it ended and never said that it had a job")
		}
	}
	ctx, done := after(t)
	defer done()
	if err := m.maker.Remove(ctx, m.instance, named); err != nil {
		t.Errorf("%s: what it left stays: %v", named, err)
	}
	return result
}

// clear removes the network of the instance, which is all that has to be there.
func (m *machine) clear(t *testing.T) {
	ctx, done := after(t)
	defer done()
	left, err := m.engine.Owned(ctx, engine.Owner{Instance: m.instance})
	if err != nil {
		t.Error(err)
	}
	for _, one := range left {
		if one.Owner.Part != engine.PartUplink {
			t.Errorf("the jobs left a %s of %s", one.Owner.Part, one.Owner.Runner)
		}
		if err := m.engine.Remove(ctx, one); err != nil {
			t.Error(err)
		}
	}
}

// after is the time that what was made has to leave, once its test has ended.
func after(t *testing.T) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Minute) //nolint:forbidigo // the test has ended, and what it made has to leave
}

func ask(t *testing.T, args ...string) string {
	t.Helper()
	said, err := exec.CommandContext(t.Context(), "docker", args...).Output()
	if err != nil {
		t.Fatalf("docker %s: %v", args[0], err)
	}
	return strings.TrimSpace(string(said))
}
