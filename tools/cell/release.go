// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package cell

import (
	"fmt"
	"regexp"
)

// Release is what a release publishes of a commit: its two images, before anybody
// may pull them by the version. The JSON of this file is what goes from the job of a
// machine to the statement of the release, and from there to whoever reads it.
type Release struct {
	Version    string `json:"version"` // the tag; empty while a change is judged
	Commit     string `json:"commit"`
	Controller string `json:"controller_image"`
	Capsule    string `json:"capsule_image"`
}

// Proof is what a machine says once all that it judged held: the images, which are
// none while a change is judged, and the engine that they were judged on.
type Proof struct {
	Release
	// Program is the SHA-256 of the program that the image of the controller has for
	// this machine. The end-to-end workload leaves it empty, since it starts the image
	// and reads nothing in it.
	Program string `json:"controller_program"`
	Engine  Facts  `json:"engine"`
}

// ProofFile is where the job of a machine leaves its proof.
const ProofFile = "engine.json"

// Artifact is the name by which a run keeps the proof of a machine.
func (c Cell) Artifact() string { return "engine-" + c.String() }

// EndToEnd is the name by which a run keeps the proof of the end-to-end workload. Its
// engine is the one that GitHub has on that machine, and so it is none of All.
const EndToEnd = "engine-end-to-end"

// byDigest matches the one name of an image that is always of the same bytes.
var byDigest = regexp.MustCompile(`^[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}$`)

// Named refuses a release that does not say which images it is of.
func (r Release) Named() error {
	if r.Version == "" {
		return fmt.Errorf("a release has a version, and there are the images %q and %q alone", r.Controller, r.Capsule)
	}
	for _, image := range []string{r.Controller, r.Capsule} {
		if !byDigest.MatchString(image) {
			return fmt.Errorf("%q is no image by its digest, and a release has two", image)
		}
	}
	return nil
}
