// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// CredentialName is the variable that GitHub's runner reads its credential
// of one run from, and takes out of its own environment.
const CredentialName = "ACTIONS_RUNNER_INPUT_JITCONFIG"

// maxCredential is how long the line of the credential may be.
const maxCredential = 64 << 10

// versionTime is how long the runner has to say its version.
const versionTime = 30 * time.Second

// credential waits for one whole line of input. The line is never written
// anywhere but in the environment of the runner.
func credential(ctx context.Context, in io.Reader) (string, error) {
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
		return "", ctx.Err()
	case a := <-came:
		if a.err != nil {
			return "", fmt.Errorf("no whole line of input came: %w", a.err)
		}
		if a.line == "" {
			return "", errors.New("the line of input is empty")
		}
		return a.line, nil
	}
}

// versionLine is a version alone on its line.
var versionLine = regexp.MustCompile(`(?m)^(\d+\.\d+\.\d+)\r?$`)

// version asks the runner of the image for its version, as its user. It is
// given two variables and no more: GitHub's image sets one that makes the
// runner write its whole log on standard output.
func version(ctx context.Context, o order.Order, id identity) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTime)
	defer cancel()
	out, err := versionCommand(ctx, o, id).Output()
	if err != nil {
		return "", fmt.Errorf("the version of the runner: %w", err)
	}
	return readVersion(out)
}

func versionCommand(ctx context.Context, o order.Order, id identity) *exec.Cmd {
	command := exec.CommandContext(ctx, o.Listener, "--version")
	command.Dir = o.Folder
	command.Env = []string{"PATH=" + variable(o.Variables, "PATH"), "HOME=" + id.home}
	become(command, id)
	return command
}

func readVersion(out []byte) (string, error) {
	found := versionLine.FindSubmatch(out)
	if found == nil {
		return "", fmt.Errorf("the runner says no version: %q", bytes.TrimSpace(out[:min(len(out), 200)]))
	}
	return string(found[1]), nil
}

// runner is the command that takes the credential. What it writes goes to
// the log and never among the words of the helper.
func (c Capsule) runner(o order.Order, id identity, secret string) *exec.Cmd {
	command := exec.Command(o.Runner[0], o.Runner[1:]...) //nolint:noctx // it is asked to end by a signal, and a context would kill it
	command.Dir = o.Folder
	command.Env = append(append([]string(nil), o.Variables...),
		"HOME="+id.home, "USER="+id.name, "LOGNAME="+id.name, CredentialName+"="+secret)
	command.Stdout, command.Stderr = c.Log, c.Log
	become(command, id)
	return command
}
