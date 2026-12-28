// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// Statement is the file that a release has of its proof.
type Statement struct {
	cell.Release
	Engines  []cell.Facts      `json:"engines"`    // each one judged both images, in the order of cell.All
	EndToEnd cell.Facts        `json:"end_to_end"` // the engine with which the controller took a job from GitHub, with both images
	Files    map[string]string `json:"files"`      // the SHA-256 of each standalone artifact; the SBOMs come after it
	GitHub   GitHub            `json:"github"`
}

// GitHub says with which of the two the calls to GitHub were tried, beside the jobs that
// the release itself takes from it. It decides no release.
type GitHub struct {
	Simulated string `json:"simulated"` // the folder of the suite that ran against it; empty for none
	Real      *Run   `json:"real"`      // the last one on main that ended, whatever it found; null for none
}

// Run is a run of a workflow.
type Run struct {
	URL        string `json:"url"`
	Commit     string `json:"commit"`
	Conclusion string `json:"conclusion"`
	Started    string `json:"started"` // GitHub gives no time of its end
}

// simulated is the folder of the suite that each change runs against the simulated
// GitHub. A test holds that it is one that does.
const simulated = "internal/controller"

// program begins the name of the file that has the controller for one architecture.
const program = "runpool-linux-"

// found is what a statement is made from.
type found struct {
	proofs    fs.FS               // the proof of each machine, in a folder with the name of its artifact
	platforms map[string][]string // the architectures that the registry has of each image
	files     map[string]string   // as a statement has them
	github    GitHub
}

// stated makes the statement of a release from what its run left. It is refused when a
// proof is missing or is of anything but this release, when the images are for other
// architectures than the machines, and when a published program is not the one that they
// found in the image.
func stated(of cell.Release, all []cell.Cell, has found) ([]byte, error) {
	if err := of.Named(); err != nil {
		return nil, err
	}
	statement := Statement{Release: of, Files: has.files, GitHub: has.github}
	var wrong []error
	judged := map[string]bool{}
	names := []string{cell.EndToEnd}
	for _, machine := range all {
		names, judged[machine.Architecture] = append(names, machine.Artifact()), true
		proof, err := read(has.proofs, machine.Artifact(), of)
		switch name := program + machine.Architecture; {
		case err != nil:
			wrong = append(wrong, err)
		case proof.Engine.Cell != machine:
			wrong = append(wrong, fmt.Errorf("the proof of %s was left by %s", machine, proof.Engine.Cell))
		case proof.Program == "" || proof.Program != has.files[name]:
			wrong = append(wrong, fmt.Errorf("%s is not the program that %s found in the image", name, machine))
		}
		statement.Engines = append(statement.Engines, proof.Engine)
	}
	proof, err := read(has.proofs, cell.EndToEnd, of)
	if err != nil {
		wrong = append(wrong, err)
	}
	statement.EndToEnd = proof.Engine

	left, err := fs.ReadDir(has.proofs, ".")
	if err != nil {
		return nil, err
	}
	for _, one := range left {
		if !slices.Contains(names, one.Name()) {
			wrong = append(wrong, fmt.Errorf("%s is the proof of no machine", one.Name()))
		}
	}
	wrong = append(wrong, unjudged(judged, has)...)
	if len(wrong) > 0 {
		return nil, errors.Join(wrong...)
	}
	return json.MarshalIndent(statement, "", "  ")
}

// unjudged tells what a release would publish for an architecture that no machine has.
func unjudged(judged map[string]bool, has found) (wrong []error) {
	machines := slices.Sorted(maps.Keys(judged))
	for _, image := range slices.Sorted(maps.Keys(has.platforms)) {
		if is := slices.Sorted(slices.Values(has.platforms[image])); !slices.Equal(is, machines) {
			wrong = append(wrong, fmt.Errorf("the image of the %s is for %v, and the machines are %v", image, is, machines))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(has.files)) {
		if architecture, is := strings.CutPrefix(name, program); is && !judged[architecture] {
			wrong = append(wrong, fmt.Errorf("%s is for no machine of %v", name, machines))
		}
	}
	return wrong
}

// read gives the proof that one artifact holds of a release.
func read(proofs fs.FS, artifact string, of cell.Release) (proof cell.Proof, err error) {
	name := path.Join(artifact, cell.ProofFile)
	text, err := fs.ReadFile(proofs, name)
	if err != nil {
		return proof, fmt.Errorf("a proof is missing: %w", err)
	}
	if err := decode(text, &proof); err != nil {
		return proof, fmt.Errorf("read %s: %w", name, err)
	}
	if proof.Release != of {
		return proof, fmt.Errorf("%s is of %+v, and the release is %+v", artifact, proof.Release, of)
	}
	return proof, nil
}
