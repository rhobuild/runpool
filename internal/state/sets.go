// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Place is what a scale set serves: a repository, an organization or an
// enterprise.
type Place struct {
	Server string
	Scope  address.Scope
	Number string // GitHub's own of it, or the name of an enterprise
	URL    string // as it was last seen, since a repository may get another name
}

// PlaceOf is the place of an address that was read, whose number GitHub gave.
func PlaceOf(a address.Address, number string) Place {
	return Place{Server: a.Host, Scope: a.Scope, Number: number, URL: a.URL}
}

// Group is a runner group, which says who may ask for the runners of a set.
type Group struct {
	Number int
	Name   string // as it was last seen
}

// NewSet is a scale set that somebody wants. Each of its fields makes it another
// one, but for the URL and the name of the group.
type NewSet struct {
	Place        Place
	Group        Group
	Profile      string
	Architecture string   // x64 or arm64, since another machine reads it in the name
	Labels       []string // beside the name of the profile, in any order and case
}

// Set is a scale set of this instance, from before GitHub is asked for it until
// it is deleted there.
type Set struct {
	ID           int64 // which no other set ever has
	Name         string
	Place        Place
	Group        Group
	Profile      string
	Architecture string
	Labels       []Label // the name of the profile, and then the others in order

	Number  int // GitHub's own of the set, or 0 until it gave one
	State   SetState
	Trouble // why it was refused, or what is wrong with one that was not

	Assigned   int // the jobs that it was last known to have
	AssignedAt time.Time
	ContactAt  time.Time // when GitHub last answered in its session

	Failures  int       // the last starts of its runners, as many as failed in a row
	NotBefore time.Time // when the next one may be tried
}

// SetState is how far a set is in its life.
type SetState string

const (
	SetWanted  SetState = "wanted"  // GitHub may have it already, by its name
	SetServing SetState = "serving" // GitHub has it
	SetRefused SetState = "refused" // it is wanted, and closed here
	SetLeaving SetState = "leaving" // nobody wants it any more, and GitHub may still have it
)

// Sets gives every set of this instance, the oldest first.
func (v *View) Sets() ([]Set, error) {
	rows, err := v.q.Sets(v.ctx)
	if err != nil {
		return nil, err
	}
	sets := make([]Set, len(rows))
	for i, row := range rows {
		if sets[i], err = setOf(row); err != nil {
			return nil, err
		}
	}
	return sets, nil
}

func setOf(row sqlitedb.ScaleSet) (Set, error) {
	var others []string
	asked := map[string]time.Time{}
	if err := errors.Join(decode("labels_json", row.LabelsJSON, &others), decode("asked_json", row.AskedJSON, &asked)); err != nil {
		return Set{}, fmt.Errorf("the scale set %s: %w", row.Name, err)
	}
	s := Set{
		ID: row.ID, Name: row.Name,
		Place:   Place{Server: row.Server, Scope: address.Scope(row.Scope), Number: row.Address, URL: row.URL},
		Group:   Group{Number: int(row.RunnerGroup), Name: row.GroupName},
		Profile: row.Profile, Architecture: row.Architecture,
		Number: int(row.SetNumber), State: SetState(row.State), Trouble: troubleOfSet(row),
		Assigned: int(row.Assigned), AssignedAt: moment(row.AssignedAt), ContactAt: moment(row.ContactAt),
		Failures: int(row.Failures), NotBefore: moment(row.NotBefore),
	}
	for _, name := range append([]string{row.Profile}, others...) {
		s.Labels = append(s.Labels, Label{Name: name, AskedAt: asked[name]})
	}
	return s, nil
}

func troubleOfSet(row sqlitedb.ScaleSet) Trouble {
	return Trouble{Code: row.TroubleCode, Text: row.TroubleText, Since: moment(row.TroubleSince)}
}

