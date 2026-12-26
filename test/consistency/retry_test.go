// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"regexp"
	"strings"
	"testing"
)

const retry = "go tool retry "

var (
	// outside matches what only speaks with a service outside, and leaves the
	// same whether it runs once or twice.
	outside = regexp.MustCompile(`\b(?:go mod download|docker (?:pull|push)|docker buildx imagetools (?:create|inspect))\b`)
	// imageBuild matches the build of an image, by its Dockerfile.
	imageBuild = regexp.MustCompile(`\bdocker (?:buildx )?build\b(?:.* -f (\S+))?`)
)

// TestWhatAServiceOutsideRefusesIsRepeatedAndNothingElse. With no second try, a
// registry that answers badly once costs a person a new run of a release. What
// can fail for a fault of this tree has one try, since a second one that passes
// hides it.
func TestWhatAServiceOutsideRefusesIsRepeatedAndNothingElse(t *testing.T) {
	repeated := 0
	for file, one := range workflows(t) {
		for name, job := range one.Jobs {
			for _, step := range job.Steps {
				for line := range strings.Lines(step.Run) {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "#") {
						continue
					}
					for _, at := range outside.FindAllStringIndex(line, -1) {
						if !strings.HasSuffix(line[:at[0]], retry) {
							t.Errorf("%s: job %s asks a service outside only once: %s", file, name, line)
						}
					}
					for _, command := range strings.Split(line, retry)[1:] {
						repeated++
						if at := outside.FindStringIndex(command); at == nil || at[0] != 0 {
							t.Errorf("%s: job %s repeats what may fail for a fault of this tree: %s", file, name, line)
						}
					}
				}
			}
		}
	}
	if repeated == 0 {
		t.Fatal("no job repeats anything, so this proves nothing")
	}
}

// TestABuildFindsItsBaseOnTheMachine: a build has one try, so what it takes
// from a registry is there before it, by a pull that has three.
func TestABuildFindsItsBaseOnTheMachine(t *testing.T) {
	builds := 0
	for file, one := range workflows(t) {
		for name, job := range one.Jobs {
			for _, step := range job.Steps {
				for _, at := range imageBuild.FindAllStringSubmatchIndex(step.Run, -1) {
					builds++
					if at[2] < 0 {
						t.Errorf("%s: job %s builds an image and names no Dockerfile with -f", file, name)
						continue
					}
					pull := retry + `docker pull "$(sed -n 's/^FROM //p' ` + step.Run[at[2]:at[3]] + `)"`
					if !strings.Contains(step.Run[:at[0]], pull) {
						t.Errorf("%s: job %s builds an image with no line before it that says: %s", file, name, pull)
					}
				}
			}
		}
	}
	if builds == 0 {
		t.Fatal("no job builds an image, so this proves nothing")
	}
}
