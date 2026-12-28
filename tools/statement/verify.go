// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"github.com/rhobuild/runpool/v2/tools/cell"
)

// verified holds what a run is about to publish to the statement of its proof: the two
// images, a proof of each machine and of the end-to-end workload, and each standalone
// artifact. The run that publishes has them from other jobs, and this reads again what
// they agreed on.
func verified(text []byte, of cell.Release, all []cell.Cell, files map[string]string) error {
	if err := of.Named(); err != nil {
		return err
	}
	var says Statement
	if err := decode(text, &says); err != nil {
		return fmt.Errorf("read the statement: %w", err)
	}
	var wrong []error
	if says.Release != of {
		wrong = append(wrong, fmt.Errorf("the statement is of %+v, and the release is %+v", says.Release, of))
	}
	var machines []cell.Cell
	for _, engine := range says.Engines {
		machines = append(machines, engine.Cell)
	}
	if !slices.Equal(machines, all) {
		wrong = append(wrong, fmt.Errorf("the statement has the machines %v, and these are all: %v", machines, all))
	}
	if says.EndToEnd == (cell.Facts{}) {
		wrong = append(wrong, errors.New("the statement has no end-to-end workload"))
	}
	if !maps.Equal(says.Files, files) {
		wrong = append(wrong, fmt.Errorf("the statement has the files %v, and these are here: %v", says.Files, files))
	}
	return errors.Join(wrong...)
}

// sums gives the SHA-256 of each file of a folder, by its name.
func sums(folder fs.FS) (map[string]string, error) {
	entries, err := fs.ReadDir(folder, ".")
	if err != nil {
		return nil, err
	}
	all := map[string]string{}
	for _, one := range entries {
		text, err := fs.ReadFile(folder, one.Name())
		if err != nil {
			return nil, err
		}
		all[one.Name()] = fmt.Sprintf("%x", sha256.Sum256(text))
	}
	return all, nil
}

// decode takes no field that it does not know, since a file of another form says something else.
func decode(text []byte, into any) error {
	from := json.NewDecoder(bytes.NewReader(text))
	from.DisallowUnknownFields()
	return from.Decode(into)
}
