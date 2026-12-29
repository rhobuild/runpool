// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package migration tells what Runpool 1.x left on a machine, and gives the
// steps from it to this version. It looks at names alone, so what it refuses
// stays as it was: it opens no store and makes no file. The package translate, in
// its folder, writes the configuration of this version from one of 1.x.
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
	how := "do these steps in\nthis order, and skip those that are done"
	if len(r.Steps) == 1 {
		how = "do this"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s.\nVersion 2 uses nothing of 1.x, and has changed nothing. To go on, %s:", r.Found, how)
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
	return Left("", dir, nil)
}

// Left refuses, with one *Refusal, all that 1.x left for whoever starts: its store in
// the state volume, which is dir, its configuration, by the apiVersion that it says, and
// its variables in environ, which has the form of os.Environ. It says nothing of any
// other apiVersion, which is for the reader of the file to judge.
//
// The steps are those that suit what the volume has: whoever went back to 1.x has its
// file again beside a store of this version, which has to stay. A volume that cannot be
// looked at is an error, which has beside it a refusal of what else was found.
func Left(apiVersion, dir string, environ []string) error {
	theirs, unseen := has(dir, File)
	ours, err := has(dir, current)
	if unseen == nil {
		unseen = err
	}
	file, old := apiVersion == APIVersion, still(environ, variables(dir))
	var found []string
	if theirs {
		found = append(found, fmt.Sprintf("%s holds %s, the state of Runpool 1.x", dir, File))
	}
	if file {
		found = append(found, "the configuration is of Runpool 1.x: its apiVersion is "+APIVersion)
	}
	if ours && len(found) > 0 {
		found = append(found, fmt.Sprintf("%s holds %s, the state of version 2, which stays", dir, current))
	}
	if len(old) > 0 {
		found = append(found, fmt.Sprintf("the environment has %d of the variables of Runpool 1.x", len(old)))
	}
	if len(found) == 0 {
		return unseen
	}
	left := &Refusal{Found: strings.Join(found, ",\nand ")}
	switch clean := takeAway(old); {
	case unseen != nil:
		left.Steps = append([]string{look}, clean...)
		return fmt.Errorf("%w\n\n%w", unseen, left)
	case theirs, !ours && (file || mayBeElsewhere(old)):
		left.Steps = Steps(ours, clean...)
	case file:
		left.Steps = append(clean, goOn)
	default:
		left.Steps = append(clean, again)
	}
	return left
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
