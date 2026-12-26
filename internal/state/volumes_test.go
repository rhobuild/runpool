// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/address"
)

// ofRepository is a set of a repository, whose runners may have a cache volume.
func ofRepository(number string) NewSet {
	return but(func(n *NewSet) {
		n.Place = Place{Server: "github.com", Scope: address.Repository, Number: number, URL: "https://github.com/example/app"}
	})
}

// caching gives a store whose first set is of a repository.
func caching(t *testing.T) *Store {
	t.Helper()
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(ofRepository("71")), made(7)))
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
		n.Set = set
		r, err := tx.AddRunner(n, large)
		if err == nil {
			*volume, err = tx.TakeVolume(r.ID)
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

func measures(volume string, bytes int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.VolumeMeasured(volume, bytes) }
}

func retiresVolume(volume string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RetireVolume(volume) }
}

func forgetsVolume(volume string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ForgetVolume(volume) }
}

func TestWhatIsKnownOfAVolumeIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir, name := t.TempDir(), ""
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", volumes(t.T, s), []Volume{})
		place := ofRepository("71").Place
		renamed := ofRepository("71")
		renamed.Place.URL = "https://github.com/example/renamed"
		update(t.T, s, inOrder(adds(ofRepository("71")), takes(1, "first", &name)))
		want := Volume{Name: "runpool-cache-" + s.Instance() + "-1", Place: place, Runner: 1, Used: now()}
		same(t.T, "the volume that the runner gets", name, want.Name)
		same(t.T, "a new volume", volumes(t.T, s), []Volume{want})
		for _, step := range []struct {
			do    func(*Tx) error
			known func()
		}{
			{measures(name, 5e9), func() { want.Bytes, want.Measured = 5e9, now() }},
			{ends(1, End{}), func() {}},
			{goes(1), func() { want.Runner, want.Used = 0, now() }},
			{goes(1), func() {}}, // it is seen again
			{adds(renamed), func() {}},
			{takes(1, "second", &name), func() { want.Runner, want.Used, want.Place.URL = 2, now(), renamed.Place.URL }},
			{measures(name, 0), func() { want.Bytes, want.Measured = 0, now() }},
			{retiresVolume(name), func() { want.Leaving = true }},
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
		name := func(number int) string { return fmt.Sprintf("runpool-cache-%s-%d", s.Instance(), number) }
		for _, step := range []func(*Tx) error{readies(1), orders(1), ends(1, End{}), leaves(1)} {
			update(t.T, s, step)
			same(t.T, "while both are taken, the next one has", nextOf(t.T, s, 1), name(3))
		}
		for _, last := range []struct {
			runner int64
			volume string
		}{{1, one}, {2, two}} {
			t.pass(time.Minute)
			update(t.T, s, inOrder(ends(last.runner, End{}), goes(last.runner)))
			same(t.T, "once a runner is gone, the next one has", nextOf(t.T, s, 1), last.volume)
		}
		have := volumes(t.T, s)
		same(t.T, "the volumes, by their last use", []string{have[0].Name, have[1].Name}, []string{one, two})
		update(t.T, s, takes(1, "three", &two))
		same(t.T, "beside the one that is taken, the next one has", nextOf(t.T, s, 1), one)
		if err := s.Update(t.Context(), func(tx *Tx) error { _, err := tx.TakeVolume(3); return err }); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("a runner that has one takes another: %v", err)
		}
	})
}

// TestAVolumeIsOfOneRepository, by the server and the number there. Two sets of it
// share its volumes, and what serves more than one has none.
func TestAVolumeIsOfOneRepository(t *testing.T) {
	s := caching(t)
	var volume string
	another := ofRepository("71")
	another.Profile = "large"
	elsewhere := ofRepository("71")
	elsewhere.Place.Server = "github.example.com"
	update(t, s, inOrder(takes(1, "first", &volume), ends(1, End{}), goes(1),
		adds(another), adds(ofRepository("72")), adds(elsewhere), adds(wanted)))
	before := volumes(t, s)
	if have := nextOf(t, s, 2); have != volume {
		t.Errorf("another set of the repository gets %s; want %s", have, volume)
	}
	for set, what := range map[int64]string{3: "another repository", 4: "another server"} {
		if have := nextOf(t, s, set); have == volume {
			t.Errorf("%s gets %s too", what, have)
		}
	}
	shared := forJob("of an organization")
	shared.Set = 5
	for _, n := range []NewRunner{shared, forProof("of no set")} {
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

// TestAWordReachesOneVolumeAlone, and not the one beside it.
func TestAWordReachesOneVolumeAlone(t *testing.T) {
	s := caching(t)
	var volume, other string
	update(t, s, inOrder(takes(1, "first", &volume), takes(1, "second", &other)))
	update(t, s, measures(other, 5e9))
	before := volumes(t, s)[1:]
	update(t, s, inOrder(measures(volume, 1), retiresVolume(volume), ends(1, End{}), goes(1), forgetsVolume(volume)))
	same(t, "the other volume", volumes(t, s), before)
}

// TestARunnerTakesItsVolumeBeforeItsContainers, which cannot get one later. One
// that is gone would hold it for ever.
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
	for _, step := range []func(*Tx) error{readies(1), orders(1), ends(1, End{}), goes(1)} {
		update(t, s, step)
		refused(ErrWrongState)
	}
}

// TestAVolumeThatLeavesIsGivenToNobody, or a runner would get one that the engine
// is about to remove. The runner that has it keeps it.
func TestAVolumeThatLeavesIsGivenToNobody(t *testing.T) {
	s := caching(t)
	var volume string
	stays := func(what string, runner int64, leaving bool) {
		t.Helper()
		update(t, s, func(tx *Tx) error { // the change goes on
			wants(t, tx.ForgetVolume(volume), ErrWrongState)
			return nil
		})
		have := volumes(t, s)
		if len(have) != 1 || have[0].Name != volume || have[0].Runner != runner || have[0].Leaving != leaving {
			t.Errorf("%s: there are %+v", what, have)
		}
	}
	update(t, s, inOrder(takes(1, "first", &volume), ends(1, End{})))
	stays("taken", 1, false)
	update(t, s, goes(1))
	stays("free", 0, false)
	update(t, s, inOrder(takes(1, "second", &volume), retiresVolume(volume)))
	stays("taken, and it leaves", 2, true)
	update(t, s, inOrder(ends(2, End{}), goes(2)))
	if have := nextOf(t, s, 1); have == volume {
		t.Errorf("one that leaves is given once it is free: %s", have)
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
