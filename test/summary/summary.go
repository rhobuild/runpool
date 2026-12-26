// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package summary tells what a suite measured. A test that passes shows no log, so
// on GitHub its figures go to the page of the run too.
package summary

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

// Tell writes a line in the log of a test and in the page of its run, which anybody
// may read.
func Tell(t testing.TB, said string, of ...any) {
	t.Helper()
	said = fmt.Sprintf(said, of...)
	t.Log(said)
	page := os.Getenv("GITHUB_STEP_SUMMARY")
	if page == "" {
		return
	}
	to, err := os.OpenFile(page, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Error(err)
		return
	}
	_, err = fmt.Fprintf(to, "- %s\n", said)
	if err := errors.Join(err, to.Close()); err != nil {
		t.Error(err)
	}
}
