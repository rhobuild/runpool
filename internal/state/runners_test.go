// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

var large = Resources{NanoCPUs: 64e9, MemoryBytes: 256 << 30, SwapBytes: 64 << 30}

// forJob is a runner of the first scale set of a store, in the first image.
func forJob(name string) NewRunner {
	return NewRunner{Name: name, Purpose: ForJob, ScaleSetID: 1, ImageReference: java, ImageDigest: "1",
		Size: Resources{NanoCPUs: 2e9, MemoryBytes: 4 << 30, SwapBytes: 1 << 30}}
}

// forProbe is one that is of no scale set.
func forProbe(name string) NewRunner {
	n := forJob(name)
	n.Purpose, n.ScaleSetID, n.Profile = ForProbe, 0, "standard"
	return n
}

func starts(n NewRunner) func(*Tx) error {
	return func(tx *Tx) error { _, err := tx.AddRunner(n, large); return err }
}

// serving gives a store with an image and a scale set that serves, which is the first.
func serving(t *testing.T) *Store {
	t.Helper()
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(serves("1"), adds(wanted), made(7)))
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
	if err := s.View(t.Context(), func(v *View) (err error) { r, err = v.Runner(id); return err }); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWhatIsKnownOfARunnerIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", len(runners(t.T, s)), 0)
		wants(t.T, s.View(t.Context(), func(v *View) error { _, err := v.Runner(1); return err }), ErrNotFound)
		update(t.T, s, inOrder(serves("1"), adds(wanted), made(7)))
		want := Runner{ID: 1, Name: "first", Purpose: ForJob, ScaleSetID: 1, Profile: "standard",
			ImageReference: java, ImageDigest: "1", RunnerVersion: "2.339.1",
			Size: Resources{NanoCPUs: 2e9, MemoryBytes: 4 << 30, SwapBytes: 1 << 30}, State: RunnerCreating, CreatedAt: now()}
		update(t.T, s, func(tx *Tx) error {
			first, err := tx.AddRunner(forJob("first"), large)
			same(t.T, "a new runner", first, want)
			return err
		})
		code, stopDue := 137, now().Add(8*time.Hour)
		job := Job{Repository: "example/app", Name: "test", RunID: 123, Labels: []string{"standard", "gpu"}}
		seen := func() time.Time { return now().Add(-30 * time.Second) } // of what is told late
		for _, step := range []struct {
			do    func(*Tx) error
			known func()
		}{
			{func(tx *Tx) error { return tx.MarkRunnerProvisioned(1) }, func() { want.State, want.ProvisionedAt = RunnerProvisioned, now() }},
			{func(tx *Tx) error { return tx.MarkRunnerRegistered(1, 9, stopDue) },
				func() {
					want.State, want.RegisteredAt, want.GitHubID, want.StopDueAt = RunnerRegistered, now(), 9, stopDue
				}},
			{func(tx *Tx) error { return tx.RecordRunnerBusy(1, seen()) }, func() { want.FirstBusyAt = seen() }},
			{func(tx *Tx) error { return tx.RecordJobStarted(1, "first", job) }, func() { want.Job = job }},
			{func(tx *Tx) error { return tx.SetGatewayError(1, "it does not answer", seen()) },
				func() { want.GatewayError, want.GatewayErrorSince = "it does not answer", seen() }},
			{func(tx *Tx) error {
				return tx.MarkRunnerFinished(1, End{At: seen(), ExitCode: &code, StopReason: "job_timeout"})
			},
				func() {
					want.State, want.FinishedAt, want.ExitCode, want.StopReason = RunnerFinished, seen(), &code, "job_timeout"
				}},
			{func(tx *Tx) error { return tx.MarkRunnerRemoved(1) }, func() { want.State, want.RemovedAt = RunnerRemoved, now() }},
			{func(tx *Tx) error { return tx.RecordRunnerAbsent(1) }, func() { want.AbsentAtGitHubSince = now() }},
		} {
			t.pass(time.Minute)
			update(t.T, s, step.do)
			step.known()
			same(t.T, "then", runners(t.T, s), []Runner{want})
		}
		// What ran in an image is known also when nothing is of the image any more.
		update(t.T, s, inOrder(proposes("2"), func(tx *Tx) error {
			n := forProbe("second")
			n.ImageDigest = "2"
			return errors.Join(starts(n)(tx), tx.RetireImages(java))
		}, forgets("1")))
		closed(t.T, s)
		have := runners(t.T, enter(t.T, OpenReadOnly, dir))
		if len(have) != 2 || have[1].ID != 2 || have[1].Purpose != ForProbe || have[1].ScaleSetID != 0 {
			t.Fatalf("there are %+v; want two, the oldest first", have)
		}
		same(t.T, "and after it was closed", have[0], want)
	})
}

