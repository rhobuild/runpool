// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

const (
	aDay    = 24 * time.Hour
	kept    = 90 * aDay // the age at which the history ends here
	nowhere = 15 * aDay // after which GitHub has no runner of a target that is gone
	apart   = 4 * aDay  // from one day of work to the next, so a year has 93 of them
	late    = 92
	early   = late - 8*7 // past the age, so the history ends as fast as it grows
)

// year is a store and what a controller knows of it. It has the same week of work
// again and again: all that is made in it is new, and as much as in the one before.
type year struct {
	s      *Store
	day    int      // of work
	serves ScaleSet // since the last Monday, by the label of that week
	image  string   // the current one, by its digest
	made   uint32
}

// TestAYearKeepsItsSize compares two days with eight weeks of work between them.
// No number in a text has a digit more in the second one, so whatever grows by a
// row or a byte is seen. Each table and each text has to be of use in the year, so
// a new one that it does not know is refused.
func TestAYearKeepsItsSize(t *testing.T) {
	inBubble(t, func(t bubble) {
		y := &year{s: enter(t.T, Open, t.TempDir())}
		// The size is judged, and not what a power cut leaves. The names of the scale
		// sets have their number, which begins here with all its digits.
		if _, err := y.s.db.Exec("PRAGMA synchronous = OFF; UPDATE host SET highest_scale_set_id = 100"); err != nil {
			t.Fatal(err)
		}
		var before map[string]int
		for y.day = range late + 1 {
			update(t.T, y.s, inOrder(y.machine, y.images, y.sets, y.runners, y.target, y.cleans, goesBy(kept)))
			if y.day == early {
				before = weighs(t.T, y.s)
			}
			t.pass(apart)
		}
		after := weighs(t.T, y.s)
		for what, now := range after {
			if what != pages && now > before[what] {
				t.Errorf("%s: %d on day %d, and %d on day %d", what, before[what], early, now, late)
			}
		}
		// As many rows may take a page or two more, by where their names fall.
		if after[pages] > before[pages]+2 {
			t.Errorf("the file has %d pages on day %d, and %d on day %d", before[pages], early, after[pages], late)
		}
	})
}

const pages = "the pages of the file"

// weighs gives the rows of each table, the bytes of each text, and the pages of
// the file.
func weighs(t *testing.T, s *Store) map[string]int {
	t.Helper()
	have := map[string]int{}
	ask := func(what, question string) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(question).Scan(&n); err != nil {
			t.Fatal(err)
		}
		have[what] = n
		return n
	}
	for _, c := range columns(t, s) {
		if ask("the rows of "+c.table, "SELECT count(*) FROM "+c.table) == 0 {
			t.Errorf("the year has no row of %s, so nobody knows whether it grows", c.table)
		}
		if c.kind != "TEXT" {
			continue
		}
		if c.written(t, s) == 0 {
			t.Errorf("the year writes nothing in %s.%s, so nobody knows whether it grows", c.table, c.name)
		}
		ask("the bytes of "+c.table+"."+c.name, fmt.Sprintf("SELECT coalesce(sum(octet_length(%s)), 0) FROM %s", c.name, c.table))
	}
	ask(pages, "PRAGMA page_count")
	return have
}

// machine is what is known of the machine, each Sunday, when all goes well and
// then nothing does.
func (y *year) machine(tx *Tx) error {
	if y.day%7 != 6 {
		return nil
	}
	unserved := []UnservedTarget{{URL: fmt.Sprintf("https://github.com/example/app-%03d", y.day),
		ErrorInfo: ErrorInfo{Code: "credential_refused", Message: "GitHub answers 401"}}}
	return errors.Join(tx.RecordDisks(disks), tx.RecordDisksError("the disk does not answer"),
		tx.RecordHostCIDRs(hostCIDRs), tx.RecordEngine(engine), tx.RecordIsolationCheck("userns", nil, nil),
		tx.RecordIsolationCheck("userns", []string{"udp over IPv6"}, []string{"memory"}),
		tx.OpenAdmission(), tx.CloseAdmission("disk_low", "10 GiB are free"),
		tx.RecordUnservedTargets(nil), tx.RecordUnservedTargets(unserved),
		tx.RecordHeartbeat(LoopDisk, ""), tx.RecordHeartbeat(LoopDisk, "the disk does not answer"))
}

// sets has one of an enterprise that stays all the year, and beside it one whose labels
// change each Monday, so another one serves in its place. Each week jobs ask by a new
// word.
func (y *year) sets(tx *Tx) error {
	if y.day%7 != 0 {
		return nil
	}
	if y.day > 0 {
		if err := tx.RetireScaleSet(y.serves.ID); err != nil {
			return err
		}
	}
	word := fmt.Sprintf("week-%02d", y.day/7)
	stays, err := tx.EnsureScaleSet(ofEnterprise("example"))
	if err != nil {
		return err
	}
	if y.serves, err = tx.EnsureScaleSet(but(func(n *NewScaleSet) { n.Labels = []string{word} })); err != nil {
		return err
	}
	if y.day == 0 {
		err = tx.MarkScaleSetServing(stays.ID, 7)
	}
	return errors.Join(err, tx.MarkScaleSetServing(y.serves.ID, 100+y.day),
		tx.RecordRequestedLabels(stays.ID, []string{"gpu", word}, tx.now), tx.RecordRequestedLabels(y.serves.ID, []string{"gpu", word}, tx.now))
}

// name is of the next runner. They come in no order, as if they were drawn.
func (y *year) name() string {
	y.made++
	return fmt.Sprintf("runpool-standard-b7f3-%08x", y.made*2654435761)
}

