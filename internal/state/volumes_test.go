// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// ofRepository is a set of a repository, whose runners may have a cache volume.
func ofRepository(githubID int64) NewScaleSet {
	return but(func(n *NewScaleSet) {
		n.Target = Target{Server: "github.com", Scope: address.Repository, GitHubID: githubID, URL: "https://github.com/example/app"}
	})
}

// caching gives a store whose first set is of a repository.
func caching(t *testing.T) *Store {
	t.Helper()
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(serves("1"), adds(ofRepository(71)), made(7)))
	return s
}

func volumes(t *testing.T, s *Store) (all []Volume) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { all, err = v.Volumes(); return err }); err != nil {
		t.Fatal(err)
	}
	return all
}

// takes gives a new runner of a set its cache volume.
func takes(set int64, runner string, volume *string) func(*Tx) error {
	return func(tx *Tx) error {
		n := forJob(runner)
		n.ScaleSetID = set
		r, err := tx.AddRunner(n, large)
		if err == nil {
			*volume, err = tx.TakeVolume(r.ID)
		}
		return err
	}
}

// takesAgain is of a runner that has a volume, whose answer may have been lost.
func takesAgain(runner int64, volume *string) func(*Tx) error {
	return func(tx *Tx) error {
		again, err := tx.TakeVolume(runner)
		if err == nil && again != *volume {
			err = fmt.Errorf("the runner %d has %s, and then %s", runner, *volume, again)
		}
		return err
	}
}

// nextOf says which volume a new runner of a set would get, and leaves the store
// as it was.
func nextOf(t *testing.T, s *Store, set int64) (volume string) {
	t.Helper()
	undone := errors.New("the runner is not there")
	if err := s.Update(t.Context(), inOrder(takes(set, "the next", &volume), func(*Tx) error { return undone })); !errors.Is(err, undone) {
		t.Fatal(err)
	}
	return volume
}

func measures(volume string, sizeBytes int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordVolumeSize(volume, sizeBytes) }
}

func retiresVolume(volume string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RetireVolume(volume) }
}

func forgetsVolume(volume string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ForgetVolume(volume) }
}

// TestAVolumeHasNoSizeOfLessThanNone, which its writer would have from a measure that
// failed.
func TestAVolumeHasNoSizeOfLessThanNone(t *testing.T) {
	s := caching(t)
	var volume string
	update(t, s, takes(1, "a runner", &volume))
	before := volumes(t, s)
	update(t, s, func(tx *Tx) error { // the change goes on
		if err := measures(volume, -1)(tx); err == nil || code(err) != 0 {
			t.Errorf("it was kept, with %v", err)
		}
		return nil
	})
	same(t, "the volumes", volumes(t, s), before)
}

func TestWhatIsKnownOfAVolumeIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir, name := t.TempDir(), ""
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", volumes(t.T, s), []Volume{})
		target := ofRepository(71).Target
		renamed := ofRepository(71)
		renamed.Target.URL = "https://github.com/example/renamed"
		update(t.T, s, inOrder(serves("1"), adds(ofRepository(71)), takes(1, "first", &name)))
		if !strings.HasPrefix(name, "runpool-cache-"+s.Instance()+"-") {
			t.Errorf("the runner gets the volume %s, which does not say whose it is", name)
		}
		want := Volume{Name: name, Target: target, RunnerID: 1, LastUsedAt: now()}
		same(t.T, "a new volume", volumes(t.T, s), []Volume{want})
		for _, step := range []struct {
			do    func(*Tx) error
			known func()
		}{
			{measures(name, 5e9), func() { want.SizeBytes, want.MeasuredAt = 5e9, now() }},
			{finishes(1, End{}), func() {}},
			{removes(1), func() { want.RunnerID, want.LastUsedAt = 0, now() }},
			{removes(1), func() {}}, // it is seen again
			{adds(renamed), func() { want.Target.URL = renamed.Target.URL }},
			{takes(1, "second", &name), func() { want.RunnerID, want.LastUsedAt = 2, now() }},
			{takesAgain(2, &name), func() {}},
			{measures(name, 0), func() { want.SizeBytes, want.MeasuredAt = 0, now() }},
			{retiresVolume(name), func() { want.Retiring = true }},
			{takesAgain(2, &name), func() {}}, // it is still that of its runner
			{retiresVolume(name), func() {}},
		} {
			t.pass(time.Minute)
			update(t.T, s, step.do)
			step.known()
			same(t.T, "then", volumes(t.T, s), []Volume{want})
		}
		closed(t.T, s)
		same(t.T, "after it was closed", volumes(t.T, enter(t.T, OpenReadOnly, dir)), []Volume{want})
	})
}

