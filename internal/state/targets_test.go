// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"testing"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// ofEnterprise is a set of an enterprise, of which GitHub gives no id.
func ofEnterprise(slug string) NewScaleSet {
	return but(func(n *NewScaleSet) {
		n.Target = Target{Server: "github.com", Scope: address.Enterprise, EnterpriseSlug: slug, URL: "https://github.com/enterprises/" + slug}
	})
}

// targetRows counts the targets that a store has, and those that nothing is of among
// them.
func targetRows(t *testing.T, s *Store) (n int) {
	t.Helper()
	if err := s.db.QueryRow("SELECT count(*) FROM targets").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAnEnterpriseIsKnownByItsNameInAnyCapitals, since that is what its address
// says of it.
func TestAnEnterpriseIsKnownByItsNameInAnyCapitals(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for _, name := range []string{"example", "Example"} {
		if set := ensures(t, s, ofEnterprise(name)); set.ID != 1 {
			t.Errorf("%s has the set %d; want the first", name, set.ID)
		}
		same(t, "the target of the one set", sets(t, s)[0].Target, ofEnterprise(name).Target)
	}
	if set := ensures(t, s, ofEnterprise("another")); set.ID != 2 {
		t.Errorf("another enterprise has the set %d too", set.ID)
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
		"id":           {func(n *NewScaleSet) { n.Target.GitHubID = 42 }, true},
		"runner group": {func(n *NewScaleSet) { n.RunnerGroup.GitHubID = 4 }, false},
		"older group":  {func(n *NewScaleSet) { n.RunnerGroup.GitHubID = 2 }, false},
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
		update(t, s, func(tx *Tx) error { // the change goes on
			if err := tx.MarkScaleSetServing(set.ID, 7); one.otherTarget != (err == nil) {
				t.Errorf("another %s, with the id of the first: %v", name, err)
			}
			return nil
		})
		if have := sets(t, s)[count-1]; one.otherTarget != (have.State == ScaleSetServing) {
			t.Errorf("another %s: with the id of the first it is %s", name, have.State)
		}
	}
}

// TestARenameIsTheSameSet, and so is a server in other capitals.
func TestARenameIsTheSameSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	want := ensures(t, s, wanted)
	want.Target.Server, want.Target.URL, want.RunnerGroup.Name = "GitHub.com", "https://GitHub.com/renamed", "makers"
	same(t, "what it gives", ensures(t, s, but(func(n *NewScaleSet) { n.Target, n.RunnerGroup.Name = want.Target, want.RunnerGroup.Name })), want)
	same(t, "the sets", sets(t, s), []ScaleSet{want})
}

// TestANewNameIsOfAllThatIsOfTheTarget: two sets of a repository and its volume are
// of one row, so none of them goes on with the former address.
func TestANewNameIsOfAllThatIsOfTheTarget(t *testing.T) {
	s := caching(t)
	var volume string
	large := ofRepository(71)
	large.Profile = "large"
	update(t, s, inOrder(adds(large), takes(1, "a runner", &volume)))
	large.Target.URL = "https://github.com/example/renamed"
	want := ensures(t, s, large).Target
	same(t, "the target as it is given", want, large.Target)
	for _, set := range sets(t, s) {
		same(t, "the target of the set "+set.Name, set.Target, want)
	}
	same(t, "that of the volume", volumes(t, s)[0].Target, want)
	same(t, "the targets", targetRows(t, s), 1)
	// The name is free then, and another repository takes it.
	other := ofRepository(72)
	if set := ensures(t, s, other); set.ID != 3 || set.Target != other.Target {
		t.Errorf("another repository by the former name has %+v", set)
	}
	same(t, "the target of the first", sets(t, s)[0].Target, want)
}

// TestATargetSaysWhichOneItIs, or what is of it could be of any other.
func TestATargetSaysWhichOneItIs(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	enterprise := ofEnterprise("example").Target
	for name, one := range map[string]struct {
		of     Target
		change func(*Target)
	}{
		"no server":                {wanted.Target, func(t *Target) { t.Server = "" }},
		"no address":               {wanted.Target, func(t *Target) { t.URL = "" }},
		"no scope":                 {wanted.Target, func(t *Target) { t.Scope = "" }},
		"another scope":            {wanted.Target, func(t *Target) { t.Scope = "team" }},
		"no id":                    {wanted.Target, func(t *Target) { t.GitHubID = 0 }},
		"less than none":           {wanted.Target, func(t *Target) { t.GitHubID = -1 }},
		"an organization's slug":   {wanted.Target, func(t *Target) { t.EnterpriseSlug = "example" }},
		"an enterprise's id":       {enterprise, func(t *Target) { t.GitHubID = 41 }},
		"an enterprise of no name": {enterprise, func(t *Target) { t.EnterpriseSlug = "" }},
	} {
		n := but(func(n *NewScaleSet) { n.Target = one.of })
		one.change(&n.Target)
		update(t, s, func(tx *Tx) error { // the change goes on
			if set, err := tx.EnsureScaleSet(n); err == nil || code(err) != 0 {
				t.Errorf("%s: it has %+v, and %v", name, set, err)
			}
			return nil
		})
	}
	same(t, "the sets", len(sets(t, s)), 0)
	same(t, "the targets", targetRows(t, s), 0)
}

// TestNothingPointsAtNone, whoever writes it: a set of no target would be told by no
// list, and a volume would be held for ever by a runner that is not there. What is
// pointed at stays, and takes nothing away with it.
func TestNothingPointsAtNone(t *testing.T) {
	s := caching(t)
	of4 := forJob("of an organization")
	of4.ScaleSetID = 4
	var volume, left string
	update(t, s, inOrder(takes(1, "a runner", &volume), adds(ofRepository(72)), takes(2, "one before", &left), finishes(2, End{}), removes(2),
		func(tx *Tx) error { return errors.Join(tx.RetireScaleSet(2), tx.MarkScaleSetRetired(2)) }, goesBy(0),
		adds(ofRepository(73)), adds(wanted), starts(of4)))
	for name, do := range map[string]func(*Tx) error{
		"a set of no target": func(tx *Tx) error {
			row, err := tx.scaleSet(1)
			row.ID, row.Name, row.TargetID = 2, "another", 9
			return errors.Join(err, tx.saveScaleSet(row))
		},
		"a runner of no set": func(tx *Tx) error {
			row, err := tx.q.Runner(tx.ctx, 1)
			row.ID, row.Name, row.ScaleSetID = 2, "another", key(9)
			return errors.Join(err, tx.saveRunner(row))
		},
		"a volume of no target": func(tx *Tx) error {
			return tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{Name: "another", TargetID: 9})
		},
		"a volume of no runner": func(tx *Tx) error {
			return tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{Name: volume, TargetID: 1, RunnerID: key(9)})
		},
		"a target with a volume alone": func(tx *Tx) error { return executes(tx, "DELETE FROM targets WHERE id = 2") },
		"a target with a set alone":    func(tx *Tx) error { return executes(tx, "DELETE FROM targets WHERE id = 3") },
		"a set with a runner alone":    func(tx *Tx) error { return executes(tx, "DELETE FROM scale_sets WHERE id = 4") },
		"a runner with a volume":       func(tx *Tx) error { return executes(tx, "DELETE FROM runners WHERE id = 1") },
	} {
		if err := s.Update(t.Context(), do); code(err) != sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func executes(tx *Tx, statement string) error {
	_, err := tx.tx.ExecContext(tx.ctx, statement)
	return err
}
