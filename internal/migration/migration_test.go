// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// volume makes a folder with these files in it, which are empty.
func volume(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// inOrder asks that a text has each part, after the one before.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		_, after, found := strings.Cut(text, part)
		if !found {
			t.Fatalf("%q is not there, or is before its turn, in\n%s", part, text)
		}
		text = after
	}
}

// TestAllThatIsLeftIsToldAtOnce, with the steps that suit what the volume has.
func TestAllThatIsLeftIsToldAtOnce(t *testing.T) {
	// 1.x starts by a file, or by itself with an address. With neither, nothing says that it was here.
	const byFile, byItself, level = "RUNPOOL_CONFIG_FILE=/a", "RUNPOOL_GITHUB_URL=https://github.com/acme", "RUNPOOL_LOG_LEVEL=debug"
	out := func(clean ...string) []string { return Steps(false, clean...) }
	outOfBoth := func(clean ...string) []string { return Steps(true, clean...) }
	on := func(clean ...string) []string { return append(clean, goOn) }
	anew := func(clean ...string) []string { return append(clean, again) }
	for name, test := range map[string]struct {
		dir        string
		apiVersion string
		environ    []string
		steps      func(clean ...string) []string
	}{
		"a volume of 1.x":                  {volume(t, File), "", nil, out},
		"a volume and a file of 1.x":       {volume(t, File), APIVersion, []string{byFile, level}, out},
		"a file of 1.x and a new volume":   {volume(t), APIVersion, nil, out},
		"a volume of both":                 {volume(t, File, current), "", []string{level}, outOfBoth},
		"a file of 1.x and a volume of 2":  {volume(t, current), APIVersion, []string{byFile}, on},
		"variables alone":                  {volume(t), "", []string{level}, anew},
		"1.x by itself, and a new volume":  {volume(t), "", []string{byItself}, out},
		"1.x by itself, and a volume of 2": {volume(t, current), "", []string{byItself}, anew},
	} {
		t.Run(name, func(t *testing.T) {
			err := Left(test.apiVersion, test.dir, test.environ)
			left, is := errors.AsType[*Refusal](err)
			if !is {
				t.Fatalf("it is not refused as one of 1.x: %v", err)
			}
			if want := test.steps(takeAway(still(test.environ, variables(test.dir)))...); !slices.Equal(left.Steps, want) {
				t.Errorf("it gives the steps\n%s", strings.Join(left.Steps, "\n"))
			}
			for i, step := range left.Steps {
				inOrder(t, err.Error(), fmt.Sprintf("\n%d. %s", i+1, step))
			}
		})
	}
	for name, dir := range map[string]string{"no folder": filepath.Join(t.TempDir(), "none"), "a volume of 2": volume(t, current, "runpool.lock")} {
		if err := errors.Join(Volume(dir), Left("runpool.rhobuild.com/v2", dir, []string{"PATH=/bin"})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestNoStepLosesAState, nor a job that runs: the history is saved before it is purged, and the state
// of version 2 stays. The variables leave once nothing of 1.x runs, which reads them, and before
// version 2 does. The new configuration goes to a file of its own, since the shell empties the one it
// writes before that is read, and with no terminal, which would mix into it what is told beside it.
func TestNoStepLosesAState(t *testing.T) {
	const stop, runs, save, uninstall = "docker compose stop controller", "role=capsule", "tar -czf - -C /state . > runpool-1.x.tgz", "uninstall --confirm=ID"
	const clean = "the variables leave"
	inOrder(t, strings.Join(Steps(false, clean), "\n"), stop, runs, save, uninstall, "docker volume rm VOLUME", clean, "run --rm -T runpool migrate > config-2.yaml", "docker compose up -d")
	beside := strings.Join(Steps(true, clean), "\n")
	inOrder(t, beside, stop, runs, save, uninstall, "rm -f /state/runpool.db", clean, "docker compose up -d")
	if strings.Contains(beside, "docker volume rm") || strings.Contains(beside, current) {
		t.Errorf("the state of version 2 is told to go:\n%s", beside)
	}
}

// TestAVariableIsKnownByItsNameAlone, which on Windows may come in other capitals. Its value may be a
// token, and is not told.
func TestAVariableIsKnownByItsNameAlone(t *testing.T) {
	err := Left("", t.TempDir(), []string{"RUNPOOL_LOG_LEVEL=", "Runpool_GitHub_Token=a-made-up-token", "RUNPOOL_LOG_LEVEL=debug"})
	if err == nil || strings.Contains(err.Error(), "made-up") || strings.Count(err.Error(), "RUNPOOL_LOG_LEVEL") != 1 {
		t.Fatalf("it says\n%v", err)
	}
	inOrder(t, err.Error(), "has 2 of the variables", "Runpool_GitHub_Token\n           credentials[].githubTokenFile", "RUNPOOL_LOG_LEVEL\n           log.level")
	if err := Left("", t.TempDir(), []string{"RUNPOOL_IMAGE=a", "A=RUNPOOL_TIER=a", "RUNPOOL_TIERS=a", ""}); err != nil {
		t.Errorf("none is of 1.x, and it says\n%v", err)
	}
}

// TestAVolumeThatNobodyCanLookAtIsNoNewOne, and what else was found is told beside its error, with
// nothing that rests on what may be in it. No system has a name with a zero in it.
func TestAVolumeThatNobodyCanLookAtIsNoNewOne(t *testing.T) {
	closed := filepath.Join(t.TempDir(), "a\x00b")
	if err := Volume(closed); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it gives %v", err)
	}
	err := Left(APIVersion, closed, nil)
	if left, is := errors.AsType[*Refusal](err); !is || !slices.Equal(left.Steps, []string{look}) ||
		!strings.HasPrefix(err.Error(), "look for the state of Runpool 1.x: ") || strings.Contains(err.Error(), "holds") {
		t.Errorf("it says\n%v", err)
	}
}
