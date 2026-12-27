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

// wanted is a set of an organization, as the configuration asks for it.
var wanted = NewSet{
	Place:   Place{Server: "github.com", Scope: address.Organization, Number: "41", URL: "https://github.com/example"},
	Group:   Group{Number: 3, Name: "builders"},
	Profile: "standard", Architecture: "x64", Labels: []string{"linux", "gpu"},
}

// but is the wanted set with something else in it.
func but(change func(*NewSet)) NewSet {
	n := wanted
	change(&n)
	return n
}

func adds(n NewSet) func(*Tx) error {
	return func(tx *Tx) error { _, err := tx.AddSet(n); return err }
}

// asks gives the set that the store has for what is wanted.
func asks(t *testing.T, s *Store, n NewSet) (set Set) {
	t.Helper()
	update(t, s, func(tx *Tx) (err error) { set, err = tx.AddSet(n); return err })
	return set
}

func sets(t *testing.T, s *Store) (all []Set) {
	t.Helper()
	if err := s.View(t.Context(), func(v *View) (err error) { all, err = v.Sets(); return err }); err != nil {
		t.Fatal(err)
	}
	return all
}

// The steps of the first set of a store.
func made(number int) func(*Tx) error { return func(tx *Tx) error { return tx.SetMade(1, number) } }

func refusesSet(code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RefuseSet(1, code, text) }
}

func madeOtherwise(number int, code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.SetMadeOtherwise(1, number, code, text) }
}

func troubles(code, text string) func(*Tx) error {
	return func(tx *Tx) error { return tx.SetTrouble(1, code, text) }
}

func mends(tx *Tx) error   { return tx.SetMended(1) }
func retires(tx *Tx) error { return tx.RetireSet(1) }
func deletes(tx *Tx) error { return tx.DeleteSet(1) }

func TestWhatIsKnownOfASetIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", len(sets(t.T, s)), 0)
		a, err := address.Parse("https://GitHub.com/Example/")
		if err != nil {
			t.Fatal(err)
		}
		first := asks(t.T, s, but(func(n *NewSet) { n.Place = PlaceOf(a, "41") }))
		want := Set{
			ID: 1, Name: "standard.x64." + s.Instance() + "-1",
			Place: Place{Server: "github.com", Scope: address.Organization, Number: "41", URL: a.URL}, Group: wanted.Group,
			Profile: "standard", Architecture: "x64", Labels: []Label{{Name: "standard"}, {Name: "gpu"}, {Name: "linux"}},
			State: SetWanted,
		}
		same(t.T, "a new set", first, want)
		update(t.T, s, made(7))
		want.Number, want.State = 7, SetServing
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.SetHeard(1) })
		want.ContactAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.SetCounted(1, 4) })
		want.Assigned, want.AssignedAt = 4, now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.WordsAsked(1, []string{"gpu"}) })
		want.Labels[1].AskedAt = now()
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { _, err := tx.StartFailed(1, time.Hour); return err })
		want.Failures, want.NotBefore = 1, now().Add(time.Hour)
		t.pass(time.Minute)
		update(t.T, s, troubles("credential_refused", "GitHub answers 401"))
		want.Trouble = Trouble{Code: "credential_refused", Text: "GitHub answers 401", Since: now()}
		repository, err := address.Parse("https://github.com/example/app") // of the same number
		if err != nil {
			t.Fatal(err)
		}
		update(t.T, s, adds(but(func(n *NewSet) { n.Place = PlaceOf(repository, "41") })))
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
	before := asks(t, s, wanted)
	closed(t, s)
	s = enter(t, Open, dir)
	same(t, "the same is wanted after a restart", asks(t, s, wanted), before)
	same(t, "the sets", sets(t, s), []Set{before})
}

func TestWordsInAnotherOrderAreTheSameSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	before := asks(t, s, wanted)
	for name, words := range map[string][]string{
		"in another order":         {"gpu", "linux"},
		"in other capitals":        {"Linux", "GPU"},
		"one of them twice":        {"linux", "gpu", "Linux"},
		"with the profile's name":  {"Standard", "linux", "gpu"},
		"in the order of capitals": {"gpu", "Linux"},
	} {
		given := slices.Clone(words)
		same(t, name, asks(t, s, but(func(n *NewSet) { n.Labels = words })), before)
		same(t, name+", what was given", words, given)
	}
	same(t, "a profile in other capitals", asks(t, s, but(func(n *NewSet) { n.Profile = "Standard" })), before)
	same(t, "the sets", sets(t, s), []Set{before})
	other := asks(t, s, but(func(n *NewSet) { n.Profile, n.Labels = "Large", []string{"Linux", "GPU", "linux"} }))
	same(t, "a new set, as it is first written", other.Labels, []Label{{Name: "Large"}, {Name: "GPU"}, {Name: "Linux"}})
}

