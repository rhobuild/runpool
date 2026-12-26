// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package migration tells what Runpool 1.x left on a machine, and gives the
// steps from it to this version. It looks at names alone, so what it refuses
// stays as it was: it opens no store and makes no file.
package migration

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// File is the store of 1.x in its volume. No file of this version has its name.
	File = "runpool.db"
	// APIVersion is what a configuration of 1.x says in apiVersion.
	APIVersion = "runpool.rhobuild.com/v1"
	// current is the store of this version in its volume.
	current = "state.db"
)

// Refusal is the error that what 1.x left gives. Its text is for the operator:
// what was found and what to type.
type Refusal struct {
	Found string
	Steps []string
}

func (r *Refusal) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s.\nVersion 2 does not use it, and has changed nothing. To go on, do these steps in\n"+
		"this order, and skip those that are done:", r.Found)
	for i, step := range r.Steps {
		fmt.Fprintf(&b, "\n\n%d. %s", i+1, step)
	}
	return b.String()
}

// Volume refuses, with a *Refusal, a state volume that has the store of 1.x.
// The name is enough, so a file that is empty, or that nobody can read, is
// refused too. A folder that cannot be looked at is an error, and never an
// empty one.
func Volume(dir string) error {
	found, err := has(dir, File)
	if err != nil || !found {
		return err
	}
	beside, err := has(dir, current)
	if err != nil {
		return err
	}
	r := &Refusal{Found: fmt.Sprintf("%s holds %s, the state of Runpool 1.x", dir, File), Steps: Steps(beside)}
	if beside {
		r.Found += ", beside " + current + ", the state of version 2"
	}
	return r
}

// Config refuses, with a *Refusal, the apiVersion of a configuration of 1.x. It
// says nothing of any other text, which is for the reader of the file to judge.
// Dir is the state volume, and the steps are those that suit it: whoever went
// back to 1.x has its file again beside a store of this version, which has to stay.
func Config(apiVersion, dir string) error {
	if apiVersion != APIVersion {
		return nil
	}
	if err := Volume(dir); err != nil {
		return err
	}
	ours, err := has(dir, current)
	if err != nil {
		return err
	}
	r := &Refusal{Found: "the configuration is of Runpool 1.x: its apiVersion is " + APIVersion, Steps: Steps(false)}
	if ours {
		r.Found += ", and " + dir + " holds " + current + ", the state of version 2"
		r.Steps = []string{goOn}
	}
	return r
}

func has(dir, name string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for the state of Runpool 1.x: %w", err)
	}
	return true, nil
}
