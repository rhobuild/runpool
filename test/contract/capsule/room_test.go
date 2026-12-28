// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	adapter "github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// small gives a folder on a disk of 256 MiB, in which the person of this machine may write.
func small(t *testing.T) string {
	t.Helper()
	disk, file := t.TempDir(), filepath.Join(t.TempDir(), "disk")
	if err := errors.Join(os.WriteFile(file, nil, 0o600), os.Truncate(file, 256<<20)); err != nil {
		t.Fatal(err)
	}
	for _, command := range [][]string{
		{"mkfs.ext4", "-q", "-m", "0", "-E", fmt.Sprintf("root_owner=%d:%d", os.Getuid(), os.Getgid()), file},
		{"mount", "-o", "loop", file, disk},
	} {
		if _, err := root("", command...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if _, err := root("", "umount", "--lazy", disk); err != nil {
			t.Error(err)
		}
	})
	return disk
}

// hosted is the engine as a controller has it, whose container is on the network of its machine.
type hosted struct{ controller.Engine }

func (hosted) Self(context.Context) (engine.Self, error) { return engine.Self{OnMachine: true}, nil }

// fills writes in the folder of the Docker inside, as a job does, until nothing more goes in.
// What the system holds back of the first file is free once that is on the disk.
const fills = `for size in 1M 4k 1k; do /bin/busybox dd if=/dev/zero of=/var/lib/docker/$size bs=$size; /bin/busybox sync; done; true`

// The state of a controller and the volumes of the jobs of its machine are on one disk, and a
// job fills it. No controller starts there while the job runs, and nothing of it is removed.
// Once it has ended, Docker removes what it left on a disk with no room, and the controller
// starts with its state.
func TestAControllerStartsOnTheDiskThatAJobFilled(t *testing.T) {
	job, _ := images(t)
	image := filepath.Join(t.TempDir(), "idle.tar")
	id := ask(t, "", "create", job)
	ask(t, "", "cp", id+":/idle.tar", image)
	ask(t, "", "rm", "--volumes", id)

	disk := small(t)
	set(t, "data-root", filepath.Join(disk, "docker"))
	ask(t, "", "import", image, idle)
	client, err := adapter.NewEngine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	folder := filepath.Join(disk, "state") // which the store of a controller finds, and never makes
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	starts := func() (instance string, err error) {
		store, err := controller.OpenState(t.Context(), folder, hosted{client}, slog.New(slog.DiscardHandler))
		if err != nil {
			return "", err
		}
		return store.Instance(), store.Close()
	}
	first, err := starts()
	if err != nil {
		t.Fatal(err)
	}

	its := engine.Owner{Instance: first, Part: engine.PartCapsule, Runner: "fills"}
	named := name(t, "capsule")
	command := []string{"run", "--detach", "--name", named, "--network", "none", "--volume", "/var/lib/docker"}
	for key, value := range its.Labels() {
		command = append(command, "--label", key+"="+value)
	}
	ask(t, "", append(command, idle, "/bin/busybox", "sleep", "3600")...)
	ask(t, "", "exec", named, "/bin/busybox", "sh", "-c", fills)
	if instance, err := starts(); !errors.Is(err, state.ErrDiskFull) {
		t.Fatalf("beside a job that fills the disk the controller starts as %q, %v; want %v", instance, err, state.ErrDiskFull)
	}
	if running := ask(t, "", "inspect", "--format", "{{.State.Running}}", named); running != "true" {
		t.Fatalf("the job runs = %s, and nothing may end it", running)
	}

	ask(t, "", "kill", named)
	ask(t, "", "wait", named)
	if again, err := starts(); err != nil || again != first {
		t.Fatalf("once the job has ended the controller starts as %q, %v; want %q", again, err, first)
	}
	if left, err := client.Owned(t.Context(), its); err != nil || len(left) > 0 {
		t.Errorf("the job left %+v, %v", left, err)
	}
}
