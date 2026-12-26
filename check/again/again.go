// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package again asks once more for what a service outside refused. A download
// fails for reasons that say nothing of this tree, and a build, a test or a
// comparison does not: a second try of one of those would hide a fault.
package again

import (
	"context"
	"fmt"
	"time"
)

// A registry that answers badly does so for some seconds, so the tries take
// twenty at least, and a person who has no network waits no longer than that.
const (
	tries = 3
	pause = 10 * time.Second
)

// Do calls one until it ends well, three times at most. After each try that
// another one follows, it tells why that try failed. It tries nothing more when
// the context ends. A try has no limit of time but the one that it sets itself.
func Do(ctx context.Context, tell func(string), one func(context.Context) error) error {
	for try := 1; ; try++ {
		err := one(ctx)
		if err == nil || ctx.Err() != nil {
			return err
		}
		if try == tries {
			return fmt.Errorf("after %d tries: %w", tries, err)
		}
		tell(fmt.Sprintf("try %d of %d: %v, and the next comes in %s", try, tries, err, pause))
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(pause):
		}
	}
}
