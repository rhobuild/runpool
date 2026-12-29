// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/test/summary"
)

// interrupt is the code that a program ends with by Ctrl-C: 128, and the 2 of that signal.
const interrupt = 130

// leaves does what the look of `uninstall` tells an operator to do before the removal, and keeps the command of
// the one that takes the scale sets too.
func (c *controller) leaves(ctx context.Context, t *testing.T) {
	for line := range strings.Lines(c.run(ctx, t, compose.Run+" uninstall")) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, compose.Run) && strings.HasSuffix(line, " --scale-sets delete") {
			c.rest = line
		}
	}
	if c.rest == "" {
		t.Fatal("the look gives no command that removes the scale sets too")
	}
	c.stop(ctx, t)
	c.run(ctx, t, compose.Down)
}

// cut ends the removal in its middle.
func (c *controller) cut(ctx context.Context, t *testing.T) {
	code, missed := c.interrupted(ctx, t, c.rest, "Nothing keeps this instance")
	if code == 0 && missed != nil {
		t.Log(c.place.Public(missed.Error()))
		c.rest = "" // which finds no instance any more
		t.Skip(leftOut{"the removal was over before the signal reached it"})
	}
	if c.check(ctx, t, missed); code != interrupt {
		t.Errorf("Ctrl-C in the middle of the removal ends it with %d; want %d, in %s", code, interrupt, heeds)
	}
}

// uninstall types the command of the removal. After it nothing of this instance is here nor at GitHub.
func (c *controller) uninstall(ctx context.Context, t *testing.T) {
	if c.rest != "" {
		began := time.Now()
		said := c.run(ctx, t, c.rest)
		summary.Tell(t, "the removal ended after %s", time.Since(began).Round(time.Second))
		t.Log(c.place.Public(said))
	}
	c.bare(ctx, t)
	// It ends with 0 also when an image stays.
	if now := c.images(ctx, t); !slices.Equal(now, c.had) {
		t.Errorf("after the removal the machine has the images %v; want those that it had before, %v", now, c.had)
	}
	c.check(ctx, t, again(ctx, c.none))
	// This one ends with 0 also when a volume stays, since something uses it.
	c.run(ctx, t, compose.Down+" --volumes")
	left, err := c.composed(ctx)
	c.must(ctx, t, err)
	if len(left) > 0 {
		t.Errorf("after the volumes went, Compose still has %v", left)
	}
}
