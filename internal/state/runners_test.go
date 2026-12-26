// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

var large = Size{CPU: 64e9, Memory: 256 << 30, Swap: 64 << 30}

// forJob is a runner of the first set of a store.
func forJob(name string) NewRunner {
	return NewRunner{Name: name, Purpose: ForJob, Set: 1, Profile: "standard", Image: "sha256:1",
		Size: Size{CPU: 2e9, Memory: 4 << 30, Swap: 1 << 30}}
}

// forProof is one that is of no set.
func forProof(name string) NewRunner {
	n := forJob(name)
	n.Purpose, n.Set = ForProof, 0
	return n
}

func starts(n NewRunner) func(*Tx) error {
	return func(tx *Tx) error { _, err := tx.AddRunner(n, large); return err }
}

// serving gives a store with a set that serves, which is the first.
func serving(t *testing.T) *Store {
	t.Helper()
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	return s
}

func runners(t *testing.T, s *Store) (all []Runner) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { all, err = v.Runners(); return err }); err != nil {
		t.Fatal(err)
	}
	return all
}

// keptRunner gives one by its row, also when it is over.
func keptRunner(t *testing.T, s *Store, id int64) (r Runner) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) error {
		row, err := v.q.Runner(v.ctx, id)
		if err != nil {
			return err
		}
		r, err = runnerOf(row)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWhatIsKnownOfARunnerIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", len(runners(t.T, s)), 0)
		update(t.T, s, inOrder(adds(wanted), made(7)))
		want := Runner{ID: 1, Name: "first", Purpose: ForJob, Set: 1, Profile: "standard", Image: "sha256:1",
			Size: Size{CPU: 2e9, Memory: 4 << 30, Swap: 1 << 30}, State: RunnerCreating, Created: now()}
		update(t.T, s, func(tx *Tx) error {
			first, err := tx.AddRunner(forJob("first"), large)
			same(t.T, "a new runner", first, want)
			return err
		})
		code, deadline := 137, now().Add(8*time.Hour)
		job := Job{Repository: "example/app", Name: "test", Run: 123, Labels: []string{"standard", "gpu"}}
		for _, step := range []struct {
			do    func(*Tx) error
			known func()
		}{
			{func(tx *Tx) error { return tx.RunnerReady(1) }, func() { want.State, want.Ready = RunnerReady, now() }},
			{func(tx *Tx) error { return tx.RunnerOrdered(1, 9, deadline) },
				func() { want.State, want.Ordered, want.Number, want.Deadline = RunnerOrdered, now(), 9, deadline }},
			{func(tx *Tx) error { return tx.RunnerBusy(1) }, func() { want.Busy = now() }},
			{func(tx *Tx) error { return tx.JobStarted("first", job) }, func() { want.Job = job }},
			{func(tx *Tx) error { return tx.GatewayFailed(1, "it does not answer") },
				func() { want.GatewayError, want.GatewaySince = "it does not answer", now() }},
			{func(tx *Tx) error { return tx.RunnerEnded(1, End{Exit: &code, Outcome: "job_timeout"}) },
				func() { want.State, want.Ended, want.Exit, want.Outcome = RunnerEnded, now(), &code, "job_timeout" }},
			{func(tx *Tx) error { return tx.RunnerGone(1) }, func() { want.State, want.Gone = RunnerGone, now() }},
			{func(tx *Tx) error { return tx.RunnerLeft(1) }, func() { want.Left = now() }},
		} {
			t.pass(time.Minute)
			update(t.T, s, step.do)
			step.known()
			same(t.T, "then", runners(t.T, s), []Runner{want})
		}
		update(t.T, s, starts(forProof("second")))
		closed(t.T, s)
		have := runners(t.T, enter(t.T, OpenReadOnly, dir))
		if len(have) != 2 || have[1].ID != 2 || have[1].Purpose != ForProof || have[1].Set != 0 {
			t.Fatalf("there are %+v; want two, the oldest first", have)
		}
		same(t.T, "and after it was closed", have[0], want)
	})
}

// TestARunnerHoldsItsPlaceUntilItIsGone, in each state and also a proof, since its
// containers are there until then.
func TestARunnerHoldsItsPlaceUntilItIsGone(t *testing.T) {
	s := serving(t)
	size := forJob("").Size
	two := Size{CPU: 2 * size.CPU, Memory: 2 * size.Memory, Swap: 2 * size.Swap}
	adds := func(n NewRunner, room Size, want error) {
		t.Helper()
		before := runners(t, s)
		update(t, s, func(tx *Tx) error { // the change goes on
			_, err := tx.AddRunner(n, room)
			wants(t, err, want)
			return nil
		})
		if want != nil {
			same(t, "the runners", runners(t, s), before)
		}
	}
	adds(forProof("proof"), two, nil)
	adds(forJob("job"), two, nil)
	for _, step := range []func(*Tx) error{readies(1), ends(1, End{}), readies(2), orders(2), ends(2, End{})} {
		adds(forJob("another"), two, ErrNoRoom)
		update(t, s, step)
	}
	adds(forJob("another"), two, ErrNoRoom)
	adds(forProof("another proof"), two, ErrNoRoom)
	// Each part is the sum of its own, so one that lacks is enough.
	adds(forJob("another"), Size{CPU: two.CPU, Memory: large.Memory, Swap: large.Swap}, ErrNoRoom)
	adds(forJob("another"), Size{CPU: large.CPU, Memory: two.Memory, Swap: large.Swap}, ErrNoRoom)
	adds(forJob("another"), Size{CPU: large.CPU, Memory: large.Memory, Swap: two.Swap}, ErrNoRoom)
	update(t, s, goes(1))
	adds(forJob("another"), two, nil)
	adds(forJob("one more"), two, ErrNoRoom)
}

