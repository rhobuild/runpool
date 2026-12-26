// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/trial"
)

// cell writes the result of a cell in which every line but one is good.
func cell(t *testing.T, name string, line *result.Line) string {
	t.Helper()
	folder := t.TempDir()
	file, err := result.Create(filepath.Join(folder, trial.ResultFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range result.All() {
		good := result.Line{Name: one.Name, Answer: result.Yes, Detail: "seen"}
		if one.Told {
			good.Answer = result.Told
		}
		if one.Name == name {
			if line == nil {
				continue
			}
			good = *line
		}
		err = errors.Join(err, file.Write(good))
	}
	if err := errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestTheCodeSaysHowACellEnded(t *testing.T) {
	for _, test := range []struct {
		name string
		from string
		code int
	}{
		{"all holds", cell(t, "", nil), holds},
		{"one does not hold", cell(t, result.Memory, &result.Line{Name: result.Memory, Answer: result.No, Detail: "it broke"}), fails},
		{"one is missing", cell(t, result.KillOnAlways, nil), notJudged},
		{"one had no control", cell(t, result.Witness, &result.Line{Name: result.Witness, Answer: result.Unjudged, Detail: "a silence"}), notJudged},
		{"nothing was written", t.TempDir(), notRun},
	} {
		t.Run(test.name, func(t *testing.T) {
			summary := filepath.Join(t.TempDir(), "summary")
			var out bytes.Buffer
			code := run(t.Context(), []string{"read", "-from", test.from, "-summary", summary}, &out, io.Discard)
			if code != test.code {
				t.Errorf("it ends with %d and not %d: %s", code, test.code, out.String())
			}
			if text, err := os.ReadFile(summary); code != notRun && (err != nil || string(text) != out.String()) {
				t.Errorf("the summary is %q, %v", text, err)
			}
		})
	}
}

// TestTheImageHoldsWhatTheControllerGives, and beside a job the program that ships.
func TestTheImageHoldsWhatTheControllerGives(t *testing.T) {
	list := exec.CommandContext(t.Context(), "go", append([]string{"list", "-f", "{{.Name}} {{.ImportPath}}"}, programs...)...)
	list.Dir = "../../../.."
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	built := make(map[string]string)
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "main "); ok {
			built[path.Base(name)] = name
		}
	}
	if got := built["runpool-helper"]; got != "github.com/rhobuild/runpool/v2/cmd/runpool-helper" {
		t.Errorf("a job gets the helper of %q", got)
	}
	recipe, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for line := range strings.Lines(string(recipe)) {
		names := strings.Fields(line)
		if len(names) < 3 || names[0] != "COPY" {
			continue
		}
		if to := names[len(names)-1]; to != "/" {
			held = append(held, to) // a folder, by its own path
			continue
		}
		for _, name := range names[1 : len(names)-1] {
			if built[name] == "" {
				t.Errorf("the image takes %s, and nobody builds it", name)
			}
			held = append(held, "/"+name)
		}
	}
	for _, want := range []string{"/runpool", controller.HelperPath, controller.GatewayPath, controller.StandInPath, controller.ToolsPath} {
		if !slices.Contains(held, want) {
			t.Errorf("the image has no %s: %q", want, held)
		}
	}
}

func TestNothingRunsHere(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	for _, arguments := range [][]string{
		nil, {"more"}, {"read"}, {"iptables"}, {"image", "-tools", "x"}, {"install", "more"}, {"install", "-more"},
		{"install"}, {"run", "-machine", "a", "-image", "b", "-output", "c"},
	} {
		var log bytes.Buffer
		if code := run(t.Context(), arguments, io.Discard, &log); code != notRun || strings.TrimSpace(log.String()) == "" {
			t.Errorf("%q ends with %d and says %q", arguments, code, log.String())
		}
	}
}
