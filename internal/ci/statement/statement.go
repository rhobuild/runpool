// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/rhobuild/runpool/v2/check/cell"
)

// Statement is the file that a release has of its proof.
type Statement struct {
	cell.Release
	Engines []cell.Facts `json:"engines"` // each one judged both images, in the order of cell.All
	GitHub  GitHub       `json:"github"`
}

// GitHub says with which of the two the calls to GitHub were tried, beside what the
// qualification of the release tries by itself. It decides no release.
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
// GitHub. There is none yet, and a test asks for its name once there is one.
const simulated = ""

// stated makes the statement of a release from the proofs that its machines left. It
// is refused when one of them is missing, or is of anything but this release.
func stated(of cell.Release, all []cell.Cell, proofs fs.FS, github GitHub) ([]byte, error) {
	if err := of.Named(); err != nil {
		return nil, err
	}
	statement := Statement{Release: of, GitHub: github}
	var names []string
	var wrong []error
	for _, machine := range all {
		names = append(names, machine.Artifact())
		proof, err := read(proofs, machine.Artifact())
		switch {
		case err != nil:
			wrong = append(wrong, err)
		case proof.Release != of:
			wrong = append(wrong, fmt.Errorf("%s judged %+v, and the release is %+v", machine, proof.Release, of))
		case proof.Engine.Cell != machine:
			wrong = append(wrong, fmt.Errorf("the proof of %s was left by %s", machine, proof.Engine.Cell))
		}
		statement.Engines = append(statement.Engines, proof.Engine)
	}
	found, err := fs.ReadDir(proofs, ".")
	if err != nil {
		return nil, err
	}
	for _, one := range found {
		if !slices.Contains(names, one.Name()) {
			wrong = append(wrong, fmt.Errorf("%s is the proof of no machine", one.Name()))
		}
	}
	if len(wrong) > 0 {
		return nil, errors.Join(wrong...)
	}
	return json.MarshalIndent(statement, "", "  ")
}

// read gives the proof that one artifact holds.
func read(proofs fs.FS, artifact string) (proof cell.Proof, err error) {
	name := path.Join(artifact, cell.ProofFile)
	file, err := proofs.Open(name)
	if err != nil {
		return proof, fmt.Errorf("a machine left no proof: %w", err)
	}
	defer file.Close()
	from := json.NewDecoder(file)
	from.DisallowUnknownFields()
	if err := from.Decode(&proof); err != nil {
		return proof, fmt.Errorf("read %s: %w", name, err)
	}
	return proof, nil
}