// AddSet gives the set that is wanted, with its URL and the name of its group as
// they are now. When there is none it makes one, whose name nobody else uses. It
// comes before GitHub is asked for the set, so that one whose answer was lost is
// found again by its name.
func (tx *Tx) AddSet(n NewSet) (Set, error) {
	if n.Place.Number == "" {
		return Set{}, errors.New("a place has no number, so its set could be of any other")
	}
	others, err := encode(canonical(n.Profile, n.Labels))
	if err != nil {
		return Set{}, err
	}
	row, err := tx.q.SetWanted(tx.ctx, sqlitedb.SetWantedParams{
		Server: n.Place.Server, Scope: string(n.Place.Scope), Address: n.Place.Number, RunnerGroup: int64(n.Group.Number),
		Profile: n.Profile, Architecture: n.Architecture, LabelsJSON: others})
	if errors.Is(err, sql.ErrNoRows) {
		row, err = tx.nextSet(n, others)
	}
	if err != nil {
		return Set{}, err
	}
	row.URL, row.GroupName = n.Place.URL, n.Group.Name
	if err := tx.saveSet(row); err != nil {
		return Set{}, err
	}
	return setOf(row)
}

// nextSet makes the row of a new set, which its caller writes. The number is the
// one of the row and of the name, which another machine has to read.
func (tx *Tx) nextSet(n NewSet, others string) (sqlitedb.ScaleSet, error) {
	instance, err := tx.q.Instance(tx.ctx)
	if err != nil {
		return sqlitedb.ScaleSet{}, err
	}
	name := labels.Name{Profile: n.Profile, Architecture: n.Architecture, Instance: instance, Number: 1}
	if read, _ := labels.ParseName(name.String()); read != name {
		return sqlitedb.ScaleSet{}, fmt.Errorf("no other machine could read the name of a scale set of %q on %q", n.Profile, n.Architecture)
	}
	if name.Number, err = tx.q.NextSet(tx.ctx); err != nil {
		return sqlitedb.ScaleSet{}, err
	}
	return sqlitedb.ScaleSet{
		ID: name.Number, Name: name.String(),
		Server: n.Place.Server, Scope: string(n.Place.Scope), Address: n.Place.Number, RunnerGroup: int64(n.Group.Number),
		Profile: n.Profile, Architecture: n.Architecture, LabelsJSON: others, AskedJSON: "{}",
		State: string(SetWanted),
	}, nil
}

// SetMade keeps the number of a set that GitHub has, which begins to serve, and
// nothing is wrong with it then. One that serves already may get another number,
// when GitHub had lost it, and what is wrong with that one stays.
func (tx *Tx) SetMade(id int64, number int) error {
	if number < 1 {
		return errors.New("a scale set has no number, so nothing says that GitHub has it")
	}
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.SetNumber = int64(number)
		if SetState(row.State) != SetServing {
			row.State = string(SetServing)
			giveSetTrouble(row, Trouble{})
		}
		return nil
	}, SetWanted, SetServing, SetRefused)
}

// RefuseSet closes a set here, and keeps why.
func (tx *Tx) RefuseSet(id int64, code, text string) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.State = string(SetRefused)
		return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetRefused)
}

// SetMadeOtherwise closes a set that GitHub has and that is not as it was asked
// for. It keeps why, and the number by which it is deleted there.
func (tx *Tx) SetMadeOtherwise(id int64, number int, code, text string) error {
	if number < 1 {
		return errors.New("a scale set has no number, so nothing says that GitHub has it")
	}
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.SetNumber, row.State = int64(number), string(SetRefused)
		return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetRefused)
}

// SetTrouble says what is wrong with a set, which stays in its state, as when
// GitHub refuses its credential. A refused one has its own reason, which
// RefuseSet changes.
func (tx *Tx) SetTrouble(id int64, code, text string) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetLeaving)
}

// SetMended ends what SetTrouble said.
func (tx *Tx) SetMended(id int64) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		giveSetTrouble(row, Trouble{})
		return nil
	}, SetWanted, SetServing, SetLeaving)
}

