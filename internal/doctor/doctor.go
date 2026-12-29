// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package doctor says what would keep a controller from serving all that its configuration asks for, and
// what a person has to know before one does. It judges by the code that the controller goes by, so that the
// two cannot give different answers. It asks no registry, and changes nothing at GitHub.
package doctor

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller"
)

// Verdict is what comes of one look.
type Verdict string

const (
	Good    Verdict = "good"
	Warning Verdict = "warning" // it serves all the same
	Bad     Verdict = "bad"     // the controller does not start, or something that the file asks for is not served
	// NotLookedAt is what nobody could look at. It is no yes: a machine that was half read may have
	// its fault in the other half.
	NotLookedAt Verdict = "not looked at"
)

// Finding is what one look found, and what to do when something has to be done.
type Finding struct {
	Verdict        Verdict
	About, Message string
}

// Report is all that was found.
type Report []Finding

// Failed reports whether something that was found keeps a controller from serving all that the file asks
// for, or could not be looked at.
func (r Report) Failed() bool {
	return slices.ContainsFunc(r, func(f Finding) bool { return f.Verdict == Bad || f.Verdict == NotLookedAt })
}

// answers is how long one part of the machine has for what is asked of it.
const answers = 30 * time.Second

// errSilent is of a disk that took all that time. Nobody knows then what is on it.
var errSilent = fmt.Errorf("the disk did not answer in %s", answers)

// fromDisk gives what do reads, or errSilent.
func fromDisk[T any](ctx context.Context, do func(ctx context.Context) (T, error)) (T, error) {
	limited, enough := context.WithTimeoutCause(ctx, answers, errSilent)
	defer enough()
	read, err := controller.Within(limited, do)
	if err != nil && limited.Err() != nil { // SQLite says of a limit that it was interrupted.
		err = context.Cause(limited)
	}
	return read, err
}
