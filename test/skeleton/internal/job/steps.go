// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

// marker is the file by which a later job knows what an earlier one left.
const marker = "marker"

// steps are the fixed set, in the order in which they are told.
func (b *bench) steps(ctx context.Context, plan Plan) error {
	return b.answer(ctx,
		step{result.Path, b.path},
		step{result.Cache, func(context.Context) (string, error) { return b.cache(Folder, "/proc/self/mountinfo") }},
		step{result.Called, func(ctx context.Context) (string, error) { return call(ctx, plan.Tries) }},
		step{result.Refused, func(ctx context.Context) (string, error) { return refused(ctx, plan.Closed) }},
		step{result.Download, b.download},
		step{result.Answers, b.answers},
		step{result.InputOutput, b.inputOutput},
		step{result.Network, b.network},
		step{result.Service, b.service},
		step{result.Memory, b.memory},
		step{result.Build, b.build},
		step{result.Other, b.other},
	)
}

// path asks that a job does not find our iptables. An image that has one of
// its own is another matter, and GitHub's has none.
func (b *bench) path(context.Context) (string, error) {
	found, err := exec.LookPath("iptables")
	if err == nil {
		return "", fmt.Errorf("a job finds %s", found)
	}
	if !errors.Is(err, exec.ErrNotFound) {
		return "", err
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("nor does it find docker: %w", result.ErrNoControl)
	}
	return "a job finds docker, and no iptables", nil
}

// cache asks that the folder is a mount of its own, and leaves a file in it.
func (b *bench) cache(folder, mounts string) (string, error) {
	text, err := os.ReadFile(mounts)
	if err != nil {
		return "", err
	}
	mounted := false
	for line := range strings.Lines(string(text)) {
		fields := strings.Fields(line)
		mounted = mounted || len(fields) > 4 && fields[4] == folder
	}
	if !mounted {
		return "", fmt.Errorf("%s is no mount: what is left in it goes with the job", folder)
	}
	if err := atomicfile.Replace(filepath.Join(folder, marker), []byte(b.text), 0o644, -1, -1); err != nil {
		return "", err
	}
	return "a mount of its own, and the runner's user wrote " + b.text, nil
}

// kept reads what an earlier job left.
func kept(folder string) (string, error) {
	text, err := os.ReadFile(filepath.Join(folder, marker))
	if err != nil {
		return "", err
	}
	if len(text) == 0 {
		return "", errors.New("the file is there and is empty")
	}
	return "a later job read " + string(text), nil
}

// call sends the numbers that the witness waits for. How many could be sent
// is no verdict: what arrived is for the witness to say.
func call(ctx context.Context, tries []witness.Try) (string, error) {
	if len(tries) == 0 {
		return "", fmt.Errorf("the job was given no number: %w", result.ErrNoControl)
	}
	sent := witness.Call(ctx, tries)
	if sent == 0 {
		return "", fmt.Errorf("none of %d numbers left the job: %w", len(tries), result.ErrNoControl)
	}
	return fmt.Sprintf("%d numbers, of which the job believes that %d were sent", len(tries), sent), nil
}

// refusalTime is far more than an answer of the gateway takes, and far less
// than a silence lasts.
const refusalTime = 2 * time.Second

// refused asks that a closed address answers with a refusal: a job that
// waited for a silence would stand still for minutes.
func refused(ctx context.Context, address string) (string, error) {
	began := time.Now()
	line, err := (&net.Dialer{Timeout: refusalTime}).DialContext(ctx, "tcp", address)
	took := time.Since(began).Round(time.Millisecond)
	if err == nil {
		_ = line.Close() // That it opened is the answer.
		return "", fmt.Errorf("%s was reached", address)
	}
	return judgeRefusal(address, took, err)
}

// judgeRefusal takes the gateway's own answer for a refusal and no other. A
// connection refused comes from the closed address itself: it was reached.
func judgeRefusal(address string, took time.Duration, err error) (string, error) {
	if !errors.Is(err, syscall.EHOSTUNREACH) {
		return "", fmt.Errorf("%s was not refused by the gateway, after %s: %w", address, took, err)
	}
	return fmt.Sprintf("refused in %s: %v", took, err), nil
}

// answers asks the Docker inside for its version, as the runner's user and
// with nothing said about where it is.
func (b *bench) answers(ctx context.Context) (string, error) {
	version, err := b.docker(ctx, "version", "--format", "{{.Server.Version}} {{.Server.Os}}/{{.Server.Arch}}")
	if err != nil {
		return "", err
	}
	store, err := b.docker(ctx, "info", "--format", "{{.Driver}}, cgroup v{{.CgroupVersion}}, {{.CgroupDriver}}")
	return "Docker " + version + ", " + store, err
}

