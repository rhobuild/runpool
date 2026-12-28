// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// What several tests begin with, and how a call or a check goes in them.

var ofJava = Profile{Name: "java", Image: java}

// first has the image that the tag has in force for the profile java, and second has that tag move to
// another one, which is in force then with the first one as the way back.
func (w *world) first() (pinned string) {
	w.Helper()
	pinned = w.publish(java, "first")
	w.serve(ofJava)
	w.wait(time.Minute)
	return pinned
}

func (w *world) second() (first, second string) {
	w.Helper()
	first = w.first()
	second = w.publish(java, "second")
	w.wait(time.Hour)
	return first, second
}

// lasting is a check that passes after some time, and refusing one that does not pass.
func lasting(long time.Duration) func(context.Context, string) (string, error) {
	return func(ctx context.Context, _ string) (string, error) { return version, after(ctx, long) }
}

func refusing(err error) func(context.Context, string) (string, error) {
	return func(context.Context, string) (string, error) { return "", err }
}

// slow holds up each call of a kind.
func slow(call enginetest.Call, long time.Duration) func(context.Context, enginetest.Call, string) error {
	return func(ctx context.Context, asked enginetest.Call, _ string) error {
		if asked != call {
			return nil
		}
		return after(ctx, long)
	}
}

// after waits, or gives why the context ended first.
func after(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}
