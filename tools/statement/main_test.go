// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// TestMain lets this program stand for the command.
func TestMain(m *testing.M) {
	if os.Getenv("STATEMENT_TEST_CALL") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// TestTheProgramEndsWellOnlyForWhatWasProved: a release starts it twice, to state what
// proved it and to compare that with what it is about to publish, and goes on after a 0.
func TestTheProgramEndsWellOnlyForWhatWasProved(t *testing.T) {
	gitHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"workflow_runs": []}`)
	}))
	defer gitHub.Close()
	dir := t.TempDir()
	write := func(name string, text []byte) {
		t.Helper()
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all := proofs(cell.All)
	for name, proof := range all {
		if proof.Program != "" {
			text := []byte("the program for " + proof.Program)
			write("dist/"+program+proof.Program, text)
			proof.Program = fmt.Sprintf("%x", sha256.Sum256(text))
			all[name] = proof
		}
	}
	for name, file := range left(t, all) {
		write("proofs/"+name, file.Data)
	}
	states := []string{"-proofs", "proofs", "-controller-platforms", "amd64 arm64", "-capsule-platforms", "arm64 amd64"}
	verifies := []string{"-verify", "release.json"}
	for _, step := range []struct {
		name   string
		before func()
		args   []string
		code   int
	}{
		{"what the run left", func() {}, states, 0},
		{"what it stated", func() {}, verifies, 0},
		{"one more file", func() { write("dist/runpool", nil) }, verifies, 1},
		{"neither of the two", func() {}, nil, 2},
	} {
		step.before()
		c := exec.CommandContext(t.Context(), os.Args[0], slices.Concat([]string{"-version", release.Version, "-commit", release.Commit,
			"-controller", controller, "-capsule", capsule, "-files", "dist"}, step.args)...)
		c.Dir = dir
		c.Env = append(os.Environ(), "STATEMENT_TEST_CALL=1", "GITHUB_API_URL="+gitHub.URL, "GITHUB_REPOSITORY=a/b", "GITHUB_TOKEN=t")
		c.Stderr = t.Output()
		text, err := c.Output()
		if code := c.ProcessState.ExitCode(); code != step.code || code != 0 && len(text) > 0 {
			t.Fatalf("%s: it ended with %d, %v, and wrote %s", step.name, code, err, text)
		}
		if len(text) > 0 {
			write("release.json", text)
		}
	}
}
