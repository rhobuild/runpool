// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// wanted is a scale set of an organization, as the configuration asks for it.
var wanted = NewScaleSet{
	Target:      Target{Server: "github.com", Scope: address.Organization, GitHubID: 41, URL: "https://github.com/example"},
	RunnerGroup: RunnerGroup{GitHubID: 3, Name: "builders"},
	Profile:     "standard", Architecture: "x64", Labels: []string{"linux", "gpu"},
}

// but is the wanted set with something else in it.
func but(change func(*NewScaleSet)) NewScaleSet {
	n := wanted
	change(&n)
	return n
}

func adds(n NewScaleSet) func(*Tx) error {
	return func(tx *Tx) error { _, err := tx.EnsureScaleSet(n); return err }
}

// ensures gives the set that the store has for what is wanted.
func ensures(t *testing.T, s *Store, n NewScaleSet) (set ScaleSet) {
	t.Helper()
	update(t, s, func(tx *Tx) (err error) { set, err = tx.EnsureScaleSet(n); return err })
	return set
}

func sets(t *testing.T, s *Store) (all []ScaleSet) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { all, err = v.ScaleSets(); return err }); err != nil {
		t.Fatal(err)
	}
	return all
}

// The steps of the first set of a store.
func made(githubID int) func(*Tx) error {
	return func(tx *Tx) error { return tx.MarkScaleSetServing(1, githubID) }
}

func failsSet(code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.FailScaleSet(1, code, text) }
}

func failsMadeOtherwise(githubID int, code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.FailScaleSetMadeOtherwise(1, githubID, code, text) }
}

func errs(code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.SetScaleSetError(1, code, text) }
}

func clears(tx *Tx) error    { return tx.ClearScaleSetError(1) }
func retires(tx *Tx) error   { return tx.RetireScaleSet(1) }
func isRetired(tx *Tx) error { return tx.MarkScaleSetRetired(1) }

func TestWhatIsKnownOfASetIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", len(sets(t.T, s)), 0)
		first := ensures(t.T, s, wanted)
		want := ScaleSet{
			ID: 1, Name: "standard.x64." + s.Instance() + "-1",
			Target: wanted.Target, RunnerGroup: wanted.RunnerGroup,
			Profile: "standard", Architecture: "x64", Labels: []Label{{Name: "standard"}, {Name: "gpu"}, {Name: "linux"}},
			State: ScaleSetCreating, StateChangedAt: now(),
		}
		same(t.T, "a new set", first, want)
		t.pass(time.Minute)
		update(t.T, s, made(7))
		want.GitHubID, want.State, want.StateChangedAt = 7, ScaleSetServing, now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordContact(1) })
		want.LastContactAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordAssignedJobs(1, 4, now()) })
		want.AssignedJobs, want.AssignedJobsCountedAt = 4, now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordRequestedLabels(1, []string{"gpu"}, now()) })
		want.Labels[1].LastRequestedAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { _, err := tx.RecordStartFailure(1, time.Hour); return err })
		want.ConsecutiveStartFailures, want.StartFailingSince, want.StartRetryAt = 1, now(), now().Add(time.Hour)
		t.pass(time.Minute)
		update(t.T, s, errs("credential_refused", "GitHub answers 401"))
		want.ErrorInfo = ErrorInfo{Code: "credential_refused", Message: "GitHub answers 401", Since: now()}
		update(t.T, s, adds(ofRepository(wanted.Target.GitHubID)))
		closed(t.T, s)
		have := sets(t.T, enter(t.T, OpenReadOnly, dir))
		if len(have) != 2 || have[1].ID != 2 {
			t.Fatalf("there are %+v; want two, the oldest first", have)
		}
		same(t.T, "and after it was closed", have[0], want)
	})
}

// TestTheRowIsThereBeforeTheSet: an answer of GitHub that was lost left a set
// there, which is found again by the name that is here.
func TestTheRowIsThereBeforeTheSet(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	before := ensures(t, s, wanted)
	closed(t, s)
	s = enter(t, Open, dir)
	same(t, "the same is wanted after a restart", ensures(t, s, wanted), before)
	same(t, "the sets", sets(t, s), []ScaleSet{before})
}

