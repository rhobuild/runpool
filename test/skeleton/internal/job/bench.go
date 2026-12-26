// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// The images that the steps use, each by the digest of its list for all
// architectures.
const (
	Busybox  = "public.ecr.aws/docker/library/busybox:1.37.0@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028"
	Emulator = "docker.io/tonistiigi/binfmt:qemu-v10.2.1@sha256:d3b963f787999e6c0219a48dba02978769286ff61a5f4d26245cb6a6e5567ea3"
)

// stepTime is how long one step has.
const stepTime = 6 * time.Minute

// bench is where a job works: a folder of its own, and the Docker inside.
type bench struct {
	folder string
	log    io.Writer
	// text is made anew for each job, so that what is read back can come
	// from nowhere else.
	text string
}

func newBench(log io.Writer) (*bench, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(home, "_work", "skeleton")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	return &bench{folder: folder, log: log, text: rand.Text()}, nil
}

// ran is how a program ended.
type ran struct {
	out, wrong string
	code       int
}

// run runs a program and gives what it wrote on both outputs and its code. An
// error means that it did not run, or that its time ended.
func (b *bench) run(ctx context.Context, input, name string, arguments ...string) (ran, error) {
	_, _ = fmt.Fprintf(b.log, "+ %s %s\n", name, strings.Join(arguments, " ")) // The log is for people alone.
	command := exec.CommandContext(ctx, name, arguments...)
	command.Dir = b.folder
	command.Stdin = strings.NewReader(input)
	var out, wrong bytes.Buffer
	command.Stdout, command.Stderr = &out, io.MultiWriter(&wrong, b.log)
	err := command.Run()
	r := ran{out: strings.TrimSpace(out.String()), wrong: strings.TrimSpace(wrong.String())}
	var ended *exec.ExitError
	if errors.As(err, &ended) && ctx.Err() == nil {
		r.code = ended.ExitCode()
		return r, nil
	}
	return r, err
}

// docker runs one docker command that has to end with 0, and gives what it
// wrote on standard output.
func (b *bench) docker(ctx context.Context, arguments ...string) (string, error) {
	return b.must(ctx, "docker", arguments...)
}

func (b *bench) must(ctx context.Context, name string, arguments ...string) (string, error) {
	r, err := b.run(ctx, "", name, arguments...)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, arguments[0], err)
	}
	if r.code != 0 {
		return "", fmt.Errorf("%s %s ended with %d: %s", name, arguments[0], r.code, last(r.wrong))
	}
	return r.out, nil
}

// last is the end of a text, which is where a program says what went wrong.
func last(text string) string {
	const most = 400
	if len(text) > most {
		return "…" + text[len(text)-most:]
	}
	return text
}

// write puts a file in the folder of the job.
func (b *bench) write(name, text string) error {
	path := filepath.Join(b.folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.Replace(path, []byte(text), 0o644, -1, -1)
}

// step is one question of the job: what was seen, or why it does not hold.
type step struct {
	name string
	ask  func(ctx context.Context) (string, error)
}

// answer asks each question in its own time. One that fails does not keep the
// next from being asked.
func (b *bench) answer(ctx context.Context, steps ...step) error {
	for _, s := range steps {
		asking, cancel := context.WithTimeout(ctx, stepTime)
		seen, err := s.ask(asking)
		cancel()
		line := result.Of(s.name, seen, err)
		_, _ = fmt.Fprintf(b.log, "= %s: %s: %s\n", line.Name, line.Answer, line.Detail) // The one that counts is kept below.
		if err := keep(line); err != nil {
			return err
		}
	}
	return nil
}

// until asks again and again until there is no error or no time.
func until(ctx context.Context, long time.Duration, ask func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, long)
	defer cancel()
	for {
		err := ask(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(200 * time.Millisecond):
		}
	}
}
