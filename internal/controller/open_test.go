// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestAStoreThatNamesNoInstanceHasNone: the engine takes one of these words for every
// instance, and what is of the others would be removed.
func TestAStoreThatNamesNoInstanceHasNone(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

// TestACommandAndAControllerKeepEachOtherOut, on one folder and on a copy of it, until the
// first one lets go of its store.
func TestACommandAndAControllerKeepEachOtherOut(t *testing.T) {
	t.Parallel()
	type way func(s *site, dir string) (*state.Store, error)
	serves := func(s *site, dir string) (*state.Store, error) { return s.starts(dir, s) }
	for name, c := range map[string]struct{ first, second way }{
		"a command beside a controller": {serves, (*site).takes},
		"a controller beside a command": {(*site).takes, serves},
		"a command beside another one":  {(*site).takes, (*site).takes},
	} {
		t.Run(name, func(t *testing.T) {
			atSite(t, func(s *site) {
				dir, instance := s.served()
				copied := s.TempDir()
				s.must(os.CopyFS(copied, os.DirFS(dir)))
				s.runner(instance, "ended", "/ends")
				first, err := c.first(s, dir)
				s.must(err)
				for folder, want := range map[string]error{dir: state.ErrLocked, copied: ErrNotAlone} {
					second, err := c.second(s, folder)
					if err == nil {
						s.must(second.Close())
					}
					if !errors.Is(err, want) {
						t.Errorf("the second one gets %v; want %v", err, want)
					}
				}
				s.must(first.Close())
				for _, folder := range []string{dir, copied} {
					second, err := c.second(s, folder)
					s.must(err)
					if second.Instance() != instance {
						t.Errorf("the store is of %s; want %s", second.Instance(), instance)
					}
					s.must(second.Close())
				}
				s.hasStill("ended")
			})
		})
	}
}

// TestTakeStateMakesNone in a folder that is the wrong one, or was removed already.
func TestTakeStateMakesNone(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir := s.TempDir()
		store, err := TakeState(s.Context(), dir, "ours", s)
		if err == nil {
			store.Close()
		}
		if !errors.Is(err, state.ErrNoState) {
			t.Errorf("it gives %v; want %v", err, state.ErrNoState)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
			t.Errorf("it left %v, %v", files, err)
		}
	})
}

// TestACommandForAnotherInstanceLeavesTheFolder as a kill left it: whoever typed it may be on
// the wrong one. SQLite takes the log and its index away as it closes a store that it may write.
func TestACommandForAnotherInstanceLeavesTheFolder(t *testing.T) {
	t.Parallel()
	atSite(t, func(s *site) {
		dir, killed := s.TempDir(), s.TempDir()
		s.opens(dir)
		s.must(os.CopyFS(killed, os.DirFS(dir)))
		files := func() map[string]string {
			all := map[string]string{}
			names, err := os.ReadDir(killed)
			s.must(err)
			for _, name := range names {
				text, err := os.ReadFile(filepath.Join(killed, name.Name()))
				s.must(err)
				all[name.Name()] = string(text)
			}
			return all
		}
		before := files()
		store, err := TakeState(s.Context(), killed, "of-another", s)
		if err == nil {
			store.Close()
		}
		if !errors.Is(err, ErrOtherInstance) {
			t.Errorf("it gives %v; want %v", err, ErrOtherInstance)
		}
		if _, there := before[state.File+"-wal"]; !there || !maps.Equal(files(), before) {
			t.Error("the folder has no log, or it changed")
		}
	})
}

// TestAControllerThatWouldBeSeenByNoOtherIsRefused before it opens or makes anything, and so
// is a command in its place.
func TestAControllerThatWouldBeSeenByNoOtherIsRefused(t *testing.T) {
	t.Parallel()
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
				for who, opens := range s.doors() {
					if _, err := opens(dir); !errors.Is(err, c.want) {
						t.Errorf("%s gets %v; want %v", who, err, c.want)
					}
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
					t.Errorf("it left %v, %v", files, err)
				}
			})
		})
	}
}