// lives makes a runner and takes it through some steps, each for its row.
func lives(tx *Tx, n NewRunner, steps ...func(int64) func(*Tx) error) error {
	r, err := tx.AddRunner(n, large)
	for _, step := range steps {
		if err == nil {
			err = step(r.ID)(tx)
		}
	}
	return err
}

func finishesWith(end End) func(int64) func(*Tx) error {
	return func(id int64) func(*Tx) error { return finishes(id, end) }
}

// runners has one each day, and each way to finish in a week.
func (y *year) runners(tx *Tx) error {
	n, code := forJob(y.name()), 1
	n.ScaleSetID, n.ImageDigest = y.serves.ID, y.image
	switch y.day % 7 {
	case 0: // GitHub never says that its job is over, and a later number has it no more
		return lives(tx, n, provisions, registers, says, finishesWith(End{}), removes, isAbsent)
	case 1:
		return errors.Join(tx.RecordContact(n.ScaleSetID), tx.RecordAssignedJobs(n.ScaleSetID, 1, tx.now), tx.RecordJobsUncounted(n.ScaleSetID, tx.now),
			tx.SetSessionError(n.ScaleSetID, "no answer came"), tx.SetRunnerError(n.ScaleSetID, "GitHub answers 500", time.Minute),
			lives(tx, n, finishesWith(End{}), removes))
	case 2:
		return lives(tx, n, provisions, registers, finishesWith(End{NoJob: true}), removes, isAbsent)
	case 3:
		n.Purpose, n.ScaleSetID, n.Profile = ForProbe, 0, "standard"
		return lives(tx, n, provisions, finishesWith(End{}), removes)
	}
	job := Job{Repository: "example/app", Name: "test", RunID: 12_345_678_000 + int64(y.day), Labels: []string{"gpu"}, Result: "failed"}
	return lives(tx, n, provisions, registers, says,
		func(id int64) func(*Tx) error {
			return func(tx *Tx) error { return tx.SetGatewayError(id, "no answer", tx.now) }
		},
		func(int64) func(*Tx) error {
			return func(tx *Tx) error {
				return errors.Join(tx.RecordJobStarted(n.ScaleSetID, n.Name, job), tx.RecordJobCompleted(n.ScaleSetID, n.Name, job))
			}
		},
		finishesWith(End{ExitCode: &code, StopReason: "job_timeout"}), removes, isAbsent)
}

// target serves a repository each Monday, with a cache volume, which is deleted at
// GitHub before its runner is.
func (y *year) target(tx *Tx) error {
	if y.day%7 != 0 {
		return nil
	}
	set, err := tx.EnsureScaleSet(ofRepository(9000 + int64(y.day)))
	if err != nil {
		return err
	}
	n := forJob(y.name())
	n.ScaleSetID, n.ImageDigest = set.ID, y.image
	caches := func(id int64) func(*Tx) error {
		return func(tx *Tx) error {
			volume, err := tx.TakeVolume(id)
			return errors.Join(err, tx.RecordVolumeSize(volume, 5e9))
		}
	}
	return errors.Join(tx.MarkScaleSetServing(set.ID, 7), lives(tx, n, caches, provisions, registers, finishesWith(End{}), removes),
		tx.RetireScaleSet(set.ID), tx.SetScaleSetError(set.ID, "scale_set_orphaned", "GitHub does not know the target"))
}

// images has a tag that moves each day, on Tuesdays to an image that is bad. On
// Fridays the file names one more, which it does not the next day.
func (y *year) images(tx *Tx) error {
	digest, other := fmt.Sprintf("sha256:%064x", y.day), fmt.Sprintf("ghcr.io/example/other:%03d", y.day)
	switch y.day % 7 {
	case 1:
		return inOrder(proposes(digest), failsImage(digest, "isolation_check_failed"))(tx)
	case 4:
		if err := errors.Join(tx.ProposeImage(NewImage{Reference: other, Digest: digest, RunnerVersion: "2.339.1", RunnerPublishedAt: tx.now}), tx.RetireImages(other)); err != nil {
			return err
		}
	}
	y.image = digest
	return inOrder(serves(digest), finishesJob(digest), func(tx *Tx) error { return tx.RecordRunnerEOL("2.339.1", tx.now, EOLFromRunpool) })(tx)
}

// cleans ends what is retiring, and what nobody uses any more. Where GitHub answers,
// it is known by then to have no runner of a set. Where the target of the set is gone
// nobody says so, and only time tells.
func (y *year) cleans(tx *Tx) error {
	long := tx.now.Add(-nowhere)
	open, err := tx.Runners()
	for _, r := range open {
		if r.State == RunnerRemoved && r.AbsentAtGitHubSince.IsZero() && !r.RemovedAt.After(long) {
			err = errors.Join(err, tx.RecordRunnerAbsent(r.ID))
		}
	}
	all, failed := tx.ScaleSets()
	for _, set := range all {
		if set.State == ScaleSetRetiring && (set.Code == "" || !set.Since.After(long)) {
			failed = errors.Join(failed, tx.MarkScaleSetRetired(set.ID))
		}
	}
	was, lost := tx.Images()
	for _, i := range was {
		if i.State == ImageRetiring {
			lost = errors.Join(lost, tx.ForgetImage(i.Reference, i.Digest))
		}
	}
	have, missed := tx.Volumes()
	for _, v := range have {
		if v.RunnerID == 0 && !v.LastUsedAt.After(long) {
			missed = errors.Join(missed, tx.RetireVolume(v.Name), tx.ForgetVolume(v.Name))
		}
	}
	return errors.Join(err, failed, lost, missed)
}