// TestARunnerHoldsItsPlaceUntilItIsRemoved, in each state and also a probe, since
// its containers are there until then.
func TestARunnerHoldsItsPlaceUntilItIsRemoved(t *testing.T) {
	s := serving(t)
	size := forJob("").Size
	two := Resources{NanoCPUs: 2 * size.NanoCPUs, MemoryBytes: 2 * size.MemoryBytes, SwapBytes: 2 * size.SwapBytes}
	adds := func(n NewRunner, room Resources, want error) {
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
	adds(forProbe("probe"), two, nil)
	adds(forJob("job"), two, nil)
	for _, step := range []func(*Tx) error{provisions(1), finishes(1, End{}), provisions(2), registers(2), finishes(2, End{})} {
		adds(forJob("another"), two, ErrNoRoom)
		update(t, s, step)
	}
	adds(forJob("another"), two, ErrNoRoom)
	adds(forProbe("another probe"), two, ErrNoRoom)
	// Each part is the sum of its own, so one that lacks is enough.
	adds(forJob("another"), Resources{NanoCPUs: two.NanoCPUs, MemoryBytes: large.MemoryBytes, SwapBytes: large.SwapBytes}, ErrNoRoom)
	adds(forJob("another"), Resources{NanoCPUs: large.NanoCPUs, MemoryBytes: two.MemoryBytes, SwapBytes: large.SwapBytes}, ErrNoRoom)
	adds(forJob("another"), Resources{NanoCPUs: large.NanoCPUs, MemoryBytes: large.MemoryBytes, SwapBytes: two.SwapBytes}, ErrNoRoom)
	update(t, s, removes(1))
	adds(forJob("another"), two, nil)
	adds(forJob("one more"), two, ErrNoRoom)
}

// TestEachPartOfASizeHasToFit, and a part that a size does not ask for limits
// nobody.
func TestEachPartOfASizeHasToFit(t *testing.T) {
	size := Resources{NanoCPUs: 2, MemoryBytes: 20, SwapBytes: 200}
	for name, one := range map[string]struct {
		size, taken, room Resources
		fits              bool
	}{
		"the whole machine":          {size, Resources{}, size, true},
		"what is left of it":         {size, size, Resources{NanoCPUs: 4, MemoryBytes: 40, SwapBytes: 400}, true},
		"too few processors":         {size, size, Resources{NanoCPUs: 3, MemoryBytes: 40, SwapBytes: 400}, false},
		"too little memory":          {size, size, Resources{NanoCPUs: 4, MemoryBytes: 39, SwapBytes: 400}, false},
		"too little swap":            {size, size, Resources{NanoCPUs: 4, MemoryBytes: 40, SwapBytes: 399}, false},
		"no swap, of less than none": {Resources{NanoCPUs: 2, MemoryBytes: 20}, size, Resources{NanoCPUs: 4, MemoryBytes: 40, SwapBytes: 100}, true},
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
	update(t, s, inOrder(proposes("0"), proposes("2"), starts(forJob("the first"))))
	for name, one := range map[string]struct {
		change func(*NewRunner)
		want   error
	}{
		"no name":                          {func(n *NewRunner) { n.Name = "" }, nil},
		"a name twice":                     {func(n *NewRunner) { n.Name = "the first" }, nil},
		"no purpose":                       {func(n *NewRunner) { n.Purpose = "" }, nil},
		"another purpose":                  {func(n *NewRunner) { n.Purpose = "another" }, nil},
		"a profile beside that of its set": {func(n *NewRunner) { n.Profile = "standard" }, nil},
		"a probe with a profile beside that of its set": {func(n *NewRunner) { n.Purpose, n.Profile = ForProbe, "standard" }, nil},
		"a probe of no set and no profile":              {func(n *NewRunner) { n.Purpose, n.ScaleSetID = ForProbe, 0 }, nil},
		"no image":                                      {func(n *NewRunner) { n.ImageDigest = "" }, ErrNotFound},
		"the image of another name":                     {func(n *NewRunner) { n.ImageReference = github }, ErrNotFound},
		"an image that is retiring":                     {func(n *NewRunner) { n.ImageDigest = "0" }, ErrWrongState},
		"a probe in one that is retiring":               {func(n *NewRunner) { n.ImageDigest, n.Purpose = "0", ForProbe }, ErrWrongState},
		"a job in one that waits for its check":         {func(n *NewRunner) { n.ImageDigest = "2" }, ErrWrongState},
		"no processor":                                  {func(n *NewRunner) { n.Size.NanoCPUs = 0 }, nil},
		"no memory":                                     {func(n *NewRunner) { n.Size.MemoryBytes = 0 }, nil},
		"less than none":                                {func(n *NewRunner) { n.Size.SwapBytes = -1 }, nil},
		"no set":                                        {func(n *NewRunner) { n.ScaleSetID = 0 }, ErrNotFound},
		"another set":                                   {func(n *NewRunner) { n.ScaleSetID = 2 }, ErrNotFound},
		"a set of a probe":                              {func(n *NewRunner) { n.ScaleSetID, n.Purpose = 2, ForProbe }, ErrNotFound},
	} {
		n := forJob("a runner")
		one.change(&n)
		update(t, s, func(tx *Tx) error { // the change goes on
			if r, err := tx.AddRunner(n, large); err == nil || code(err) != 0 || !errors.Is(err, one.want) && one.want != nil {
				t.Errorf("%s: %+v, and %v", name, r, err)
			}
			return nil
		})
	}
	same(t, "the runners", len(runners(t, s)), 1)
}

// TestAnImageThatMayServeHasRunners: a check needs a probe in an image that waits or that
// failed, and a job that was decided before another image came goes on in the former.
func TestAnImageThatMayServeHasRunners(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), serves("1"), serves("2"), proposes("3")))
	have := func(when string, states map[string]ImageState) {
		t.Helper()
		stand(t, s, when, states)
		for digest, state := range states {
			for _, n := range []NewRunner{forProbe("a probe"), forJob("a job")} {
				n.Name, n.ImageDigest = fmt.Sprintf("%s in one that is %s, %s", n.Name, state, when), digest
				if n.Purpose == ForProbe || state != ImageCandidate {
					update(t, s, starts(n))
				}
			}
		}
	}
	have("at first", map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent, "3": ImageCandidate})
	update(t, s, goesBack("2"))
	have("once the second failed", map[string]ImageState{"1": ImageCurrent, "2": ImageFailed, "3": ImageCandidate})
}

// TestARunnerHasANameOfItsOwn, whoever writes its row, or the word of one would be taken
// for that of another.
func TestARunnerHasANameOfItsOwn(t *testing.T) {
	s := serving(t)
	update(t, s, starts(forJob("first")))
	if err := s.Update(t.Context(), func(tx *Tx) error {
		row, err := tx.q.Runner(tx.ctx, 1)
		if err != nil {
			return err
		}
		row.ID = 2
		return tx.saveRunner(row)
	}); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		t.Errorf("another row has its name: %v", err)
	}
}
