// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const madeUp = "a-made-up-token"

// TestAnOldVariableStopsTheStart, each with what takes its place, whatever its value is.
func TestAnOldVariableStopsTheStart(t *testing.T) {
	dir := t.TempDir()
	for name, now := range map[string]string{
		"RUNPOOL_CONFIG_FILE":                 "nothing: the configuration is /etc/runpool/config.yaml, or the file that --config names",
		"RUNPOOL_STATE_DIR":                   "nothing: version 2 has its state in " + dir + ", and that of 1.x is in the folder that this variable names",
		"RUNPOOL_GITHUB_URL":                  "targets[].urls",
		"RUNPOOL_GITHUB_TOKEN":                "credentials[].githubTokenFile, which names a file with the token in it",
		"RUNPOOL_GITHUB_TOKEN_FILE":           "credentials[].githubTokenFile",
		"RUNPOOL_CREDENTIAL_FILE_PERMISSIONS": "nothing for a file that its owner alone may read, and credentials[].unsafeFilePermissions for any other",
		"RUNPOOL_GITHUB_RUNNER_GROUP":         "targets[].runnerGroup",
		"RUNPOOL_HOST_TOPOLOGY":               "nothing: the reserve",
		"RUNPOOL_HOST_RESERVE_CPU":            "reserve.cpu",
		"RUNPOOL_HOST_RESERVE_MEMORY":         "reserve.memory",
		"RUNPOOL_HOST_RESERVE_SWAP":           "reserve.swap",
		"RUNPOOL_HOST_RESERVE_FREE_DISK":      "reserve.freeDisk",
		"RUNPOOL_TIER":                        "profiles[].name, which is the whole word that a job asks for: runpool-standard for the tier standard",
		"RUNPOOL_PARALLELISM":                 "nothing: as many jobs",
		"RUNPOOL_LOG_LEVEL":                   "log.level",
		"RUNPOOL_NETWORK_PROFILE":             "nothing for public-internet-only, and network.unsafePrivateNetworks for unsafe-open-egress",
		"RUNPOOL_CAPSULE_IMAGE":               "nothing: the image of Runpool",
	} {
		t.Run(name, func(t *testing.T) {
			for _, value := range []string{madeUp, "", madeUp + "=" + madeUp} {
				r := refused(t, Left("runpool.rhobuild.com/v2", dir, []string{"PATH=/bin", name + "=" + value}))
				inOrder(t, r.Error(), "To go on, do these steps", "       "+name+"\n           "+now, "docker compose up -d")
				if strings.Contains(r.Error(), madeUp) {
					t.Errorf("with the value %q it says\n%v", value, r)
				}
			}
		})
	}
}

// TestAVariableIsKnownByItsNameAlone, which on Windows may come in other capitals.
func TestAVariableIsKnownByItsNameAlone(t *testing.T) {
	r := refused(t, Left("", t.TempDir(), []string{"Runpool_Tier=" + madeUp, "RUNPOOL_TIER=b", "RUNPOOL_TIER=c"}))
	inOrder(t, r.Error(), "has 2 of the variables", "       Runpool_Tier\n", "       RUNPOOL_TIER\n")
	if strings.Count(r.Error(), "RUNPOOL_TIER") != 1 || strings.Contains(r.Error(), madeUp) {
		t.Errorf("it says\n%v", r)
	}
	other := []string{
		"RUNPOOL_TIERS=a", "RUNPOOL_=a", "RUNPOOL_CONTRACT=a", "RUNPOOL_IMAGE=a", "MY_RUNPOOL_TIER=a",
		"A=RUNPOOL_TIER=a", `=C:=C:\RUNPOOL_TIER`, " RUNPOOL_TIER=a", "=RUNPOOL_TIER", "", "=",
	}
	if err := Left("", t.TempDir(), other); err != nil {
		t.Errorf("none is of 1.x, and it says\n%v", err)
	}
}