// TestAVolumeHasOneRunner until the containers of that one are no more, since they
// write in it. The next one gets what is freshest, so that the others grow old.
func TestAVolumeHasOneRunner(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := caching(t.T)
		var one, two string
		update(t.T, s, inOrder(takes(1, "one", &one), takes(1, "two", &two)))
		if one == two {
			t.Fatalf("both have %s", one)
		}
		for _, step := range []func(*Tx) error{provisions(1), registers(1), finishes(1, End{}), isAbsent(1)} {
			update(t.T, s, step)
			if have := nextOf(t.T, s, 1); have == one || have == two {
				t.Errorf("while both are taken, the next one has %s", have)
			}
		}
		for _, last := range []struct {
			runner int64
			volume string
		}{{1, one}, {2, two}} {
			t.pass(time.Minute)
			update(t.T, s, inOrder(finishes(last.runner, End{}), removes(last.runner)))
			same(t.T, "once a runner is removed, the next one has", nextOf(t.T, s, 1), last.volume)
		}
		have := volumes(t.T, s)
		same(t.T, "the volumes, by their last use", []string{have[0].Name, have[1].Name}, []string{one, two})
		update(t.T, s, takes(1, "three", &two))
		same(t.T, "beside the one that is taken, the next one has", nextOf(t.T, s, 1), one)
		if err := s.Update(t.Context(), func(tx *Tx) error {
			return tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{Name: one, TargetID: 1, RunnerID: key(3)})
		}); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("a runner that has one is given another: %v", err)
		}
		// The other one is the last that is used now, so the names decide nothing.
		update(t.T, s, takes(1, "four", &one))
		for _, runner := range []int64{3, 4} {
			t.pass(time.Minute)
			update(t.T, s, inOrder(finishes(runner, End{}), removes(runner)))
		}
		same(t.T, "with both free again, the next one has", nextOf(t.T, s, 1), one)
	})
}

// TestAVolumeIsOfOneRepository, by the server and the id there. Two sets of it
// share its volumes, and what serves more than one has none.
func TestAVolumeIsOfOneRepository(t *testing.T) {
	s := caching(t)
	var volume string
	another := ofRepository(71)
	another.Profile = "large"
	elsewhere := ofRepository(71)
	elsewhere.Target.Server = "github.example.com"
	update(t, s, inOrder(takes(1, "first", &volume), finishes(1, End{}), removes(1),
		adds(another), adds(ofRepository(72)), adds(elsewhere), adds(wanted), adds(ofEnterprise("example"))))
	before := volumes(t, s)
	if have := nextOf(t, s, 2); have != volume {
		t.Errorf("another set of the repository gets %s; want %s", have, volume)
	}
	for set, what := range map[int64]string{3: "another repository", 4: "another server"} {
		if have := nextOf(t, s, set); have == volume {
			t.Errorf("%s gets %s too", what, have)
		}
	}
	shared, other := forJob("of an organization"), forJob("of an enterprise")
	shared.ScaleSetID, other.ScaleSetID = 5, 6
	for _, n := range []NewRunner{shared, other, forProbe("of no set")} {
		update(t, s, func(tx *Tx) error { // the change goes on
			r, err := tx.AddRunner(n, large)
			if err != nil {
				return err
			}
			if have, err := tx.TakeVolume(r.ID); err == nil || have != "" {
				t.Errorf("a runner %s gets %q, and %v", n.Name, have, err)
			}
			return nil
		})
	}
	same(t, "the volumes", volumes(t, s), before)
}