// TestAnEnterpriseIsKnownByItsNameInAnyCapitals, since that is what its address
// says of it.
func TestAnEnterpriseIsKnownByItsNameInAnyCapitals(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for _, name := range []string{"example", "Example"} {
		if set := asks(t, s, but(func(n *NewSet) { n.Place.Scope, n.Place.Number = address.Enterprise, name })); set.ID != 1 {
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
			row, err := tx.set(1)
			if err != nil {
				return err
			}
			row.ID = 2
			one.change(&row)
			return tx.saveSet(row)
		}); code(err) != one.want {
			t.Errorf("%s, in another row: %v", name, err)
		}
	}
}

// TestNumbersRepeatBetweenAddresses: what differs in one part alone is another
// set, and GitHub may give both the same number when their places differ.
func TestNumbersRepeatBetweenAddresses(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	first := asks(t, s, wanted)
	update(t, s, made(7))
	count := 1
	for name, one := range map[string]struct {
		change     func(*NewSet)
		otherPlace bool
	}{
		"server":       {func(n *NewSet) { n.Place.Server = "ghe.example.com" }, true},
		"scope":        {func(n *NewSet) { n.Place.Scope = address.Repository }, true},
		"number":       {func(n *NewSet) { n.Place.Number = "42" }, true},
		"group":        {func(n *NewSet) { n.Group.Number = 4 }, false},
		"profile":      {func(n *NewSet) { n.Profile = "large" }, false},
		"architecture": {func(n *NewSet) { n.Architecture = "arm64" }, false},
		"one more":     {func(n *NewSet) { n.Labels = []string{"linux", "gpu", "fast"} }, false},
		"one less":     {func(n *NewSet) { n.Labels = []string{"linux"} }, false},
		"no labels":    {func(n *NewSet) { n.Labels = nil }, false},
	} {
		set := asks(t, s, but(one.change))
		if count++; set.ID == first.ID || len(sets(t, s)) != count {
			t.Errorf("another %s: it is the set %d, of %d", name, set.ID, len(sets(t, s)))
		}
		err := s.Update(t.Context(), func(tx *Tx) error { return tx.SetMade(set.ID, 7) })
		if one.otherPlace && err != nil || !one.otherPlace && code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("another %s, with the number of the first: %v", name, err)
		}
	}
}

func TestARenameIsTheSameSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	want := asks(t, s, wanted)
	want.Place.URL, want.Group.Name = "https://github.com/renamed", "makers"
	same(t, "what it gives", asks(t, s, but(func(n *NewSet) { n.Place.URL, n.Group.Name = want.Place.URL, want.Group.Name })), want)
	same(t, "the sets", sets(t, s), []Set{want})
}

// TestTwoSetsServeWhileTheWordsChange: the labels of a set are fixed when it is
// made. The former words may come back while their set still leaves, with the
// number that it has at GitHub until it is deleted.
func TestTwoSetsServeWhileTheWordsChange(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	other := but(func(n *NewSet) { n.Labels = []string{"linux"} })
	second := asks(t, s, other)
	update(t, s, func(tx *Tx) error { return tx.SetMade(second.ID, 8) })
	have := sets(t, s)
	if len(have) != 2 || have[0].State != SetServing || have[1].State != SetServing {
		t.Fatalf("the sets are %+v; want both to serve", have)
	}
	update(t, s, retires)
	third := asks(t, s, wanted)
	have = sets(t, s)
	if len(have) != 3 || have[0].State != SetLeaving || third.ID != 3 || third.State != SetWanted || third.Number != 0 {
		t.Errorf("the sets are %+v; want another beside the one that leaves", have)
	}
	if err := s.Update(t.Context(), func(tx *Tx) error { return tx.SetMade(third.ID, 7) }); code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		t.Errorf("the number of the one that leaves is given to another: %v", err)
	}
	update(t, s, deletes)
	same(t, "the sets, once one is deleted", sets(t, s), have[1:])
}

// TestANameIsNeverGivenTwice: GitHub may still have the set of a row that is
// gone, and it would be found by the name of the next one.
func TestANameIsNeverGivenTwice(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), retires, deletes))
	same(t, "the sets", len(sets(t, s)), 0)
	if next := asks(t, s, wanted); next.ID != 2 || next.Name != "standard.x64."+s.Instance()+"-2" {
		t.Errorf("the next one is %d, %s", next.ID, next.Name)
	}
}