func TestLabelsInAnotherOrderAreTheSameSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	before := ensures(t, s, wanted)
	for name, asked := range map[string][]string{
		"in another order":         {"gpu", "linux"},
		"in other capitals":        {"Linux", "GPU"},
		"one of them twice":        {"linux", "gpu", "Linux"},
		"with the profile's name":  {"Standard", "linux", "gpu"},
		"in the order of capitals": {"gpu", "Linux"},
	} {
		given := slices.Clone(asked)
		same(t, name, ensures(t, s, but(func(n *NewScaleSet) { n.Labels = asked })), before)
		same(t, name+", what was given", asked, given)
	}
	same(t, "a profile in other capitals", ensures(t, s, but(func(n *NewScaleSet) { n.Profile = "Standard" })), before)
	same(t, "the sets", sets(t, s), []ScaleSet{before})
	other := ensures(t, s, but(func(n *NewScaleSet) { n.Profile, n.Labels = "Large", []string{"Linux", "GPU", "linux"} }))
	same(t, "a new set, as it is first written", other.Labels, []Label{{Name: "Large"}, {Name: "GPU"}, {Name: "Linux"}})
}

// TestWhatIsWantedHasOneRow, whoever writes it, and each row a name of its own.
func TestWhatIsWantedHasOneRow(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	for name, change := range map[string]func(*sqlitedb.ScaleSet){
		"the same set":  func(row *sqlitedb.ScaleSet) { row.Name = "another" },
		"the same name": func(row *sqlitedb.ScaleSet) { row.Profile = "another" },
	} {
		if err := s.Update(t.Context(), func(tx *Tx) error {
			row, err := tx.scaleSet(1)
			if err != nil {
				return err
			}
			row.ID = 2
			change(&row)
			return tx.saveScaleSet(row)
		}); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("%s, in another row: %v", name, err)
		}
	}
}

// TestAnotherMachineReadsWhoseASetIs, with the instance as a store makes it.
func TestAnotherMachineReadsWhoseASetIs(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	set := ensures(t, s, wanted)
	want := labels.Name{Profile: "standard", Architecture: labels.X64, Instance: s.Instance(), Number: 1}
	if name, ok := labels.ParseName(set.Name); !ok || name != want {
		t.Errorf("%s is read as %+v, %t; want %+v", set.Name, name, ok, want)
	}
}

// TestASetHasANameThatIsRead, or another machine would count it as one of
// somebody else.
func TestASetHasANameThatIsRead(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for name, change := range map[string]func(*NewScaleSet){
		"the architecture of Go":      func(n *NewScaleSet) { n.Architecture = "amd64" },
		"no architecture":             func(n *NewScaleSet) { n.Architecture = "" },
		"no profile":                  func(n *NewScaleSet) { n.Profile = "" },
		"a profile with a space":      func(n *NewScaleSet) { n.Profile = "two words" },
		"an architecture in capitals": func(n *NewScaleSet) { n.Architecture = "X64" },
		"no runner group":             func(n *NewScaleSet) { n.RunnerGroup.GitHubID = 0 },
	} {
		n := wanted
		change(&n)
		update(t, s, func(tx *Tx) error { // the change goes on
			if set, err := tx.EnsureScaleSet(n); err == nil {
				t.Errorf("%s: it is called %s", name, set.Name)
			}
			return nil
		})
	}
	same(t, "the scale sets", len(sets(t, s)), 0)
	same(t, "the targets", targetRows(t, s), 0)
	same(t, "the first one", ensures(t, s, wanted).ID, 1)
}

// TestACountIsNoContact, and a contact brings no count.
func TestACountIsNoContact(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(adds(wanted), made(7), func(tx *Tx) error { return errors.Join(tx.RecordContact(1), tx.RecordAssignedJobs(1, 5, now())) }))
		want := sets(t.T, s)[0]
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordAssignedJobs(1, 0, now()) })
		want.AssignedJobs, want.AssignedJobsCountedAt = 0, now()
		same(t.T, "a count", sets(t.T, s)[0], want)
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordContact(1) })
		want.LastContactAt = now()
		same(t.T, "a contact", sets(t.T, s)[0], want)
		update(t.T, s, func(tx *Tx) error { // the change goes on
			if tx.RecordAssignedJobs(1, -1, now()) == nil {
				t.Error("it has less than no jobs")
			}
			if tx.RecordAssignedJobs(1, 2, time.Time{}) == nil {
				t.Error("it has jobs that were counted at no moment")
			}
			return nil
		})
		same(t.T, "a count of less than none, or of no moment", sets(t.T, s)[0], want)
	})
}

