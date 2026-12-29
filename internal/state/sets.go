// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// RunnerGroup says who may ask for the runners of a set.
type RunnerGroup struct {
	GitHubID int
	Name     string // as last seen
	Public   bool   // it lets in public repositories, or its one repository is public, as last seen
}

// NewScaleSet is a scale set that somebody wants. Each of its fields makes it
// another one, but for the URL, the name of the runner group and whether that is Public.
type NewScaleSet struct {
	Target       Target
	RunnerGroup  RunnerGroup
	Profile      string
	Architecture string   // x64 or arm64, since another machine reads it in the name
	Labels       []string // beside the name of the profile, in any order and case
}

// ScaleSet is a scale set of this instance, from before GitHub is asked for it
// until no runner of the history is of it.
type ScaleSet struct {
	ID           int64 // which no other set ever has
	Name         string
	Target       Target
	RunnerGroup  RunnerGroup
	Profile      string
	Architecture string
	Labels       []Label // the name of the profile, and then the others in order

	GitHubID       int // 0 until GitHub gave one
	State          ScaleSetState
	StateChangedAt time.Time // which is no sign of since when something is wrong
	ErrorInfo                // why it failed, or what is wrong with one that did not

	AssignedJobs          int // the jobs that it was last known to have
	AssignedJobsCountedAt time.Time
	LastContactAt         time.Time // when GitHub last answered in its session
	SessionError          string    // what is wrong with that session, or nothing
	SessionChangedAt      time.Time // when that began, or when it ended

	ConsecutiveStartFailures int       // the last starts of its runners, as many as failed in a row
	StartFailingSince        time.Time // when the first of those failed
	StartRetryAt             time.Time // the earliest moment at which the next one is tried

	RunnerError      string    // why the last of its runners that started took no job, or nothing
	RunnerErrorSince time.Time // when the first of those in a row did
	RunnerErrorUntil time.Time // when it says nothing any more, if no other runner came by then
}

// ScaleSetState is how far a set is in its life.
type ScaleSetState string

const (
	ScaleSetCreating ScaleSetState = "creating" // GitHub may have it already, by its name
	ScaleSetServing  ScaleSetState = "serving"  // GitHub has it
	ScaleSetFailed   ScaleSetState = "failed"   // it is wanted, takes no jobs because of its error, and is tried again
	ScaleSetRetiring ScaleSetState = "retiring" // nobody wants it any more, and GitHub may still have it
	// ScaleSetRetired is of one that GitHub deleted or never made, or that was given up.
	// Its row says of which set the runners of the history were, and no call but
	// ScaleSets finds it.
	ScaleSetRetired ScaleSetState = "retired"
)

// ScaleSets gives every set of this instance, the oldest first, and those that are
// retired among them.
func (v *View) ScaleSets() ([]ScaleSet, error) {
	rows, err := v.q.ScaleSets(v.ctx)
	if err != nil {
		return nil, err
	}
	sets := make([]ScaleSet, len(rows))
	for i, row := range rows {
		if sets[i], err = scaleSetOf(row.ScaleSet, targetOf(row.Target)); err != nil {
			return nil, err
		}
	}
	return sets, nil
}

func scaleSetOf(row sqlitedb.ScaleSet, target Target) (ScaleSet, error) {
	all, err := labelsOf(row)
	if err != nil {
		return ScaleSet{}, err
	}
	return ScaleSet{
		ID: row.ID, Name: row.Name, Target: target,
		RunnerGroup: RunnerGroup{GitHubID: int(row.RunnerGroupGitHubID), Name: row.RunnerGroupName, Public: row.RunnerGroupPublic != 0},
		Profile:     row.Profile, Architecture: row.Architecture, Labels: all,
		GitHubID: int(row.GitHubID), State: ScaleSetState(row.State), StateChangedAt: moment(row.StateChangedAt), ErrorInfo: errorInfoOfScaleSet(row),
		AssignedJobs: int(row.AssignedJobs), AssignedJobsCountedAt: moment(row.AssignedJobsCountedAt),
		LastContactAt: moment(row.LastContactAt), SessionError: row.SessionError, SessionChangedAt: moment(row.SessionChangedAt),
		ConsecutiveStartFailures: int(row.ConsecutiveStartFailures), StartFailingSince: moment(row.StartFailingSince), StartRetryAt: moment(row.StartRetryAt),
		RunnerError: row.RunnerError, RunnerErrorSince: moment(row.RunnerErrorSince), RunnerErrorUntil: moment(row.RunnerErrorUntil),
	}, nil
}

func errorInfoOfScaleSet(row sqlitedb.ScaleSet) ErrorInfo {
	return ErrorInfo{Code: row.ErrorCode, Message: row.ErrorMessage, Since: moment(row.ErrorSince)}
}