// TestAnotherMachineReadsWhoseASetIs, with the instance as a store makes it.
func TestAnotherMachineReadsWhoseASetIs(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	set := asks(t, s, wanted)
	want := labels.Name{Profile: "standard", Architecture: labels.X64, Instance: s.Instance(), Number: 1}
	if name, ok := labels.ParseName(set.Name); !ok || name != want {
		t.Errorf("%s is read as %+v, %t; want %+v", set.Name, name, ok, want)
	}
}

// TestASetHasANameThatIsRead, or another machine would count it as one of
// somebody else.
func TestASetHasANameThatIsRead(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for name, change := range map[string]func(*NewSet){
		"the architecture of Go":      func(n *NewSet) { n.Architecture = "amd64" },
		"no architecture":             func(n *NewSet) { n.Architecture = "" },
		"no profile":                  func(n *NewSet) { n.Profile = "" },
		"a profile with a space":      func(n *NewSet) { n.Profile = "two words" },
		"an architecture in capitals": func(n *NewSet) { n.Architecture = "X64" },
	} {
		n := wanted
		change(&n)
		update(t, s, func(tx *Tx) error { // the change goes on
			if set, err := tx.AddSet(n); err == nil {
				t.Errorf("%s: it is called %s", name, set.Name)
			}
			return nil
		})
	}
	same(t, "the scale sets", len(sets(t, s)), 0)
	same(t, "the first one", asks(t, s, wanted).ID, 1)
}

func TestAPlaceWithNoNumberHasNoSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, func(tx *Tx) error {
		if set, err := tx.AddSet(but(func(n *NewSet) { n.Place.Number = "" })); err == nil {
			t.Errorf("it has %+v", set)
		}
		return nil
	})
	same(t, "the sets", len(sets(t, s)), 0)
}

// TestANumberIsNoContact, and a contact brings no number.
func TestANumberIsNoContact(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(adds(wanted), made(7), func(tx *Tx) error { return errors.Join(tx.SetHeard(1), tx.SetCounted(1, 5)) }))
		want := sets(t.T, s)[0]
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.SetCounted(1, 0) })
		want.Assigned, want.AssignedAt = 0, now()
		same(t.T, "a number", sets(t.T, s)[0], want)
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.SetHeard(1) })
		want.ContactAt = now()
		same(t.T, "a contact", sets(t.T, s)[0], want)
	})
}

func TestTheStartsThatFailInARowAreCounted(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		update(t.T, s, adds(but(func(n *NewSet) { n.Profile = "large" })))
		other := sets(t.T, s)[1]
		fails := func(want int) {
			t.Helper()
			t.pass(time.Minute)
			update(t.T, s, func(tx *Tx) error {
				failures, err := tx.StartFailed(1, time.Hour)
				same(t.T, "the failures", failures, want)
				return err
			})
			have := sets(t.T, s)[0]
			same(t.T, "the failures that stay", have.Failures, want)
			same(t.T, "the next one", have.NotBefore, now().Add(time.Hour))
		}
		fails(1)
		fails(2)
		update(t.T, s, func(tx *Tx) error { return tx.StartWorked(1) })
		if have := sets(t.T, s)[0]; have.Failures != 0 || !have.NotBefore.IsZero() {
			t.Errorf("after one that worked it has %d, and waits until %s", have.Failures, have.NotBefore)
		}
		fails(1)
		same(t.T, "the other set", sets(t.T, s)[1], other)
	})
}

// TestTheWordsOfASetSayWhenTheyWereAsked: a job has words of its own too, which
// would be in the row for ever.
func TestTheWordsOfASetSayWhenTheyWereAsked(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		began := now()
		update(t.T, s, func(tx *Tx) error { return tx.WordsAsked(1, []string{"GPU", "standard"}) })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.WordsAsked(1, []string{"self-hosted", "Standard"}) })
		same(t.T, "the words", sets(t.T, s)[0].Labels, []Label{{"standard", now()}, {"gpu", began}, {Name: "linux"}})
		if err := s.View(t.Context(), func(v *View) error {
			row, err := v.q.Set(v.ctx, 1)
			if strings.Contains(row.AskedJSON, "self-hosted") {
				t.Errorf("it keeps %s", row.AskedJSON)
			}
			return err
		}); err != nil {
			t.Error(err)
		}
	})
}
