// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/doctor"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestEachCommandLeavesAVolumeOf1xAsItWas, and the configuration of 1.x too: whoever started this version too
// early goes back with all that he had. None says yes beside such a volume but migrate, which looks at the file
// alone, and here has nothing to translate. A new command is tried by its name alone until its other words are here.
func TestEachCommandLeavesAVolumeOf1xAsItWas(t *testing.T) {
	old, err := os.ReadFile("../migration/translate/v1/testdata/v1.3.0/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	right, _ := withToken(t, asked, 0o600) // so the volume alone keeps doctor from a yes
	more := map[string][]string{
		"doctor":    {"--config-only"},
		"status":    {"--alive", "--check", "--json"},
		"uninstall": {"--confirm=b7f3c1d2 --scale-sets=keep", "--confirm=b7f3c1d2 --scale-sets=delete"},
	}
	for name, left := range map[string]struct {
		configuration string
		volume        map[string]string
	}{
		"its state":         {right, map[string]string{"runpool.db": "what 1.x wrote", "runpool.db-wal": "the last of it", "runpool.lock": "1\n"}},
		"an empty state":    {right, map[string]string{"runpool.db": ""}},
		"its configuration": {string(old), nil},
	} {
		for _, command := range silent().commands() {
			for _, words := range append([]string{""}, more[command.Name()]...) {
				t.Run(name+"/"+command.Name()+" "+words, func(t *testing.T) {
					folder, path := t.TempDir(), written(t, left.configuration)
					for file, text := range left.volume {
						if err := os.WriteFile(filepath.Join(folder, file), []byte(text), 0o640); err != nil {
							t.Fatal(err)
						}
					}
					volume, configuration := contents(t, folder), contents(t, filepath.Dir(path))
					c := silent()
					code := c.run(t.Context(), append([]string{command.Name(), "--config", path}, strings.Fields(words)...), c.beside(t, folder)...)
					if code == mistyped || left.volume != nil && code != failed {
						t.Errorf("it ends with %d", code)
					}
					if now := contents(t, folder); !maps.Equal(now, volume) {
						t.Errorf("the volume has %q; it had %q", now, volume)
					}
					if !maps.Equal(contents(t, filepath.Dir(path)), configuration) {
						t.Error("the configuration is another one")
					}
				})
			}
		}
	}
}

// beside gives the commands of a machine with its state in this folder, which they open as they do on a real
// one. Its engine has nothing, and GitHub takes no credential.
func (c Command) beside(t *testing.T, folder string) []*cobra.Command {
	read := func(ctx context.Context) (*state.Store, error) { return state.OpenReadOnly(ctx, folder) }
	serves := on(t, func(context.Context) error { t.Error("serve asks the engine"); return nil }, func(<-chan struct{}, controller.Parts) error {
		store, err := state.Open(t.Context(), folder)
		if err != nil {
			return err
		}
		return store.Close()
	})
	serves.folder = folder
	return []*cobra.Command{
		c.serve(serves),
		c.doctor(doctor.Machine{Folder: folder, From: func(_ context.Context, f *config.File, _ string, log *slog.Logger) (controller.Parts, error) {
			return controller.Parts{File: f, Log: log, Via: new(refusing), Read: read, Disks: func(context.Context) ([]disk.Space, error) { return nil, nil }}, errors.New("no engine")
		}}),
		c.status(looked{folder, machineOf("")}),
		c.uninstall(installed{folder, func(context.Context) (engine.Engine, error) { return enginetest.New(t, enginetest.Machine()), nil }, alone, sweeps, new(refusing)}),
		c.migrate(),
	}
}

// contents gives the mode of all that is in a folder, by its name, and the bytes of each file.
func contents(t *testing.T, folder string) map[string]string {
	t.Helper()
	all, in := map[string]string{}, os.DirFS(folder)
	if err := fs.WalkDir(in, ".", func(name string, one fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		is, err := one.Info()
		if err != nil {
			return err
		}
		all[name] = is.Mode().String()
		if one.IsDir() {
			return nil
		}
		text, err := fs.ReadFile(in, name)
		all[name] += " " + string(text)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return all
}
