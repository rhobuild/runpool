// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package migration tells what an older version of Runpool left on a machine, and gives the steps from
// it to this version. It looks at names alone, so what it refuses stays as it was: it opens no store and
// makes no file. The state asks it before it opens its volume, and the configuration before it says what
// is wrong with a file, so it imports neither. The package translate, in its folder, writes the
// configuration of this version from an older one.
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
	// StateFileV1 is the store of 1.x in its volume. No file of a later version has its name.
	StateFileV1 = "runpool.db"
	// APIVersionV1 is what a configuration of 1.x says in apiVersion.
	APIVersionV1 = "runpool.rhobuild.com/v1"
	// stateFile is the store of this version in its volume. It is state.File, whose package imports this
	// one, and a test there fails when the two differ.
	stateFile = "state.db"
)

// RequiredError says that a migration is required: an older version left something on the machine, so this
// one does not start. Its text is for the operator: what was found and what to type.
type RequiredError struct {
	Reason string // whole sentences: what was found, and what this version did with it
	Steps  []string
}

func (e *RequiredError) Error() string {
	how := "do these steps in\nthis order, and skip those that are done"
	if len(e.Steps) == 1 {
		how = "do this"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s To go on, %s:", e.Reason, how)
	for i, step := range e.Steps {
		fmt.Fprintf(&b, "\n\n%d. %s", i+1, step)
	}
	return b.String()
}

// CheckVolume refuses, with a *RequiredError, a state volume that has the store of 1.x. The name is
// enough, so a file that is empty, or that nobody can read, is refused too. A folder that cannot be
// looked at is an error, and never an empty one.
func CheckVolume(stateDir string) error {
	return Check("", stateDir, nil)
}

// Check refuses, with one *RequiredError, all that 1.x left for whoever starts: its store in the state
// volume, its configuration, by the apiVersion that it says, and its variables in environ, which has the
// form of os.Environ. It says nothing of any other apiVersion, which is for the reader of the file to
// judge.
//
// The steps are those that suit what the volume has: whoever went back to 1.x has its file again beside a
// store of this version, which has to stay. A volume that cannot be looked at is an error, which has
// beside it a refusal of what else was found.
func Check(apiVersion, stateDir string, environ []string) error {
	hasStateV1, accessErr := fileExists(stateDir, StateFileV1)
	hasState, err := fileExists(stateDir, stateFile)
	if accessErr == nil {
		accessErr = err
	}
	isConfigV1, envVars := apiVersion == APIVersionV1, findEnvVars(environ, envVarsV1(stateDir))
	var found []string
	if hasStateV1 {
		found = append(found, fmt.Sprintf("%s holds %s, the state of Runpool 1.x", stateDir, StateFileV1))
	}
	if isConfigV1 {
		found = append(found, "the configuration is of Runpool 1.x: its apiVersion is "+APIVersionV1)
	}
	if hasState && len(found) > 0 {
		found = append(found, fmt.Sprintf("%s holds %s, the state of version 2, which stays", stateDir, stateFile))
	}
	if len(envVars) > 0 {
		found = append(found, fmt.Sprintf("the environment has %d of the variables of Runpool 1.x", len(envVars)))
	}
	if len(found) == 0 {
		return accessErr
	}
	required := &RequiredError{Reason: strings.Join(found, ",\nand ") + ".\nVersion 2 uses nothing of 1.x, and has changed nothing."}
	switch cleanup := stepRemoveEnvVars(envVars); {
	case accessErr != nil:
		required.Steps = append([]string{stepFixAccess}, cleanup...)
		return fmt.Errorf("%w\n\n%w", accessErr, required)
	case hasStateV1, !hasState && (isConfigV1 || mayRunElsewhere(envVars)):
		required.Steps = uninstallSteps(hasState, cleanup...)
	case isConfigV1:
		required.Steps = append(cleanup, stepResume)
	default:
		required.Steps = append(cleanup, stepRecreate)
	}
	return required
}

// fileExists says whether a folder has a file of this name. A folder that is not there has none.
func fileExists(dir, name string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for the state of Runpool 1.x: %w", err)
	}
	return true, nil
}