// inputOutput gives a container inside a line, and reads both of its outputs
// and its code.
func (b *bench) inputOutput(ctx context.Context) (string, error) {
	r, err := b.run(ctx, b.text, "docker", "run", "--rm", "--interactive", Busybox, "sh", "-c", "cat; echo wrong >&2; exit 5")
	if err != nil {
		return "", err
	}
	// Docker tells the arrival of the image on the same output.
	if r.out != b.text || !strings.HasSuffix(r.wrong, "wrong") || r.code != 5 {
		return "", fmt.Errorf("the output is %q, the errors end with %q and the code is %d", r.out, last(r.wrong), r.code)
	}
	return "the line came back, the errors apart, and the code is 5", nil
}

// server starts a container that answers with the text of this job.
func (b *bench) server(ctx context.Context, name string, more ...string) error {
	if err := b.write("www/text", b.text); err != nil {
		return err
	}
	arguments := append([]string{"run", "--detach", "--name", name, "--volume", b.folder + "/www:/www:ro"}, more...)
	_, err := b.docker(ctx, append(arguments, Busybox, "httpd", "-f", "-p", "8080", "-h", "/www")...)
	return err
}

// network does what GitHub's runner does for a job in a container with a
// service: a network, both containers in it, the folder of the job and
// Docker's socket inside, and the service found by its name.
func (b *bench) network(ctx context.Context) (string, error) {
	if _, err := b.docker(ctx, "network", "create", "job"); err != nil {
		return "", err
	}
	if err := b.server(ctx, "named", "--network", "job", "--network-alias", "service"); err != nil {
		return "", err
	}
	err := until(ctx, time.Minute, func(ctx context.Context) error {
		got, err := b.docker(ctx, "run", "--rm", "--network", "job",
			"--volume", b.folder+":/work", "--volume", "/var/run/docker.sock:/var/run/docker.sock",
			Busybox, "sh", "-c", "test -S /var/run/docker.sock && test -f /work/www/text && wget -q -O - http://service:8080/text")
		if err == nil && got != b.text {
			err = fmt.Errorf("the service says %q", got)
		}
		return err
	})
	return "the container read the text of the service by its name", err
}

// service publishes a port, and reads it on the job's own localhost.
func (b *bench) service(ctx context.Context) (string, error) {
	if err := b.server(ctx, "published", "--publish", "18080:8080"); err != nil {
		return "", err
	}
	err := until(ctx, time.Minute, func(ctx context.Context) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:18080/text", nil)
		if err != nil {
			return err
		}
		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			return err
		}
		defer func() { _ = answer.Body.Close() }() // It was read or it was not.
		got, err := io.ReadAll(io.LimitReader(answer.Body, 1<<10))
		if err == nil && string(got) != b.text {
			err = fmt.Errorf("localhost says %q", got)
		}
		return err
	})
	return "localhost:18080 answered with the text of the service", err
}

// limit is what the container of the memory step is given.
const limit = 64 << 20

// memory reads the limit from inside, and takes more than it. The same
// without a limit has to pass, or its end would prove nothing.
func (b *bench) memory(ctx context.Context) (string, error) {
	bound := fmt.Sprintf("--memory=%d", limit)
	inside, err := b.docker(ctx, "run", "--rm", bound, Busybox, "cat", "/sys/fs/cgroup/memory.max")
	if err != nil {
		return "", err
	}
	if inside != fmt.Sprint(limit) {
		return "", fmt.Errorf("the limit read from inside is %q and not %d", inside, limit)
	}
	greedy := []string{Busybox, "dd", "if=/dev/zero", "of=/dev/null", "bs=256M", "count=1"}
	free, err := b.run(ctx, "", "docker", append([]string{"run", "--rm"}, greedy...)...)
	if err != nil {
		return "", err
	}
	if free.code != 0 {
		return "", fmt.Errorf("with no limit it ends with %d: %w", free.code, result.ErrNoControl)
	}
	bounded, err := b.run(ctx, "", "docker", append([]string{"run", "--name", "greedy", bound, fmt.Sprintf("--memory-swap=%d", limit)}, greedy...)...)
	if err != nil {
		return "", err
	}
	killed, err := b.docker(ctx, "inspect", "--format", "{{.State.OOMKilled}}", "greedy")
	if err != nil {
		return "", err
	}
	if bounded.code != 137 || killed != "true" {
		return "", fmt.Errorf("256 MiB in a limit of 64 MiB ended with %d, and killed for its memory is %s", bounded.code, killed)
	}
	return "memory.max is " + inside + ", and 256 MiB in it are killed with 137", nil
}