// RetireSet is of a set that nobody wants any more, so why it was refused, or
// what was wrong with it, is told no more. When it is wanted again AddSet makes
// another one beside it.
func (tx *Tx) RetireSet(id int64) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.State = string(SetLeaving)
		giveSetTrouble(row, Trouble{})
		return nil
	}, SetWanted, SetServing, SetRefused)
}

// DeleteSet ends the record of a set that leaves. It comes after GitHub has
// deleted it, or nobody would know there whose it is. It waits for each runner
// of the set to be gone and to have left GitHub, where the set says how to ask
// for it. Their jobs are settled, since no message of the set comes any more, and
// their rows keep its id.
func (tx *Tx) DeleteSet(id int64) error {
	row, err := tx.set(id, SetLeaving)
	if err != nil {
		return err
	}
	stay, err := tx.q.RunnersThatStay(tx.ctx, id)
	if err != nil {
		return err
	}
	if stay > 0 {
		return fmt.Errorf("%w: the scale set %s has %d runners that are not gone, or that GitHub may have", ErrWrongState, row.Name, stay)
	}
	if err := tx.q.Settle(tx.ctx, sqlitedb.SettleParams{Now: stamp(tx.now), ScaleSet: id, EndedBefore: math.MaxInt64}); err != nil {
		return err
	}
	return tx.q.DeleteSet(tx.ctx, id)
}

// SetHeard keeps that GitHub answered in the session of a set.
func (tx *Tx) SetHeard(id int64) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.ContactAt = stamp(tx.now)
		return nil
	})
}

// SetCounted keeps how many jobs a set has. It is no contact, since the number
// may come from what its runners showed and not from a message.
func (tx *Tx) SetCounted(id int64, assigned int) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.Assigned, row.AssignedAt = int64(assigned), stamp(tx.now)
		return nil
	})
}

// StartFailed counts a start of a runner that failed, and gives how many did so
// in a row. The next one waits, also after a restart.
func (tx *Tx) StartFailed(id int64, wait time.Duration) (failures int, err error) {
	err = tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.Failures++
		row.NotBefore = stamp(tx.now.Add(wait))
		failures = int(row.Failures)
		return nil
	})
	return failures, err
}

// StartWorked ends the failures in a row, and the wait.
func (tx *Tx) StartWorked(id int64) error {
	return tx.changeSet(id, func(row *sqlitedb.ScaleSet) error {
		row.Failures, row.NotBefore = 0, 0
		return nil
	})
}

// changeSet reads a set that has to be in one of some states, or in any, and
// writes what change makes of it. An error of change leaves it as it was.
func (tx *Tx) changeSet(id int64, change func(*sqlitedb.ScaleSet) error, states ...SetState) error {
	row, err := tx.set(id, states...)
	if err != nil {
		return err
	}
	if err := change(&row); err != nil {
		return err
	}
	return tx.saveSet(row)
}

func (tx *Tx) set(id int64, states ...SetState) (sqlitedb.ScaleSet, error) {
	row, err := tx.q.Set(tx.ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: the scale set of the row %d", ErrNotFound, id)
	}
	if err == nil && len(states) > 0 && !slices.Contains(states, SetState(row.State)) {
		return row, fmt.Errorf("%w: the scale set %s is %s", ErrWrongState, row.Name, row.State)
	}
	return row, err
}

func (tx *Tx) saveSet(row sqlitedb.ScaleSet) error {
	return tx.q.SaveSet(tx.ctx, sqlitedb.SaveSetParams(row))
}

// troubleSet says what is wrong with a set now, after what was wrong before.
func (tx *Tx) troubleSet(row *sqlitedb.ScaleSet, code, text string) error {
	t, err := Trouble{Code: code, Text: text}.after(troubleOfSet(*row), tx.now)
	giveSetTrouble(row, t)
	return err
}

func giveSetTrouble(row *sqlitedb.ScaleSet, t Trouble) {
	row.TroubleCode, row.TroubleText, row.TroubleSince = t.Code, t.Text, stamp(t.Since)
}