// EnsureScaleSet gives the set that is wanted, with the URL of its target, the name
// of its runner group and whether that is Public, as they are now. When there is none
// it makes one, whose name nobody else uses. It comes before GitHub is asked for the
// set, so that one whose answer was lost is found again by its name.
func (tx *Tx) EnsureScaleSet(n NewScaleSet) (ScaleSet, error) {
	if err := n.Target.validate(); err != nil {
		return ScaleSet{}, err
	}
	if n.RunnerGroup.GitHubID < 1 {
		return ScaleSet{}, fmt.Errorf("the runner group %q has no id of GitHub, so nothing says who may ask for its set", n.RunnerGroup.Name)
	}
	name, err := tx.scaleSetName(n)
	if err != nil {
		return ScaleSet{}, err
	}
	others, err := encode(canonical(n.Profile, n.Labels))
	if err != nil {
		return ScaleSet{}, err
	}
	target, err := tx.saveTarget(n.Target)
	if err != nil {
		return ScaleSet{}, err
	}
	row, err := tx.q.WantedScaleSet(tx.ctx, sqlitedb.WantedScaleSetParams{
		TargetID: target, RunnerGroupGitHubID: int64(n.RunnerGroup.GitHubID), Profile: n.Profile, Architecture: n.Architecture,
		AdditionalLabelsJSON: others})
	if errors.Is(err, sql.ErrNoRows) {
		if name.Number, err = tx.q.NextScaleSetID(tx.ctx); err != nil {
			return ScaleSet{}, err
		}
		row = sqlitedb.ScaleSet{
			ID: name.Number, Name: name.String(), TargetID: target, RunnerGroupGitHubID: int64(n.RunnerGroup.GitHubID),
			Profile: n.Profile, Architecture: n.Architecture, AdditionalLabelsJSON: others, LabelsLastRequestedAtJSON: "{}",
		}
		tx.setScaleSetState(&row, ScaleSetCreating)
	}
	if err != nil {
		return ScaleSet{}, err
	}
	row.RunnerGroupName, row.RunnerGroupPublic = n.RunnerGroup.Name, 0
	if n.RunnerGroup.Public {
		row.RunnerGroupPublic = 1
	}
	if err := tx.saveScaleSet(row); err != nil {
		return ScaleSet{}, err
	}
	return scaleSetOf(row, n.Target)
}

// scaleSetName is that of a new set, which another machine has to read. Its number
// is the id of the row, and comes with it.
func (tx *Tx) scaleSetName(n NewScaleSet) (labels.Name, error) {
	instance, err := tx.q.Instance(tx.ctx)
	if err != nil {
		return labels.Name{}, err
	}
	name := labels.Name{Profile: n.Profile, Architecture: n.Architecture, Instance: instance, Number: 1}
	if read, _ := labels.ParseName(name.String()); read != name {
		return labels.Name{}, fmt.Errorf("no other machine could read the name of a scale set of %q on %q", n.Profile, n.Architecture)
	}
	return name, nil
}

// changeScaleSet reads a set that has to be in one of some states, or in any but
// retired, and writes what change makes of it. An error of change leaves it as it
// was.
func (tx *Tx) changeScaleSet(id int64, change func(*sqlitedb.ScaleSet) error, states ...ScaleSetState) error {
	row, err := tx.scaleSet(id)
	if err != nil {
		return err
	}
	if len(states) > 0 && !slices.Contains(states, ScaleSetState(row.State)) {
		return fmt.Errorf("%w: the scale set %s is %s", ErrWrongState, row.Name, row.State)
	}
	if err := change(&row); err != nil {
		return err
	}
	return tx.saveScaleSet(row)
}

func (tx *Tx) scaleSet(id int64) (sqlitedb.ScaleSet, error) {
	row, err := tx.q.ScaleSet(tx.ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return row, scaleSetError(id, 0, nil)
	}
	return row, err
}

// scaleSetError is that of a statement about one set, which found it or not.
func scaleSetError(id, found int64, err error) error {
	if err == nil && found == 0 {
		return fmt.Errorf("%w: the scale set of the row %d", ErrNotFound, id)
	}
	return err
}

func (tx *Tx) saveScaleSet(row sqlitedb.ScaleSet) error {
	return tx.q.SaveScaleSet(tx.ctx, sqlitedb.SaveScaleSetParams(row))
}

func (tx *Tx) setScaleSetState(row *sqlitedb.ScaleSet, state ScaleSetState) {
	if row.State != string(state) {
		row.State, row.StateChangedAt = string(state), stamp(tx.now)
	}
}
