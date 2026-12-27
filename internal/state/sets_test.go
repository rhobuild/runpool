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
	Target:      Target{Server: "github.com", Scope: address.Organization, GitHubID: "41", URL: "https://github.com/example"},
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

func clears(tx *Tx) error  { return tx.ClearScaleSetError(1) }
func retires(tx *Tx) error { return tx.RetireScaleSet(1) }
func deletes(tx *Tx) error { return tx.ForgetScaleSet(1) }

func TestWhatIsKnownOfASetIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", len(sets(t.T, s)), 0)
		a, err := address.Parse("https://GitHub.com/Example/")
		if err != nil {
			t.Fatal(err)
		}
		first := ensures(t.T, s, but(func(n *NewScaleSet) { n.Target = TargetOf(a, "41") }))
		want := ScaleSet{
			ID: 1, Name: "standard.x64." + s.Instance() + "-1",
			Target: Target{Server: "github.com", Scope: address.Organization, GitHubID: "41", URL: a.URL}, RunnerGroup: wanted.RunnerGroup,
			Profile: "standard", Architecture: "x64", Labels: []Label{{Name: "standard"}, {Name: "gpu"}, {Name: "linux"}},
			State: ScaleSetCreating,
		}
		same(t.T, "a new set", first, want)
		update(t.T, s, made(7))
		want.GitHubID, want.State = 7, ScaleSetServing
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordContact(1) })
		want.LastContactAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordAssignedJobs(1, 4) })
		want.AssignedJobs, want.AssignedJobsCountedAt = 4, now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordRequestedLabels(1, []string{"gpu"}) })
		want.Labels[1].LastRequestedAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { _, err := tx.RecordStartFailure(1, time.Hour); return err })
		want.ConsecutiveStartFailures, want.StartRetryAt = 1, now().Add(time.Hour)
		t.pass(time.Minute)
		update(t.T, s, errs("credential_refused", "GitHub answers 401"))
		want.ErrorInfo = ErrorInfo{Code: "credential_refused", Message: "GitHub answers 401", Since: now()}
		repository, err := address.Parse("https://github.com/example/app") // of the same id
		if err != nil {
			t.Fatal(err)
		}
		update(t.T, s, adds(but(func(n *NewScaleSet) { n.Target = TargetOf(repository, "41") })))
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

// TestAnEnterpriseIsKnownByItsNameInAnyCapitals, since that is what its address
// says of it.
func TestAnEnterpriseIsKnownByItsNameInAnyCapitals(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for _, name := range []string{"example", "Example"} {
		if set := ensures(t, s, but(func(n *NewScaleSet) { n.Target.Scope, n.Target.GitHubID = address.Enterprise, name })); set.ID != 1 {
			t.Errorf("%s has the set %d; want the first", name, set.ID)
		}
	}
}

// TestWhatIsWantedHasOneRow, whoever writes it, and each row a name of its own
// and a state that is known.
func TestWhatIsWantedHasOneRow(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	for name, one := range map[string]struct {
		change func(*sqlitedb.ScaleSet)
		want   int
	}{
		"the same set":  {func(row *sqlitedb.ScaleSet) { row.Name = "another" }, sqlite3.SQLITE_CONSTRAINT_UNIQUE},
		"the same name": {func(row *sqlitedb.ScaleSet) { row.Profile = "another" }, sqlite3.SQLITE_CONSTRAINT_UNIQUE},
		"another state": {func(row *sqlitedb.ScaleSet) { row.Name, row.Profile, row.State = "another", "another", "another" }, sqlite3.SQLITE_CONSTRAINT_CHECK},
	} {
		if err := s.Update(t.Context(), func(tx *Tx) error {
			row, err := tx.scaleSet(1)
			if err != nil {
				return err
			}
			row.ID = 2
			one.change(&row)
			return tx.saveScaleSet(row)
		}); code(err) != one.want {
			t.Errorf("%s, in another row: %v", name, err)
		}
	}
}

// TestIDsRepeatBetweenTargets: what differs in one part alone is another set, and
// GitHub may give both the same id when their targets differ.
func TestIDsRepeatBetweenTargets(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	first := ensures(t, s, wanted)
	update(t, s, made(7))
	count := 1
	for name, one := range map[string]struct {
		change      func(*NewScaleSet)
		otherTarget bool
	}{
		"server":       {func(n *NewScaleSet) { n.Target.Server = "ghe.example.com" }, true},
		"scope":        {func(n *NewScaleSet) { n.Target.Scope = address.Repository }, true},
		"id":           {func(n *NewScaleSet) { n.Target.GitHubID = "42" }, true},
		"runner group": {func(n *NewScaleSet) { n.RunnerGroup.GitHubID = 4 }, false},
		"profile":      {func(n *NewScaleSet) { n.Profile = "large" }, false},
		"architecture": {func(n *NewScaleSet) { n.Architecture = "arm64" }, false},
		"one more":     {func(n *NewScaleSet) { n.Labels = []string{"linux", "gpu", "fast"} }, false},
		"one less":     {func(n *NewScaleSet) { n.Labels = []string{"linux"} }, false},
		"no labels":    {func(n *NewScaleSet) { n.Labels = nil }, false},
	} {
		set := ensures(t, s, but(one.change))
		if count++; set.ID == first.ID || len(sets(t, s)) != count {
			t.Errorf("another %s: it is the set %d, of %d", name, set.ID, len(sets(t, s)))
		}
		err := s.Update(t.Context(), func(tx *Tx) error { return tx.MarkScaleSetServing(set.ID, 7) })
		if one.otherTarget && err != nil || !one.otherTarget && code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("another %s, with the id of the first: %v", name, err)
		}
	}
}

func TestARenameIsTheSameSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	want := ensures(t, s, wanted)
	want.Target.URL, want.RunnerGroup.Name = "https://github.com/renamed", "makers"
	same(t, "what it gives", ensures(t, s, but(func(n *NewScaleSet) { n.Target.URL, n.RunnerGroup.Name = want.Target.URL, want.RunnerGroup.Name })), want)
	same(t, "the sets", sets(t, s), []ScaleSet{want})
}

// TestTwoSetsServeWhileTheLabelsChange: the labels of a set are fixed when it is
// made. The former ones may come back while their set is still retiring, with the id
// that it has at GitHub until it is deleted.
func TestTwoSetsServeWhileTheLabelsChange(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	other := but(func(n *NewScaleSet) { n.Labels = []string{"linux"} })
	second := ensures(t, s, other)
	update(t, s, func(tx *Tx) error { return tx.MarkScaleSetServing(second.ID, 8) })
	have := sets(t, s)
	if len(have) != 2 || have[0].State != ScaleSetServing || have[1].State != ScaleSetServing {
		t.Fatalf("the sets are %+v; want both to serve", have)
	}
	update(t, s, retires)
	third := ensures(t, s, wanted)
	have = sets(t, s)
	if len(have) != 3 || have[0].State != ScaleSetRetiring || third.ID != 3 || third.State != ScaleSetCreating || third.GitHubID != 0 {
		t.Errorf("the sets are %+v; want another beside the one that is retiring", have)
	}
	if err := s.Update(t.Context(), func(tx *Tx) error { return tx.MarkScaleSetServing(third.ID, 7) }); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		t.Errorf("the id of the one that is retiring is given to another: %v", err)
	}
	update(t, s, deletes)
	same(t, "the sets, once one is deleted", sets(t, s), have[1:])
}

// TestANameIsNeverGivenTwice: GitHub may still have the set of a row that is
// deleted, and it would be found by the name of the next one.
func TestANameIsNeverGivenTwice(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), retires, deletes))
	same(t, "the sets", len(sets(t, s)), 0)
	if next := ensures(t, s, wanted); next.ID != 2 || next.Name != "standard.x64."+s.Instance()+"-2" {
		t.Errorf("the next one is %d, %s", next.ID, next.Name)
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
	same(t, "the first one", ensures(t, s, wanted).ID, 1)
}

func TestATargetWithNoIDHasNoSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, func(tx *Tx) error {
		if set, err := tx.EnsureScaleSet(but(func(n *NewScaleSet) { n.Target.GitHubID = "" })); err == nil {
			t.Errorf("it has %+v", set)
		}
		return nil
	})
	same(t, "the sets", len(sets(t, s)), 0)
}

// TestACountIsNoContact, and a contact brings no count.
func TestACountIsNoContact(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(adds(wanted), made(7), func(tx *Tx) error { return errors.Join(tx.RecordContact(1), tx.RecordAssignedJobs(1, 5)) }))
		want := sets(t.T, s)[0]
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordAssignedJobs(1, 0) })
		want.AssignedJobs, want.AssignedJobsCountedAt = 0, now()
		same(t.T, "a count", sets(t.T, s)[0], want)
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordContact(1) })
		want.LastContactAt = now()
		same(t.T, "a contact", sets(t.T, s)[0], want)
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
			same(t.T, "when it is tried again", have.StartRetryAt, now().Add(time.Hour))
		}
		fails(1)
		fails(2)
		update(t.T, s, func(tx *Tx) error { return tx.RecordStart(1) })
		if have := sets(t.T, s)[0]; have.ConsecutiveStartFailures != 0 || !have.StartRetryAt.IsZero() {
			t.Errorf("after one that worked it has %d, and waits until %s", have.ConsecutiveStartFailures, have.StartRetryAt)
		}
		fails(1)
		same(t.T, "the other set", sets(t.T, s)[1], other)
	})
}

// TestTheLabelsOfASetSayWhenTheyWereRequested: a job has labels of its own too, which
// would be in the row for ever.
func TestTheLabelsOfASetSayWhenTheyWereRequested(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		began := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordRequestedLabels(1, []string{"GPU", "standard"}) })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordRequestedLabels(1, []string{"self-hosted", "Standard"}) })
		same(t.T, "the labels", sets(t.T, s)[0].Labels, []Label{{"standard", now()}, {"gpu", began}, {Name: "linux"}})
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