// TestTheLaterCountStays, whichever is written last: a message may come while what the runners
// showed is still to be written. A count that is to come would else hide each one until then.
func TestTheLaterCountStays(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		t.pass(time.Hour)
		for _, count := range []struct {
			what  string
			jobs  int
			at    time.Duration // from now on
			stays bool
		}{
			{"the first", 3, -time.Minute, true},
			{"one of before it", 0, -time.Minute - time.Millisecond, false},
			{"a greater one of its moment", 4, -time.Minute, true},
			{"a lower one of its moment", 2, -time.Minute, false},
			{"a later one", 0, -time.Second, true},
			{"one of a clock that is put back then", 5, time.Hour, true},
			{"one of now", 2, 0, true},
		} {
			want := sets(t.T, s)[0]
			if count.stays {
				want.AssignedJobs, want.AssignedJobsCountedAt = count.jobs, now().Add(count.at)
			}
			update(t.T, s, func(tx *Tx) error { return tx.RecordAssignedJobs(1, count.jobs, now().Add(count.at)) })
			same(t.T, count.what, sets(t.T, s)[0], want)
		}
	})
}

func TestTheStartsThatFailInARowAreCounted(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		update(t.T, s, adds(but(func(n *NewScaleSet) { n.Profile = "large" })))
		other := sets(t.T, s)[1]
		fails := func(want int) {
			t.Helper()
			t.pass(time.Minute)
			update(t.T, s, func(tx *Tx) error {
				failures, err := tx.RecordStartFailure(1, time.Hour)
				same(t.T, "the failures", failures, want)
				return err
			})
			have := sets(t.T, s)[0]
			same(t.T, "the failures that stay", have.ConsecutiveStartFailures, want)
			same(t.T, "since when", have.StartFailingSince, now().Add(-time.Duration(want-1)*time.Minute))
			same(t.T, "when it is tried again", have.StartRetryAt, now().Add(time.Hour))
		}
		fails(1)
		fails(2)
		update(t.T, s, func(tx *Tx) error { return tx.RecordStart(1) })
		if have := sets(t.T, s)[0]; have.ConsecutiveStartFailures != 0 || !have.StartFailingSince.IsZero() || !have.StartRetryAt.IsZero() {
			t.Errorf("after one that worked it has %d since %s, and waits until %s",
				have.ConsecutiveStartFailures, have.StartFailingSince, have.StartRetryAt)
		}
		fails(1)
		same(t.T, "the other set", sets(t.T, s)[1], other)
	})
}

// TestTheLabelsOfASetSayWhenTheyWereRequested for the last time: by them an operator knows
// whether anybody still asks for a word. A job has labels of its own too, which would be in the
// row for ever.
func TestTheLabelsOfASetSayWhenTheyWereRequested(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		requests := func(what string, at time.Time, words []string, standard, gpu time.Time) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error { return tx.RecordRequestedLabels(1, words, at) })
			same(t.T, what, sets(t.T, s)[0].Labels, []Label{{"standard", standard}, {"gpu", gpu}, {Name: "linux"}})
		}
		t.pass(time.Hour)
		first := now().Add(-time.Minute)
		requests("a job", first.Add(time.Microsecond).Local(), []string{"GPU", "standard"}, first, first)
		requests("one of before it", first.Add(-time.Minute), []string{"gpu", "standard"}, first, first)
		requests("one that has labels of its own", now(), []string{"self-hosted", "Standard"}, now(), first)
		t.pass(time.Minute)
		requests("one with no moment", time.Time{}, []string{"standard"}, now(), first)
		t.pass(time.Minute)
		requests("one that is to come", now().Add(time.Hour), []string{"standard"}, now(), first)
		if err := s.View(t.Context(), func(v *View) error {
			row, err := v.q.ScaleSet(v.ctx, 1)
			if strings.Contains(row.LabelsLastRequestedAtJSON, "self-hosted") {
				t.Errorf("it keeps %s", row.LabelsLastRequestedAtJSON)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	})
}
