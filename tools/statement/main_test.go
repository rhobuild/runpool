// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// asProgram makes this test binary the program itself.
const asProgram = "STATEMENT_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// A release starts the program twice: to state what proved it, and to compare that with
// what it is about to publish. Only a tag does the second, and it goes on after a 0.
func TestTheProgramEndsWellOnlyForWhatWasProved(t *testing.T) {
	gitHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"workflow_runs": []}`)
	}))
	defer gitHub.Close()
	itself, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		name = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name := range published {
		write("dist/"+name, name)
	}
	real, err := sums(os.DirFS(filepath.Join(dir, "dist")))
	if err != nil {
		t.Fatal(err)
	}
	for name, proof := range left(t, "", nil) {
		text := string(proof.Data)
		for file, sum := range published {
			text = strings.ReplaceAll(text, `"`+sum+`"`, `"`+real[file]+`"`)
		}
		write("proofs/"+name, text)
	}
	states := func(capsule string) []string {
		return []string{"-proofs", "proofs", "-controller-platforms", "amd64 arm64", "-capsule-platforms", capsule}
	}
	verifies := []string{"-verify", "release.json"}
	for _, step := range []struct {
		name string
		args []string
		more string // a file that appears before it
		code int
		says string
	}{
		{name: "a capsule for one machine less", args: states("amd64"), code: 1, says: "statement: the image of the capsule is for [amd64], and"},
		{name: "what the run left", args: states("arm64 amd64")},
		{name: "what it stated", args: verifies},
		{name: "one more file", args: verifies, more: "dist/runpool", code: 1, says: "statement: the statement has the files "},
		{name: "neither of the two", code: 2, says: "Usage"},
	} {
		if step.more != "" {
			write(step.more, "")
		}
		c := exec.CommandContext(t.Context(), itself, slices.Concat([]string{"-version", release.Version, "-commit", release.Commit,
			"-controller", release.Controller, "-capsule", release.Capsule, "-files", "dist"}, step.args)...)
		c.Dir = dir
		c.Env = append(os.Environ(), asProgram+"=1", "GITHUB_API_URL="+gitHub.URL, "GITHUB_REPOSITORY=a/b", "GITHUB_TOKEN=t")
		var said strings.Builder
		c.Stderr = &said
		text, err := c.Output()
		if code := c.ProcessState.ExitCode(); code != step.code || !strings.HasPrefix(said.String(), step.says) || code != 0 && len(text) > 0 {
			t.Fatalf("%s: it ended with %d, %v, and said %s%s", step.name, code, err, said.String(), text)
		}
		if step.code == 0 && len(text) > 0 {
			write("release.json", string(text))
		}
	}
}
