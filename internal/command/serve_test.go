// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/migration"
)

const asked = `apiVersion: runpool.rhobuild.com/v2
isolation: none
reserve: {cpu: 1, memory: 2GiB, freeDisk: 20GiB}
profiles:
  - {name: runpool-standard, cpu: 1.5, memory: 6GiB, jobTimeout: 6h, files: {/etc/hosts.d/one: one}}
targets:
  - {urls: [https://github.com/acme/app], credential: github, profiles: [runpool-standard]}
credentials:
  - {name: github, githubTokenFile: /run/token}
`

// written puts a configuration in a folder with the file that its jobs get, and gives its path.
func written(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.yaml")
	files := filepath.Join(filepath.Dir(path), "files")
	if err := errors.Join(os.WriteFile(path, []byte(text), 0o600), os.Mkdir(files, 0o700), os.WriteFile(filepath.Join(files, "one"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	return path
}

// on is a controller that begins and runs as it is told, on a state that nobody has yet.
func on(t *testing.T, begins func(ctx context.Context) error, runs func(stop <-chan struct{}, p controller.Parts) error) served {
	return served{t.TempDir(), func(ctx context.Context, f *config.File, _ string, log *slog.Logger) (controller.Parts, error) {
		return controller.Parts{File: f, Log: log}, begins(ctx)
	}, func(_ context.Context, stop <-chan struct{}, p controller.Parts) error { return runs(stop, p) }}
}

func begins(context.Context) error { return nil }

func silent() Command { return Command{Out: io.Discard, Err: io.Discard} }

// TestTheExitCodeOfEachEnd that is a fault comes with a word on it, which repeats none that was typed.
func TestTheExitCodeOfEachEnd(t *testing.T) {
	const secret = "a-made-up-token"
	path, no := written(t, asked), errors.New("no")
	for name, tc := range map[string]struct {
		words     []string
		from, run error
		code      int
	}{
		"it has ended":               {words: []string{"--config", path}},
		"it was asked what it is":    {words: []string{"--help"}, run: no},
		"the engine does not answer": {words: []string{"--config", path}, from: no, code: 1},
		"it cannot go on":            {words: []string{"--config=" + path}, run: no, code: 1},
		"there is no such file":      {words: []string{"--config", path + ".old"}, code: 1},
		"an option that is empty":    {words: []string{"--config="}, code: 2},
		"an unknown option":          {words: []string{"--config", path, "--token=" + secret}, code: 2},
		"an option after one dash":   {words: []string{"--config", path, "-token=" + secret}, code: 2},
		"a word too many":            {words: []string{"--config", path, secret}, code: 2},
	} {
		t.Run(name, func(t *testing.T) {
			with := on(t, func(context.Context) error { return tc.from }, func(_ <-chan struct{}, p controller.Parts) error {
				if len(p.Files) != 1 || p.Files[0].Err != nil || len(p.Files[0].Contents) != 1 {
					t.Errorf("the files of the profile are %+v", p.Files)
				}
				return tc.run
			})
			var told bytes.Buffer
			c := Command{Out: io.Discard, Err: &told}
			code := c.run(t.Context(), append([]string{"serve"}, tc.words...), c.serve(with))
			if why := strings.Contains(told.String(), "runpool: "); code != tc.code || why != (code != 0) || strings.Contains(told.String(), secret) {
				t.Errorf("it ends with %d; want %d. It says\n%s", code, tc.code, &told)
			}
		})
	}
}

// TestAWrongFileOpensNothing, nor does what version 1 left: the operator can go back to it.
func TestAWrongFileOpensNothing(t *testing.T) {
	for name, tc := range map[string]struct{ text, left, environ string }{
		"a wrong field":           {text: asked + "logs: {}\n"},
		"the state of version 1":  {text: asked, left: migration.StateFileV1},
		"a variable of version 1": {text: asked, environ: "RUNPOOL_TIER=standard"},
	} {
		t.Run(name, func(t *testing.T) {
			with := on(t, func(context.Context) error { t.Error("the engine was asked"); return nil }, func(<-chan struct{}, controller.Parts) error { return nil })
			if tc.left != "" {
				if err := os.WriteFile(filepath.Join(with.folder, tc.left), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c := silent()
			c.Environ = []string{tc.environ}
			code := c.run(t.Context(), []string{"serve", "--config", written(t, tc.text)}, c.serve(with))
			if has, err := fs.Glob(os.DirFS(with.folder), "*"); err != nil || code != 1 || strings.Join(has, " ") != tc.left {
				t.Errorf("it ends with %d, and the folder of the state has %q, %v; want %q", code, has, err, tc.left)
			}
		})
	}
}

// TestTheLogIsAsTheFileAsks. It has the start, the warning of a label, what the controller tells and why
// it ended, and that is on standard error at every level.
func TestTheLogIsAsTheFileAsks(t *testing.T) {
	text := strings.Replace(asked, "jobTimeout: 6h", "jobTimeout: 6h, labels: [self-hosted]", 1)
	with := on(t, begins, func(_ <-chan struct{}, p controller.Parts) error {
		for _, tell := range []func(string, ...any){p.Log.Debug, p.Log.Info, p.Log.Warn, p.Log.Error} {
			tell("a line")
		}
		return errors.New("no")
	})
	for level, lines := range map[string]int{"debug": 8, "info": 7, "warn": 5, "error": 3} {
		for _, format := range []string{"json", "text"} {
			var out bytes.Buffer
			c, path := Command{Err: &out}, written(t, text+"log: {level: "+level+", format: "+format+"}\n")
			code := c.run(t.Context(), []string{"serve", "--config", path}, c.serve(with))
			if n := bytes.Count(out.Bytes(), []byte("\n")); code != 1 || n != lines || (out.Bytes()[0] == '{') != (format == "json") {
				t.Errorf("a log of the level %s in the form %s has\n%s", level, format, &out)
			}
		}
	}
}
