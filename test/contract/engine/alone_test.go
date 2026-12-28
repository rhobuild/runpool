// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine_test

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

// servesAlone starts controllers of one instance, each in a container and on a state
// folder of its own. What one of them holds is of the kernel, and here the kernel is shared
// as it is between the containers of a machine.
func servesAlone(t *testing.T, h enginetest.Host) {
	// The rights are those that a controller has.
	on := func(network, volume string) (id string) {
		return created(t, h.Image, []string{"--label=io.runpool.controller=true", "--network=" + network, "--cap-drop=ALL",
			"--security-opt=no-new-privileges", "--volume=" + socket() + ":/var/run/docker.sock", "--volume=" + volume + ":/data"}, "opens a state", "/data")
	}
	original, copied := h.Instance+"-original", h.Instance+"-copied"
	h.Place(engine.KindVolume, original, nil)
	h.Place(engine.KindVolume, copied, nil)
	first, second, apart := on("host", original), on("host", copied), on("bridge", copied)

	instance := serves(t, first)
	copies := created(t, h.Image, []string{"--network=none", "--volume=" + original + ":/data:ro", "--volume=" + copied + ":/copied"},
		"copies a state", "/data", "/copied")
	command(t, nil, "start", "--attach", copies)
	if said, err := ask(nil, "start", "--attach", second); err == nil || !strings.Contains(err.Error(), "has the name of this instance") {
		t.Errorf("beside the first one, the second says %q, %v", said, err)
	}
	if said, err := ask(nil, "start", "--attach", apart); err == nil || !strings.Contains(err.Error(), "network_mode: host") {
		t.Errorf("one on a network of its own says %q, %v", said, err)
	}
	command(t, nil, "kill", first)
	command(t, nil, "wait", first)
	if got := serves(t, second); got != instance {
		t.Errorf("once the first one is killed, the second is of the instance %q; want %q", got, instance)
	}
}

// serves starts a controller that goes on, and gives the instance that it says.
func serves(t *testing.T, container string) (instance string) {
	t.Helper()
	attached := exec.CommandContext(t.Context(), "docker", "start", "--attach", container)
	attached.Env = append(attached.Environ(), "DOCKER_CONTEXT=default")
	var failed strings.Builder
	attached.Stderr = &failed
	said, err := attached.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := attached.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { attached.Wait() }) //nolint:errcheck // it ends with the test or with its container, and what it said was read
	line, err := bufio.NewReader(said).ReadString('\n')
	if err != nil {
		attached.Wait() //nolint:errcheck // the container ended, and what it said is told here
		t.Fatalf("the controller says no instance: %q, %v: %s", line, err, failed.String())
	}
	return strings.TrimSpace(line)
}
