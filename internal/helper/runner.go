// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// CredentialName is the variable that GitHub's runner reads its credential of one
// run from.
const CredentialName = "ACTIONS_RUNNER_INPUT_JITCONFIG"

// maxCredential is how long the line of the credential may be. Linux takes at most
// 128 KiB in one variable.
const maxCredential = 64 << 10

// had is why a wait ends when no one told it to.
func had(limit time.Duration) error { return fmt.Errorf("it had %v", limit) }

// credential waits for the one line of input that has it. The wait ends by its
// time, by a stop, or by the fall of Docker, since a job counts on it. No error
// has anything of the line.
func credential(ctx context.Context, in io.Reader, patience time.Duration, fell <-chan struct{}) (string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, patience, had(patience))
	defer cancel()
	type answer struct {
		line string
		err  error
	}
	came := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(in, maxCredential)).ReadString('\n')
		came <- answer{strings.TrimSpace(line), err}
	}()
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("no credential came: %w", context.Cause(ctx))
	case <-fell:
		return "", errors.New("no credential came before Docker ended")
	case a := <-came:
		if a.err != nil {
			return "", fmt.Errorf("the credential is no whole line of %d bytes at most: %w", maxCredential, a.err)
		}
		if a.line == "" {
			return "", errors.New("the line of the credential is empty")
		}
		return a.line, nil
	}
}

// environment is what the runner is given but for its credential. The variables of
// the profile and of the image hold. Docker adds a PATH and a HOME to an image that has
// none, and many programs ask for the other two.
func environment(o protocol.Order, id identity) []string {
	all := o.AllVariables()
	or := func(name, value string) string { return name + "=" + cmp.Or(variable(all, name), value) }
	return slices.Concat(all, []string{
		"PATH=" + imagePath(all), "HOME=" + homeOf(o, id), or("USER", id.name), or("LOGNAME", id.name),
	})
}

// versionCommand asks the runner of the image for its version as it will work, by
// its user and with its variables: with one of them less it may not even start.
// The one that is cleared makes it write its log among its answers.
func versionCommand(ctx context.Context, o protocol.Order, id identity, said io.Writer) *exec.Cmd {
	command := asRunner(ctx, o, id, said, o.Listener, "--version")
	command.Env = append(command.Env, "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=")
	return command
}

// asRunner is a command that has what the runner has: its user, its variables and its folder.
func asRunner(ctx context.Context, o protocol.Order, id identity, said io.Writer, program string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, program, arguments...)
	command.Dir, command.Env = o.Folder, environment(o, id)
	command.Stdout, command.Stderr = said, said
	// A program that it left may hold the pipe, and the answer is there already.
	command.WaitDelay = time.Second
	become(command, id)
	return command
}

// ask runs what says a version, and reads it. What is said in its place goes in
// the error, since it names what the image lacks.
func ask(ctx context.Context, limit time.Duration, run func(ctx context.Context, said io.Writer) error) (string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, limit, had(limit))
	defer cancel()
	var said last // Its version comes after its log.
	err := run(ctx, &said)
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		if version := readVersion(said.text); version != "" {
			return version, nil
		}
		err = errors.New("it says none")
	}
	return "", fmt.Errorf("the version of the runner: %w: %q", err, strings.Join(strings.Fields(string(said.text)), " "))
}

// versionLine is a version alone on its line.
var versionLine = regexp.MustCompile(`(?m)^(\d+\.\d+\.\d+)\r?$`)

func readVersion(text []byte) string {
	if found := versionLine.FindSubmatch(text); found != nil {
		return string(found[1])
	}
	return ""
}

// runner is the command that takes the credential and does the job. What it writes
// goes to the log, and is never among the words of the helper.
func runner(o protocol.Order, id identity, secret string, log io.Writer) *exec.Cmd {
	command := exec.Command(o.Runner[0], o.Runner[1:]...) //nolint:noctx // it is asked to end by a signal, and a context would kill it
	command.Dir = o.Folder
	// Without the first one, run.sh ends at a stop and leaves the runner behind.
	// Without the second, it refuses to work when the user of the image is root.
	command.Env = append(environment(o, id), "RUNNER_MANUALLY_TRAP_SIG=1", "RUNNER_ALLOW_RUNASROOT=1", CredentialName+"="+secret)
	command.Stdout, command.Stderr = log, log
	become(command, id)
	return command
}