// TestEachPartOfASizeHasToFit, and a part that a size does not ask for limits
// nobody.
func TestEachPartOfASizeHasToFit(t *testing.T) {
	size := Size{CPU: 2, Memory: 20, Swap: 200}
	for name, one := range map[string]struct {
		size, taken, room Size
		fits              bool
	}{
		"the whole machine":          {size, Size{}, size, true},
		"what is left of it":         {size, size, Size{CPU: 4, Memory: 40, Swap: 400}, true},
		"too few processors":         {size, size, Size{CPU: 3, Memory: 40, Swap: 400}, false},
		"too little memory":          {size, size, Size{CPU: 4, Memory: 39, Swap: 400}, false},
		"too little swap":            {size, size, Size{CPU: 4, Memory: 40, Swap: 399}, false},
		"no swap, of less than none": {Size{CPU: 2, Memory: 20}, size, Size{CPU: 4, Memory: 40, Swap: 100}, true},
	} {
		if fits(one.size, one.taken, one.room) != one.fits {
			t.Errorf("%s: it fits is %t", name, !one.fits)
		}
	}
}

// TestARunnerSaysWhatItIs, or its row would hold no place, or a thing that nobody
// can look for.
func TestARunnerSaysWhatItIs(t *testing.T) {
	s := serving(t)
	for name, one := range map[string]struct {
		change func(*NewRunner)
		want   error
	}{
		"no name":          {func(n *NewRunner) { n.Name = "" }, nil},
		"no profile":       {func(n *NewRunner) { n.Profile = "" }, nil},
		"no image":         {func(n *NewRunner) { n.Image = "" }, nil},
		"no processor":     {func(n *NewRunner) { n.Size.CPU = 0 }, nil},
		"no memory":        {func(n *NewRunner) { n.Size.Memory = 0 }, nil},
		"less than none":   {func(n *NewRunner) { n.Size.Swap = -1 }, nil},
		"no set":           {func(n *NewRunner) { n.Set = 0 }, ErrNotFound},
		"another set":      {func(n *NewRunner) { n.Set = 2 }, ErrNotFound},
		"a set of a proof": {func(n *NewRunner) { n.Set, n.Purpose = 2, ForProof }, ErrNotFound},
	} {
		n := forJob("a runner")
		one.change(&n)
		update(t, s, func(tx *Tx) error { // the change goes on
			if r, err := tx.AddRunner(n, large); err == nil || !errors.Is(err, one.want) && one.want != nil {
				t.Errorf("%s: %+v, and %v", name, r, err)
			}
			return nil
		})
	}
	same(t, "the runners", len(runners(t, s)), 0)
}

// TestARunnerHasANameAndWordsThatAreKnown, whoever writes its row.
func TestARunnerHasANameAndWordsThatAreKnown(t *testing.T) {
	s := serving(t)
	update(t, s, starts(forJob("first")))
	for name, one := range map[string]struct {
		change func(*sqlitedb.Runner)
		want   int
	}{
		"the same name":   {func(row *sqlitedb.Runner) { row.Name = "first" }, sqlite3.SQLITE_CONSTRAINT_UNIQUE},
		"another state":   {func(row *sqlitedb.Runner) { row.State = "another" }, sqlite3.SQLITE_CONSTRAINT_CHECK},
		"another purpose": {func(row *sqlitedb.Runner) { row.Purpose = "another" }, sqlite3.SQLITE_CONSTRAINT_CHECK},
		"another set":     {func(row *sqlitedb.Runner) { row.ScaleSet = inSet(2) }, sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY},
	} {
		if err := s.Update(t.Context(), func(tx *Tx) error {
			row, err := tx.q.Runner(tx.ctx, 1)
			if err != nil {
				return err
			}
			row.ID, row.Name = 2, "second"
			one.change(&row)
			return tx.saveRunner(row)
		}); code(err) != one.want {
			t.Errorf("%s, in another row: %v", name, err)
		}
	}
}

// TestWhatIsOpenIsFoundBesideALongHistory: with 90,000 runners that are over, one
// that starts would read them all.
func TestWhatIsOpenIsFoundBesideALongHistory(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	text := contents(t, "query")["runners.sql"]
	for _, name := range []string{"OpenRunners", "Taken", "Settle"} {
		t.Run(name, func(t *testing.T) {
			_, query, _ := strings.Cut(text, "-- name: "+name+" :")
			_, query, _ = strings.Cut(query, "\n")
			query, _, _ = strings.Cut(query, ";")
			rows, err := s.db.Query("EXPLAIN QUERY PLAN " + regexp.MustCompile(`@\w+`).ReplaceAllString(query, "1"))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var plan string
			for rows.Next() {
				var id, parent, unused int
				var step string
				if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
					t.Fatal(err)
				}
				plan += step + "\n"
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(plan, "INDEX runners_open") {
				t.Errorf("it reads the whole table: %s", plan)
			}
		})
	}
}
