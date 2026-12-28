// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"io"
	"os/exec"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// inValue is in a variable of the profile of these tests, and in nothing that is told.
const inValue = "a-mark-of-the-value"

// TestAVariableOfTheProfileWinsOverItsImage, in all that a job starts, and what Runpool
// itself says to the runner wins over both.
func TestAVariableOfTheProfileWinsOverItsImage(t *testing.T) {
	o := theImage
	o.Variables = append(slices.Clone(o.Variables), "EMPTY=1", "HOME=/of/the/image", "USER=image")
	for _, one := range []string{
		"OF_THE_IMAGE=a=b\nc", "OF_THE_PROFILE=" + inValue, "EMPTY=", "HOME=/of/the/profile", "PATH=", "USER=profile",
		"RUNNER_MANUALLY_TRAP_SIG=", "RUNNER_ALLOW_RUNASROOT=", CredentialName + "=another",
	} {
		o.Overrides = append(o.Overrides, secret.Hide(one))
	}
	job, version := runner(o, theRunner, marked, io.Discard), versionCommand(t.Context(), o, theRunner, io.Discard)
	for name, want := range map[string]string{
		"OF_THE_IMAGE": "a=b\nc", "OF_THE_PROFILE": inValue, "EMPTY": "", "HOME": "/of/the/profile", "USER": "profile",
		"PATH": dockersOwn, // An empty one is none, as in an image.
	} {
		for of, command := range map[string]*exec.Cmd{"the runner": job, "the question of its version": version} {
			if got := variable(command.Env, name); got != want {
				t.Errorf("%s has %s=%q, and not %q", of, name, got, want)
			}
		}
	}
	for name, want := range map[string]string{"RUNNER_MANUALLY_TRAP_SIG": "1", "RUNNER_ALLOW_RUNASROOT": "1", CredentialName: marked} {
		if got := variable(job.Env, name); got != want {
			t.Errorf("the runner has %s=%q, and not %q", name, got, want)
		}
	}
}
