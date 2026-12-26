// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package version1 tells what Runpool 1.x left on a machine, and gives the
// steps from it to this version. It looks at names alone, so what it refuses
// stays as it was: it opens no store and makes no file.
package version1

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
	Found  string
	Beside bool // the volume has a store of this version too
}

func (r *Refusal) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s.\nVersion 2 does not use it, and has changed nothing. To go on, do these steps in\n"+
		"this order, and skip those that are done:", r.Found)
	for i, step := range Steps(r.Beside) {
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
	r := &Refusal{Found: fmt.Sprintf("%s holds %s, the state of Runpool 1.x", dir, File), Beside: beside}
	if beside {
		r.Found += ", beside " + current + ", the state of version 2"
	}
	return r
}

// Config refuses, with a *Refusal, the apiVersion of a configuration of 1.x. It
// says nothing of any other text, which is for the reader of the file to judge.
func Config(apiVersion string) error {
	if apiVersion != APIVersion {
		return nil
	}
	return &Refusal{Found: "the configuration is of Runpool 1.x: its apiVersion is " + APIVersion}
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
