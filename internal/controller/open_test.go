// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestAStoreThatNamesNoInstanceHasNone: the engine takes one of these words for every
// instance, and what is of the others would be removed.
func TestAStoreThatNamesNoInstanceHasNone(t *testing.T) {
	taking := func(_ context.Context, instance string) (io.Closer, error) {
		t.Errorf("the name of the instance %q was taken", instance)
		return named(func() {}), nil
	}
	for _, instance := range []string{"", engine.AnyInstance} {
		if name, err := (start{take: taking}).Claim(t.Context(), instance); name != nil || !errors.Is(err, state.ErrDamaged) {
			t.Errorf("the instance %q gives %v, %v", instance, name, err)
		}
	}
}

func TestASecondControllerOfTheInstanceRemovesNothing(t *testing.T) {
	for name, fills := range map[string]string{"with room": "", "with none": "ended"} {
		t.Run(name, func(t *testing.T) {
			atSite(t, func(s *site) {
				dir, instance := s.served()
				copied := s.TempDir()
				s.must(os.CopyFS(copied, os.DirFS(dir)))
				first := s.opens(dir)
				other, _ := s.served()
				s.opens(other) // of another instance, beside the first
				s.runner(instance, "ended", "/ends")
				s.fills = fills
				s.refuses(copied, s, ErrNotAlone)
				s.hasStill("ended")
				s.must(first.Close())
				if second := s.opens(copied); second.Instance() != instance {
					t.Errorf("the store is of %s; want %s", second.Instance(), instance)
				}
			})
		})
	}
}

// TestAControllerThatWouldBeSeenByNoOtherIsRefused before it opens or makes anything.
func TestAControllerThatWouldBeSeenByNoOtherIsRefused(t *testing.T) {
	broken := errors.New("the engine is broken")
	for name, c := range map[string]struct {
		does func(s *site)
		want error
	}{
		"on a network of its own":  {func(s *site) { s.Inside(engine.Self{Container: "ours"}) }, errOwnNetwork},
		"in a container of nobody": {func(s *site) { s.Break(enginetest.Self, enginetest.Always(broken)) }, broken},
		"beside a silent engine":   {func(s *site) { s.Break(enginetest.Self, enginetest.Never()) }, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			atSite(t, func(s *site) {
				dir := s.TempDir()
				c.does(s)
				s.refuses(dir, s, c.want)
				if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
					t.Errorf("it left %v, %v", files, err)
				}
			})
		})
	}
}
