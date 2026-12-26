// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package tree

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// startOf gives the commit that a change starts from. GitHub judges a commit
// that joins the change to main, in a pull request, in the merge queue and on
// main alike, and its first parent is what it lands on. A computer has the
// branch itself, with any number of commits since it left main.
func startOf(dir string, onGitHub bool) (string, error) {
	if onGitHub {
		return ask(dir, "rev-parse", "--verify", "HEAD^1^{commit}")
	}
	return ask(dir, "merge-base", "HEAD", "origin/main")
}

// fileAt gives a file as a commit has it, or nothing when it has none.
func fileAt(dir, commit, name string) ([]byte, error) {
	found, err := ask(dir, "ls-tree", "--name-only", commit, "--", name)
	if err != nil || found == "" {
		return nil, err
	}
	body, err := ask(dir, "cat-file", "blob", commit+":"+name)
	return []byte(body), err
}

func ask(dir string, args ...string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = dir
	out, err := command.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("git %s: %w: %s", args[0], err, exit.Stderr)
	}
	return strings.TrimSpace(string(out)), err
}

// git runs git in a repository of the test, with none of the settings of
// whoever runs it.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes a file of a repository, and gives the commit.
func commit(t *testing.T, dir, name, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", name)
	git(t, dir, "commit", "--quiet", "--message", text)
	return git(t, dir, "rev-parse", "HEAD")
}
