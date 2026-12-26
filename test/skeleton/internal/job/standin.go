// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// EvidenceFile is the file of the lines that a job leaves in its lane.
const EvidenceFile = "evidence.jsonl"

// Run is the part of the listener: it takes the credential out of the
// environment, starts a worker with what is in it, and ends with its code.
func Run(ctx context.Context, log io.Writer) (int, error) {
	word := os.Getenv(helper.CredentialName)
	if word == "" {
		return 1, fmt.Errorf("the environment has no %s", helper.CredentialName)
	}
	if err := os.Unsetenv(helper.CredentialName); err != nil {
		return 1, err
	}
	plan, err := ReadCredential(word)
	if err != nil {
		return 1, err
	}
	if plan.Do == Steps {
		seen, err := hidden("/proc", word)
		if err := keep(result.Of(result.Secret, seen, err)); err != nil {
			return 1, err
		}
	}
	program, err := os.Executable()
	if err != nil {
		return 1, err
	}
	folder, err := os.MkdirTemp("", "stand-in-")
	if err != nil {
		return 1, err
	}
	// A process is known by the name that it was started by.
	named := filepath.Join(folder, helper.WorkerName)
	if err := os.Symlink(program, named); err != nil {
		return 1, err
	}
	worker := exec.CommandContext(ctx, named, "work")
	worker.Stdin = strings.NewReader(word)
	worker.Stdout, worker.Stderr = log, log
	err = worker.Run()
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		return ended.ExitCode(), nil
	}
	return 0, err
}

// Work is the part of the worker: it does what the plan says and ends with
// the code that the plan names.
func Work(ctx context.Context, in io.Reader, log io.Writer) (int, error) {
	word, err := io.ReadAll(in)
	if err != nil {
		return 1, err
	}
	plan, err := ReadCredential(string(word))
	if err != nil {
		return 1, err
	}
	b, err := newBench(log)
	if err != nil {
		return 1, err
	}
	switch plan.Do {
	case Steps:
		err = b.steps(ctx, plan)
	case Again:
		err = b.answer(ctx, step{result.CacheKept, func(context.Context) (string, error) { return kept(Folder) }})
	case Hold:
		err = b.hold(ctx, plan.Seconds)
	default:
		err = fmt.Errorf("the plan says %q, which is nothing that is known", plan.Do)
	}
	if err != nil {
		return 1, err
	}
	return plan.Exit, nil
}

// hidden looks for a secret in the command line of every process.
func hidden(proc, secret string) (string, error) {
	lines, err := filepath.Glob(filepath.Join(proc, "[0-9]*", "cmdline"))
	if err != nil {
		return "", err
	}
	read := 0
	for _, path := range lines {
		text, err := os.ReadFile(path)
		if err != nil {
			continue // It ended while it was looked for.
		}
		read++
		if strings.Contains(string(text), secret) {
			return "", fmt.Errorf("the credential is in %s", path)
		}
	}
	if read == 0 {
		return "", fmt.Errorf("no command line was read: %w", result.ErrNoControl)
	}
	return fmt.Sprintf("it came in the environment, and is in none of %d command lines", read), nil
}

// keep adds one line to the evidence.
func keep(line result.Line) error {
	file, err := result.Create(filepath.Join(Folder, EvidenceFile))
	if err != nil {
		return err
	}
	return errors.Join(file.Write(line), file.Close())
}