// TestAFormerCopyGivesNoNameAgain: whoever goes back to a copy has a store that
// knows nothing of the volumes made since, and an engine that has them. By the same
// name a repository would get what another one left there.
func TestAFormerCopyGivesNoNameAgain(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	update(t, s, inOrder(serves("1"), adds(ofRepository(71)), adds(ofRepository(72))))
	closed(t, s)
	copied := contents(t, dir)[File]
	var before, after string
	s = enter(t, Open, dir)
	update(t, s, takes(1, "before", &before))
	closed(t, s)
	if err := os.WriteFile(filepath.Join(dir, File), []byte(copied), 0o600); err != nil {
		t.Fatal(err)
	}
	s = enter(t, Open, dir)
	same(t, "the volumes of the copy", volumes(t, s), []Volume{})
	update(t, s, takes(2, "after", &after))
	if before == after {
		t.Errorf("another repository gets %s too", after)
	}
}

// TestAWordReachesOneVolumeAlone, and not the one beside it.
func TestAWordReachesOneVolumeAlone(t *testing.T) {
	s := caching(t)
	var volume, other string
	update(t, s, inOrder(takes(1, "first", &volume), takes(1, "second", &other)))
	update(t, s, measures(other, 5e9))
	before := slices.DeleteFunc(volumes(t, s), func(v Volume) bool { return v.Name == volume })
	update(t, s, inOrder(measures(volume, 1), retiresVolume(volume), finishes(1, End{}), removes(1), forgetsVolume(volume)))
	same(t, "the other volume", volumes(t, s), before)
}

// TestARunnerTakesItsVolumeBeforeItsContainers, which cannot get one later. One
// that is removed would hold it for ever.
func TestARunnerTakesItsVolumeBeforeItsContainers(t *testing.T) {
	s := caching(t)
	refused := func(want error) {
		t.Helper()
		update(t, s, func(tx *Tx) error { // the change goes on
			_, err := tx.TakeVolume(1)
			wants(t, err, want)
			return nil
		})
		same(t, "the volumes", volumes(t, s), []Volume{})
	}
	refused(ErrNotFound)
	update(t, s, starts(forJob("a runner")))
	for _, step := range []func(*Tx) error{provisions(1), registers(1), finishes(1, End{}), removes(1)} {
		update(t, s, step)
		refused(ErrWrongState)
	}
}

// TestAVolumeThatRetiresIsGivenToNobody, or a runner would get one that the engine
// is about to remove. The runner that has it keeps it.
func TestAVolumeThatRetiresIsGivenToNobody(t *testing.T) {
	s := caching(t)
	var volume string
	stays := func(what string, runner int64, retiring bool) {
		t.Helper()
		update(t, s, func(tx *Tx) error { // the change goes on
			wants(t, tx.ForgetVolume(volume), ErrWrongState)
			return nil
		})
		have := volumes(t, s)
		if len(have) != 1 || have[0].Name != volume || have[0].RunnerID != runner || have[0].Retiring != retiring {
			t.Errorf("%s: there are %+v", what, have)
		}
	}
	update(t, s, inOrder(takes(1, "first", &volume), finishes(1, End{})))
	stays("taken", 1, false)
	update(t, s, removes(1))
	stays("free", 0, false)
	update(t, s, inOrder(takes(1, "second", &volume), retiresVolume(volume)))
	stays("taken, and it is retiring", 2, true)
	update(t, s, inOrder(finishes(2, End{}), removes(2)))
	if have := nextOf(t, s, 1); have == volume {
		t.Errorf("one that is retiring is given once it is free: %s", have)
	}
	update(t, s, forgetsVolume(volume))
	same(t, "once it is forgotten", volumes(t, s), []Volume{})
	if have := nextOf(t, s, 1); have == volume {
		t.Errorf("a new one has the name of the former: %s", have)
	}
	for name, word := range map[string]func(*Tx) error{
		"measured": measures(volume, 1), "retired": retiresVolume(volume), "forgotten": forgetsVolume(volume),
	} {
		update(t, s, func(tx *Tx) error { // the change goes on
			if err := word(tx); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s, of one that was forgotten: %v; want %v", name, err, ErrNotFound)
			}
			return nil
		})
	}
}
