// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package capsule_test holds the programs of Runpool's image to what only a real Docker
// and a real kernel show of them: it starts capsules as a job has them, each with the
// helper of the image as its first process.
package capsule_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// contract is the variable that names the image of Runpool, as the engine has it.
const contract = "RUNPOOL_IMAGE_CONTRACT"

// name is that of an object of one test on the engine.
func name(t *testing.T, of string) string {
	return "runpool-capsule-" + filepath.Base(t.Name()) + "-" + of
}

// The folders in which each of the two iptables lies in a container, by the same names. The
// folder where the Docker inside looks is a link to one of them.
const (
	runpools = "/runpool/runpools"
	ubuntus  = "/runpool/ubuntus"
)

// jobName is that of the image that a job of these tests runs in. A build finds an image
// of the engine by its name alone, and looks for an ID in a registry.
const jobName = "runpool-check:job"

// jobs is that image.
var jobs = sync.OnceValues(func() (string, error) {
	return docker("", "build", "--quiet", "--tag", jobName, ".")
})

// images gives the image of a job, and a folder with what a capsule is given of the
// image of Runpool.
func images(t *testing.T) (job, files string) {
	t.Helper()
	image := os.Getenv(contract)
	if image == "" {
		t.Skip("set " + contract + " to an image of Runpool that the engine has: this starts containers with every right there")
	}
	job, err := jobs()
	if err != nil {
		t.Fatal(err)
	}
	return job, gathered(t, image, job)
}

// gathered gives a folder with the helper and the iptables of the image, and with that
// of Ubuntu below the same names.
func gathered(t *testing.T, image, job string) string {
	t.Helper()
	folder := t.TempDir()
	from := func(image, path, to string) {
		id := ask(t, "", "create", image, "nothing")
		defer ask(t, "", "rm", "--volumes", id)
		ask(t, "", "cp", id+":"+path, filepath.Join(folder, to))
	}
	from(image, "/runpool-helper", "helper")
	from(image, "/runpool-tools", filepath.Base(runpools))
	from(image, "/runpool-tools", filepath.Base(ubuntus))
	from(job, "/ubuntu", filepath.Base(ubuntus)+"/xtables-nft-multi")
	return folder
}

// with gives a copy of the folder in which one of the two is where Docker looks.
func with(t *testing.T, files, iptables string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "runpool")
	if err := errors.Join(os.CopyFS(folder, os.DirFS(files)), os.Symlink(iptables, filepath.Join(folder, filepath.Base(protocol.BinFolder)))); err != nil {
		t.Fatal(err)
	}
	return folder
}

// capsule is one of a test. Its input is open from its start to the end of the test.
type capsule struct {
	name  string
	in    io.Writer
	words *json.Decoder
	leave context.CancelFunc // ends the reading of its words
}

// soon is how long a capsule has for its next word and for its end, which is more than its
// helper gives to Docker and to the runner's version. One that takes longer is told with
// its log. The limit of the suite would end the other tests with it, and clean nothing.
const soon = 3 * time.Minute

// start gives a capsule that has started.
func start(t *testing.T, job, files string, change func(*protocol.Order)) *capsule {
	t.Helper()
	c := create(t, job, files, change)
	c.start(t)
	return c
}

// create makes a capsule as a job has it. change says what its order has of its own.
func create(t *testing.T, job, files string, change func(*protocol.Order)) *capsule {
	t.Helper()
	network := name(t, "network")
	ask(t, "", "network", "create", "--internal", network)
	t.Cleanup(func() { tidy(t, "network", "rm", network) })
	return createOn(t, network, rangeOf(t, network).Masked().Addr().Next(), job, files, change)
}

// rangeOf is that of a network of the engine.
func rangeOf(t *testing.T, network string) netip.Prefix {
	t.Helper()
	one, err := netip.ParsePrefix(ask(t, "", "network", "inspect", "--format", "{{(index .IPAM.Config 0).Subnet}}", network))
	if err != nil {
		t.Fatal(err)
	}
	return one
}