// TestAllThatIsLeftIsToldAtOnce, whatever the order of the environment is. The variables
// leave once nothing of 1.x runs, which reads them, and before version 2 does.
func TestAllThatIsLeftIsToldAtOnce(t *testing.T) {
	// 1.x starts by one of the first two, and has its state where the third says. With none
	// of them nothing says that it was here, and the variables alone have to go.
	const byFile, byItself, elsewhere = "RUNPOOL_CONFIG_FILE=/a", "Runpool_GitHub_URL=" + madeUp, "RUNPOOL_STATE_DIR=/b"
	const token, level = "RUNPOOL_GITHUB_TOKEN=" + madeUp, "RUNPOOL_LOG_LEVEL=debug"
	theirs, ours, both := map[string]string{File: ""}, map[string]string{current: ""}, map[string]string{File: "", current: ""}
	for name, test := range map[string]struct {
		files      map[string]string
		apiVersion string
		environ    []string
		steps      []string // but for the one of the variables
		next       string   // the step after that one
	}{
		"a volume and a file of 1.x":               {theirs, APIVersion, []string{level, token, byFile}, Steps(false), write},
		"a volume of 1.x":                          {theirs, "", []string{level, token}, Steps(false), write},
		"a file of 1.x and a new volume":           {nil, APIVersion, []string{level, token}, Steps(false), write},
		"a volume of both":                         {both, APIVersion, []string{level, token, byFile}, Steps(true), goOn},
		"a file of 1.x and a volume of 2":          {ours, APIVersion, []string{level, token, byFile}, []string{goOn}, goOn},
		"variables alone":                          {nil, "", []string{level, token}, []string{again}, again},
		"1.x by its file, and a new volume":        {nil, "", []string{level, token, byFile}, Steps(false), write},
		"1.x by itself, and a new volume":          {nil, "", []string{level, token, byItself}, Steps(false), write},
		"a state elsewhere, and a new volume":      {nil, "", []string{level, elsewhere}, Steps(false), write},
		"1.x by itself, and a volume of 2":         {ours, "", []string{level, token, byItself, elsewhere}, []string{again}, again},
		"variables alone, and a volume of 2":       {ours, "", []string{level, token}, []string{again}, again},
		"no variable, and a file on a volume of 2": {ours, APIVersion, nil, []string{goOn}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := volume(t, test.files)
			r := refused(t, Left(test.apiVersion, dir, test.environ))
			at := slices.IndexFunc(r.Steps, func(step string) bool { return strings.HasPrefix(step, "Take each of these variables out") })
			steps, next := slices.Clone(r.Steps), ""
			if at >= 0 {
				steps, next = slices.Delete(steps, at, at+1), r.Steps[min(at+1, len(r.Steps)-1)]
				for _, one := range test.environ {
					variable, _, _ := strings.Cut(one, "=")
					inOrder(t, r.Steps[at], "       "+variable+"\n")
				}
				inOrder(t, r.Found, fmt.Sprintf("the environment has %d of the variables", len(test.environ)))
			}
			if !slices.Equal(steps, test.steps) || next != test.next {
				t.Errorf("it gives the steps\n%s", strings.Join(r.Steps, "\n"))
			}
			backwards := slices.Clone(test.environ)
			slices.Reverse(backwards)
			if again := refused(t, Left(test.apiVersion, dir, backwards)); again.Error() != r.Error() {
				t.Errorf("in another order it says\n%v\nand before\n%v", again, r)
			}
		})
	}
}

// TestAVolumeThatNobodyCanLookAtHasNoStepsOfIts: what else was found is told beside its
// error, and nothing that rests on what may be in it.
func TestAVolumeThatNobodyCanLookAtHasNoStepsOfIts(t *testing.T) {
	closed := filepath.Join(t.TempDir(), "a\x00b")
	for name, test := range map[string]struct {
		apiVersion string
		environ    []string
		found      string
		steps      []string
	}{
		"a file":     {APIVersion, nil, "the configuration is of Runpool 1.x: its apiVersion is " + APIVersion, []string{look}},
		"a variable": {"", []string{"RUNPOOL_STATE_DIR=" + madeUp}, "the environment has 1 of the variables of Runpool 1.x", append([]string{look}, takeAway(variables(closed)[1:2])...)},
	} {
		t.Run(name, func(t *testing.T) {
			err := Left(test.apiVersion, closed, test.environ)
			r := refused(t, err)
			if r.Found != test.found || !slices.Equal(r.Steps, test.steps) {
				t.Errorf("it says\n%v", r)
			}
			inOrder(t, err.Error(), "look for the state of Runpool 1.x: ", "\n\n"+r.Error())
		})
	}
}
