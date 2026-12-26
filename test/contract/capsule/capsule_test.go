// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package capsule_test holds the programs of Runpool's image to what only a real Docker
// and a real kernel show of them: it starts capsules as a job has them, each with the
// helper of the image as its first process.
package capsule_test

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// contract is the variable that names the image of Runpool, as the engine has it.
const contract = "RUNPOOL_IMAGE_CONTRACT"

// name is that of an object of one test on the engine.
func name(t *testing.T, of string) string {
	return "runpool-capsule-" + filepath.Base(t.Name()) + "-" + of
}

// capsule starts a capsule as a job has it, up to the moment at which it waits for the
// credential of its runner: its Docker answers then, and no runner starts.
func capsule(t *testing.T, job, files string) {
	t.Helper()
	network, capsule := name(t, "network"), name(t, "capsule")
	ask(t, "", "network", "create", "--internal", network)
	t.Cleanup(func() { tidy(t, "network", "rm", network) })
	subnet, err := netip.ParsePrefix(ask(t, "", "network", "inspect", "--format", "{{(index .IPAM.Config 0).Subnet}}", network))
	if err != nil {
		t.Fatal(err)
	}
	var image struct {
		User, WorkingDir string
		Env              []string
	}
	if err := json.Unmarshal([]byte(ask(t, "", "image", "inspect", "--format", "{{json .Config}}", job)), &image); err != nil {
		t.Fatal(err)
	}
	listener := image.WorkingDir + "/bin/Runner.Listener"
	order, err := protocol.Order{
		Version: protocol.Version, Gateway: subnet.Masked().Addr().Next(), User: image.User, Folder: image.WorkingDir,
		Variables: image.Env, Runner: []string{listener}, Listener: listener, Wait: 15 * 60,
	}.Encode()
	if err == nil {
		err = os.WriteFile(filepath.Join(files, filepath.Base(protocol.Path)), order, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	ask(t, "", "create", "--name", capsule, "--network", network, "--privileged", "--user", "0", "--interactive",
		"--volume", "/var/lib/docker", "--entrypoint", protocol.HelperPath, job, "capsule")
	t.Cleanup(func() { tidy(t, "rm", "--force", "--volumes", capsule) })
	ask(t, "", "cp", files, capsule+":/")
	start := exec.CommandContext(t.Context(), "docker", "start", "--attach", capsule)
	said, err := start.StdoutPipe()
	if err == nil {
		err = start.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = start.Wait() }) //nolint:errcheck // the end of the test ends it
	var word protocol.Word
	if err := json.NewDecoder(said).Decode(&word); err != nil || word.Word != protocol.Ready {
		log, _ := exec.Command("docker", "logs", capsule).CombinedOutput() //nolint:errcheck // the fault is told without it
		t.Fatalf("the capsule says %+v, %v, and its log is\n%s", word, err, log)
	}
}

// tidy takes an object away at the end of its test.
func tidy(t *testing.T, args ...string) {
	if _, err := docker("", args...); err != nil {
		t.Error(err)
	}
}

// ask gives what the docker command answers.
func ask(t *testing.T, in string, args ...string) string {
	t.Helper()
	answer, err := docker(in, args...)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func docker(in string, args ...string) (string, error) {
	var out, said strings.Builder
	c := exec.Command("docker", args...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(in), &out, &said
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(said.String()))
	}
	return strings.TrimSpace(out.String()), nil
}
