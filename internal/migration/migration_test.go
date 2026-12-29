// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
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
	uninstall := func(cleanup ...string) []string { return uninstallSteps(false, cleanup...) }
	uninstallBeside := func(cleanup ...string) []string { return uninstallSteps(true, cleanup...) }
	resume := func(cleanup ...string) []string { return append(cleanup, stepResume) }
	recreate := func(cleanup ...string) []string { return append(cleanup, stepRecreate) }
	for name, test := range map[string]struct {
		dir        string
		apiVersion string
		environ    []string
		steps      func(cleanup ...string) []string
	}{
		// The name as 1.x writes it, and not the constant: with another one this version would start beside it.
		"a volume of 1.x":                  {volume(t, "runpool.db"), "", nil, uninstall},
		"a volume and a file of 1.x":       {volume(t, StateFileV1), APIVersionV1, []string{byFile, level}, uninstall},
		"a file of 1.x and a new volume":   {volume(t), APIVersionV1, nil, uninstall},
		"a volume of both":                 {volume(t, StateFileV1, stateFile), "", []string{level}, uninstallBeside},
		"a file of 1.x and a volume of 2":  {volume(t, stateFile), APIVersionV1, []string{byFile}, resume},
		"variables alone":                  {volume(t), "", []string{level}, recreate},
		"1.x by itself, and a new volume":  {volume(t), "", []string{byItself}, uninstall},
		"1.x by itself, and a volume of 2": {volume(t, stateFile), "", []string{byItself}, recreate},
	} {
		t.Run(name, func(t *testing.T) {
			err := Check(test.apiVersion, test.dir, test.environ)
			required, is := errors.AsType[*RequiredError](err)
			if !is {
				t.Fatalf("it is not refused as one of 1.x: %v", err)
			}
			if want := test.steps(stepRemoveEnvVars(findEnvVars(test.environ, envVarsV1(test.dir)))...); !slices.Equal(required.Steps, want) {
				t.Errorf("it gives the steps\n%s", strings.Join(required.Steps, "\n"))
			}
			for i, step := range required.Steps {
				inOrder(t, err.Error(), fmt.Sprintf("\n%d. %s", i+1, step))
			}
		})
	}
	for name, dir := range map[string]string{"no folder": filepath.Join(t.TempDir(), "none"), "a volume of 2": volume(t, stateFile, "runpool.lock")} {
		if err := errors.Join(CheckVolume(dir), Check("runpool.rhobuild.com/v2", dir, []string{"PATH=/bin"})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestNoStepLosesAState, nor a job that runs: the history is saved before it is purged, and the state
// of version 2 stays. The variables leave once nothing of 1.x runs, which reads them, and before
// version 2 does. The new configuration goes to a file of its own, since the shell empties the one it
// writes before that is read, and with no terminal, which would mix into it what is told beside it. Before the
// first command with the new compose.yaml come the paths of the files that 1.x had, or Docker refuses it.
func TestNoStepLosesAState(t *testing.T) {
	const stop, runs, save, uninstall = "docker compose stop controller", "role=capsule", "tar -czf - -C /state . > runpool-1.x.tgz", "uninstall --confirm=ID"
	const cleanup = "the variables leave"
	inOrder(t, strings.Join(uninstallSteps(false, cleanup), "\n"), stop, runs, save, uninstall, "docker volume rm VOLUME", cleanup,
		"RUNPOOL_CONFIG_PATH=../files/runpool/config.yaml", "RUNPOOL_CREDENTIALS_PATH=../files/runpool/credentials",
		"run --rm -T runpool migrate > config-2.yaml", "run --rm runpool doctor --config-only", "docker compose up -d")
	beside := strings.Join(uninstallSteps(true, cleanup), "\n")
	inOrder(t, beside, stop, runs, save, uninstall, "rm -f /state/runpool.db", cleanup, "docker compose up -d")
	if strings.Contains(beside, "docker volume rm") || strings.Contains(beside, stateFile) {
		t.Errorf("the state of version 2 is told to go:\n%s", beside)
	}
}

// TestNoStepWritesOverAFile types each command that writes one, three times in a folder. The first try fails,
// and leaves an empty file. The last time the volume may be gone, or the file may hold what somebody
// corrected in it.
func TestNoStepWritesOverAFile(t *testing.T) {
	t.Chdir(t.TempDir())
	typed := 0
	for line := range strings.Lines(strings.Join(uninstallSteps(false), "\n")) {
		command, name, writes := strings.Cut(strings.TrimRight(line, ")\n"), " > ")
		if !writes || !strings.Contains(command, "docker ") {
			continue
		}
		typed++
		for _, docker := range []string{"false", "echo first", "echo second"} {
			err := exec.Command("sh", "-c", "docker() { "+docker+"; }; "+line).Run()
			if (err == nil) != (docker == "echo first") {
				t.Errorf("with %q it ends with %v:\n%s", docker, err, line)
			}
			if docker == "false" && name == "runpool-1.x.tgz" { // Its step says to delete what a failed try left.
				os.Remove(name)
			}
		}
		if got, err := os.ReadFile(name); err != nil || string(got) != "first\n" {
			t.Errorf("%s holds %q, %v after\n%s", name, got, err, line)
		}
	}
	if typed != 2 {
		t.Errorf("%d commands write a file", typed)
	}
}

// TestAVariableIsKnownByItsNameAlone, which on Windows may come in other capitals. Its value may be a
// token, and is not told.
func TestAVariableIsKnownByItsNameAlone(t *testing.T) {
	err := Check("", t.TempDir(), []string{"RUNPOOL_LOG_LEVEL=", "Runpool_GitHub_Token=a-made-up-token", "RUNPOOL_LOG_LEVEL=debug"})
	if err == nil || strings.Contains(err.Error(), "made-up") || strings.Count(err.Error(), "RUNPOOL_LOG_LEVEL") != 1 {
		t.Fatalf("it says\n%v", err)
	}
	inOrder(t, err.Error(), "has 2 of the variables", "Runpool_GitHub_Token\n           credentials[].githubTokenFile", "RUNPOOL_LOG_LEVEL\n           log.level")
	if err := Check("", t.TempDir(), []string{"RUNPOOL_IMAGE=a", "A=RUNPOOL_TIER=a", "RUNPOOL_TIERS=a", ""}); err != nil {
		t.Errorf("none is of 1.x, and it says\n%v", err)
	}
}

// TestAVolumeThatNobodyCanLookAtIsNoNewOne, and what else was found is told beside its error, with
// nothing that rests on what may be in it. No system has a name with a zero in it.
func TestAVolumeThatNobodyCanLookAtIsNoNewOne(t *testing.T) {
	closed := filepath.Join(t.TempDir(), "a\x00b")
	if err := CheckVolume(closed); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it gives %v", err)
	}
	err := Check(APIVersionV1, closed, nil)
	if required, is := errors.AsType[*RequiredError](err); !is || !slices.Equal(required.Steps, []string{stepFixAccess}) ||
		!strings.HasPrefix(err.Error(), "look for the state of Runpool 1.x: ") || strings.Contains(err.Error(), "holds") {
		t.Errorf("it says\n%v", err)
	}
}