// createOn makes a capsule on a network whose way out is a gateway.
func createOn(t *testing.T, network string, gateway netip.Addr, job, files string, change func(*protocol.Order)) *capsule {
	t.Helper()
	c := &capsule{name: name(t, "capsule")}
	var image struct {
		User, WorkingDir string
		Env              []string
	}
	if err := json.Unmarshal([]byte(ask(t, "", "image", "inspect", "--format", "{{json .Config}}", job)), &image); err != nil {
		t.Fatal(err)
	}
	listener := image.WorkingDir + "/bin/Runner.Listener"
	order := protocol.Order{
		Version: protocol.Version, Gateway: gateway, User: image.User, Folder: image.WorkingDir,
		Variables: image.Env, Runner: []string{listener}, Listener: listener, Wait: 15 * 60,
	}
	if change != nil {
		change(&order)
	}
	text, err := order.Encode()
	if err == nil {
		err = os.WriteFile(filepath.Join(files, filepath.Base(protocol.Path)), text, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	ask(t, "", "create", "--name", c.name, "--network", network, "--privileged", "--user", "0", "--interactive",
		"--volume", "/var/lib/docker", "--entrypoint", protocol.HelperPath, job, "capsule")
	t.Cleanup(func() { tidy(t, "rm", "--force", "--volumes", c.name) })
	ask(t, "", "cp", files, c.name+":/")
	return c
}

func (c *capsule) start(t *testing.T) {
	t.Helper()
	ctx, leave := context.WithCancel(t.Context())
	attached := exec.CommandContext(ctx, "docker", "start", "--attach", "--interactive", c.name)
	in, noIn := attached.StdinPipe()
	said, noWords := attached.StdoutPipe()
	if err := errors.Join(noIn, noWords); err != nil {
		t.Fatal(err)
	}
	if err := attached.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = attached.Wait() }) //nolint:errcheck // the end of the test ends it
	c.in, c.words, c.leave = in, json.NewDecoder(said), leave
}

// says gives the next word of the helper.
func (c *capsule) says(t *testing.T) protocol.Word {
	t.Helper()
	late := time.AfterFunc(soon, c.leave)
	defer late.Stop()
	var word protocol.Word
	if err := c.words.Decode(&word); err != nil {
		t.Fatalf("the capsule says no word, %v, and its log is\n%s", err, c.log(t))
	}
	return word
}

// ready waits for the moment at which the capsule waits for its credential: its Docker
// answers then, and no runner has started.
func (c *capsule) ready(t *testing.T) {
	t.Helper()
	if word := c.says(t); word.Word != protocol.Ready {
		t.Fatalf("the capsule says %+v, and its log is\n%s", word, c.log(t))
	}
}

// log is all that the capsule has written, its words too.
func (c *capsule) log(t *testing.T) string {
	t.Helper()
	return written(t, c.name)
}

// written is all that a container has written, on both of its outputs: a program tells on the
// second one why it ended.
func written(t *testing.T, container string) string {
	t.Helper()
	text, err := exec.Command("docker", "logs", container).CombinedOutput()
	if err != nil {
		t.Fatalf("docker logs: %v: %s", err, text)
	}
	return string(text)
}

// ends waits for the end of the capsule, and gives its code.
func (c *capsule) ends(t *testing.T) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), soon)
	defer cancel()
	said, err := exec.CommandContext(ctx, "docker", "wait", c.name).Output()
	if err != nil {
		t.Fatalf("the capsule does not end, %v, and its log is\n%s", err, c.log(t))
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(said)))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// docker asks the Docker inside.
func (c *capsule) docker(t *testing.T, args ...string) string {
	t.Helper()
	return ask(t, "", append([]string{"exec", c.name, "docker"}, args...)...)
}

// idle is the image that containers inside are made of.
const idle = "idle:1"

func (c *capsule) idle(t *testing.T) {
	t.Helper()
	c.docker(t, "import", "/idle.tar", idle)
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

// code is the one that a command ended with, and none of a program when it did not run.
func code(err error) int {
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		return ended.ExitCode()
	}
	return -1
}

func docker(in string, args ...string) (string, error) { return program(in, "docker", args...) }

// program gives what one of this machine says.
func program(in, name string, args ...string) (string, error) {
	var out, said strings.Builder
	c := exec.Command(name, args...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(in), &out, &said
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(said.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// root gives what a program says that needs every right on this machine. The person of a
// machine of GitHub is asked for no password.
func root(in string, args ...string) (string, error) {
	return program(in, "sudo", append([]string{"--non-interactive"}, args...)...)
}
