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

// Target is what a scale set serves: a repository, an organization or an
// enterprise.
type Target struct {
	Server   string
	Scope    address.Scope
	GitHubID string // or the name of an enterprise
	URL      string // as it was last seen, since a repository may get another name
}

// TargetOf is the target of an address that was read, whose id GitHub gave.
func TargetOf(a address.Address, githubID string) Target {
	return Target{Server: a.Host, Scope: a.Scope, GitHubID: githubID, URL: a.URL}
}

// RunnerGroup says who may ask for the runners of a set.
type RunnerGroup struct {
	GitHubID int
	Name     string // as it was last seen
}

// NewScaleSet is a scale set that somebody wants. Each of its fields makes it
// another one, but for the URL and the name of the runner group.
type NewScaleSet struct {
	Target       Target
	RunnerGroup  RunnerGroup
	Profile      string
	Architecture string   // x64 or arm64, since another machine reads it in the name
	Labels       []string // beside the name of the profile, in any order and case
}

// ScaleSet is a scale set of this instance, from before GitHub is asked for it
// until it is deleted there.
type ScaleSet struct {
	ID           int64 // which no other set ever has
	Name         string
	Target       Target
	RunnerGroup  RunnerGroup
	Profile      string
	Architecture string
	Labels       []Label // the name of the profile, and then the others in order

	GitHubID  int // 0 until GitHub gave one
	State     ScaleSetState
	ErrorInfo // why it failed, or what is wrong with one that did not

	AssignedJobs          int // the jobs that it was last known to have
	AssignedJobsCountedAt time.Time
	LastContactAt         time.Time // when GitHub last answered in its session

	ConsecutiveStartFailures int       // the last starts of its runners, as many as failed in a row
	StartRetryAt             time.Time // the earliest moment at which the next one is tried
}

// ScaleSetState is how far a set is in its life.
type ScaleSetState string

const (
	ScaleSetCreating ScaleSetState = "creating" // GitHub may have it already, by its name
	ScaleSetServing  ScaleSetState = "serving"  // GitHub has it
	ScaleSetFailed   ScaleSetState = "failed"   // it is wanted and closed here, and it is tried again
	ScaleSetRetiring ScaleSetState = "retiring" // nobody wants it any more, and GitHub may still have it
)

// ScaleSets gives every set of this instance, the oldest first.
func (v *View) ScaleSets() ([]ScaleSet, error) {
	rows, err := v.q.ScaleSets(v.ctx)
	if err != nil {
		return nil, err
	}
	sets := make([]ScaleSet, len(rows))
	for i, row := range rows {
		if sets[i], err = scaleSetOf(row); err != nil {
			return nil, err
		}
	}
	return sets, nil
}

func scaleSetOf(row sqlitedb.ScaleSet) (ScaleSet, error) {
	var others []string
	requested := map[string]time.Time{}
	if err := errors.Join(
		decode("additional_labels_json", row.AdditionalLabelsJSON, &others),
		decode("labels_last_requested_at_json", row.LabelsLastRequestedAtJSON, &requested),
	); err != nil {
		return ScaleSet{}, fmt.Errorf("the scale set %s: %w", row.Name, err)
	}
	s := ScaleSet{
		ID: row.ID, Name: row.Name,
		Target:      Target{Server: row.Server, Scope: address.Scope(row.Scope), GitHubID: row.TargetGitHubID, URL: row.URL},
		RunnerGroup: RunnerGroup{GitHubID: int(row.RunnerGroupGitHubID), Name: row.RunnerGroupName},
		Profile:     row.Profile, Architecture: row.Architecture,
		GitHubID: int(row.GitHubID), State: ScaleSetState(row.State), ErrorInfo: errorInfoOfScaleSet(row),
		AssignedJobs: int(row.AssignedJobs), AssignedJobsCountedAt: moment(row.AssignedJobsCountedAt),
		LastContactAt:            moment(row.LastContactAt),
		ConsecutiveStartFailures: int(row.ConsecutiveStartFailures), StartRetryAt: moment(row.StartRetryAt),
	}
	for _, name := range append([]string{row.Profile}, others...) {
		s.Labels = append(s.Labels, Label{Name: name, LastRequestedAt: requested[name]})
	}
	return s, nil
}

func errorInfoOfScaleSet(row sqlitedb.ScaleSet) ErrorInfo {
	return ErrorInfo{Code: row.ErrorCode, Message: row.ErrorMessage, Since: moment(row.ErrorSince)}
}

// EnsureScaleSet gives the set that is wanted, with its URL and the name of its
// runner group as they are now. When there is none it makes one, whose name nobody
// else uses. It comes before GitHub is asked for the set, so that one whose answer
// was lost is found again by its name.
func (tx *Tx) EnsureScaleSet(n NewScaleSet) (ScaleSet, error) {
	if n.Target.GitHubID == "" {
		return ScaleSet{}, errors.New("a target has no id of GitHub, so its set could be of any other")
	}
	others, err := encode(canonical(n.Profile, n.Labels))
	if err != nil {
		return ScaleSet{}, err
	}
	row, err := tx.q.WantedScaleSet(tx.ctx, sqlitedb.WantedScaleSetParams{
		Server: n.Target.Server, Scope: string(n.Target.Scope), TargetGitHubID: n.Target.GitHubID,
		RunnerGroupGitHubID: int64(n.RunnerGroup.GitHubID), Profile: n.Profile, Architecture: n.Architecture,
		AdditionalLabelsJSON: others})
	if errors.Is(err, sql.ErrNoRows) {
		row, err = tx.nextScaleSet(n, others)
	}
	if err != nil {
		return ScaleSet{}, err
	}
	row.URL, row.RunnerGroupName = n.Target.URL, n.RunnerGroup.Name
	if err := tx.saveScaleSet(row); err != nil {
		return ScaleSet{}, err
	}
	return scaleSetOf(row)
}

// nextScaleSet makes the row of a new set, which its caller writes. Its id is also
// the number in its name, which another machine has to read.
func (tx *Tx) nextScaleSet(n NewScaleSet, others string) (sqlitedb.ScaleSet, error) {
	instance, err := tx.q.Instance(tx.ctx)
	if err != nil {
		return sqlitedb.ScaleSet{}, err
	}
	name := labels.Name{Profile: n.Profile, Architecture: n.Architecture, Instance: instance, Number: 1}
	if read, _ := labels.ParseName(name.String()); read != name {
		return sqlitedb.ScaleSet{}, fmt.Errorf("no other machine could read the name of a scale set of %q on %q", n.Profile, n.Architecture)
	}
	if name.Number, err = tx.q.NextScaleSetID(tx.ctx); err != nil {
		return sqlitedb.ScaleSet{}, err
	}
	return sqlitedb.ScaleSet{
		ID: name.Number, Name: name.String(),
		Server: n.Target.Server, Scope: string(n.Target.Scope), TargetGitHubID: n.Target.GitHubID,
		RunnerGroupGitHubID: int64(n.RunnerGroup.GitHubID), Profile: n.Profile, Architecture: n.Architecture,
		AdditionalLabelsJSON: others, LabelsLastRequestedAtJSON: "{}", State: string(ScaleSetCreating),
	}, nil
}

// MarkScaleSetServing keeps the id of a set that GitHub has, which begins to serve,
// and nothing is wrong with it then. One that serves already may get another id,
// when GitHub had lost it, and what is wrong with that one stays.
func (tx *Tx) MarkScaleSetServing(id int64, githubID int) error {
	if githubID < 1 {
		return errors.New("a scale set has no id of GitHub, so nothing says that it is there")
	}
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.GitHubID = int64(githubID)
		if ScaleSetState(row.State) != ScaleSetServing {
			row.State = string(ScaleSetServing)
			putScaleSetError(row, ErrorInfo{})
		}
		return nil
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// FailScaleSet has a set fail, and keeps why.
func (tx *Tx) FailScaleSet(id int64, code, message string) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.State = string(ScaleSetFailed)
		return tx.changeScaleSetError(row, code, message)
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// FailScaleSetMadeOtherwise has a set fail that GitHub has and that is not as it was
// asked for. It keeps why, and the id by which it is deleted there.
func (tx *Tx) FailScaleSetMadeOtherwise(id int64, githubID int, code, message string) error {
	if githubID < 1 {
		return errors.New("a scale set has no id of GitHub, so nothing says that it is there")
	}
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.GitHubID, row.State = int64(githubID), string(ScaleSetFailed)
		return tx.changeScaleSetError(row, code, message)
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// SetScaleSetError says what is wrong with a set, which stays in its state, as when
// GitHub refuses its credential. A failed one has its own reason, which FailScaleSet
// changes.
func (tx *Tx) SetScaleSetError(id int64, code, message string) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		return tx.changeScaleSetError(row, code, message)
	}, ScaleSetCreating, ScaleSetServing, ScaleSetRetiring)
}

// ClearScaleSetError ends what SetScaleSetError said.
func (tx *Tx) ClearScaleSetError(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		putScaleSetError(row, ErrorInfo{})
		return nil
	}, ScaleSetCreating, ScaleSetServing, ScaleSetRetiring)
}

// RetireScaleSet is of a set that nobody wants any more, so why it failed, or what
// was wrong with it, is told no more. When it is wanted again EnsureScaleSet makes
// another one beside it.
func (tx *Tx) RetireScaleSet(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.State = string(ScaleSetRetiring)
		putScaleSetError(row, ErrorInfo{})
		return nil
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// ForgetScaleSet ends the record of a set that is retiring. It comes after GitHub
// has deleted it, or nobody would know there whose it is. It waits for each runner
// of the set to be removed and absent at GitHub, since the set says how to ask GitHub
// for it. Their jobs are counted no more, since no message of the set comes any more,
// and their rows keep its id.
func (tx *Tx) ForgetScaleSet(id int64) error {
	row, err := tx.scaleSet(id, ScaleSetRetiring)
	if err != nil {
		return err
	}
	stay, err := tx.q.RunnersThatStay(tx.ctx, id)
	if err != nil {
		return err
	}
	if stay > 0 {
		return fmt.Errorf("%w: the scale set %s has %d runners that are not removed, or that GitHub may have", ErrWrongState, row.Name, stay)
	}
	all := sqlitedb.RecordJobsUncountedParams{Now: stamp(tx.now), ScaleSetID: id, FinishedBefore: math.MaxInt64}
	if err := tx.q.RecordJobsUncounted(tx.ctx, all); err != nil {
		return err
	}
	return tx.q.DeleteScaleSet(tx.ctx, id)
}

// RecordContact keeps that GitHub answered in the session of a set.
func (tx *Tx) RecordContact(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.LastContactAt = stamp(tx.now)
		return nil
	})
}

// RecordAssignedJobs keeps how many jobs a set has. It is no contact, since the
// number may come from what its runners showed and not from a message.
func (tx *Tx) RecordAssignedJobs(id int64, assigned int) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.AssignedJobs, row.AssignedJobsCountedAt = int64(assigned), stamp(tx.now)
		return nil
	})
}

// RecordStartFailure counts a start of a runner that failed, and gives how many
// did so in a row. The next one waits, also after a restart.
func (tx *Tx) RecordStartFailure(id int64, wait time.Duration) (failures int, err error) {
	err = tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.ConsecutiveStartFailures++
		row.StartRetryAt = stamp(tx.now.Add(wait))
		failures = int(row.ConsecutiveStartFailures)
		return nil
	})
	return failures, err
}

// RecordStart is of a start of a runner that went well. It ends the failures in a
// row, and the wait.
func (tx *Tx) RecordStart(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.ConsecutiveStartFailures, row.StartRetryAt = 0, 0
		return nil
	})
}

// changeScaleSet reads a set that has to be in one of some states, or in any, and
// writes what change makes of it. An error of change leaves it as it was.
func (tx *Tx) changeScaleSet(id int64, change func(*sqlitedb.ScaleSet) error, states ...ScaleSetState) error {
	row, err := tx.scaleSet(id, states...)
	if err != nil {
		return err
	}
	if err := change(&row); err != nil {
		return err
	}
	return tx.saveScaleSet(row)
}

func (tx *Tx) scaleSet(id int64, states ...ScaleSetState) (sqlitedb.ScaleSet, error) {
	row, err := tx.q.ScaleSet(tx.ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: the scale set of the row %d", ErrNotFound, id)
	}
	if err == nil && len(states) > 0 && !slices.Contains(states, ScaleSetState(row.State)) {
		return row, fmt.Errorf("%w: the scale set %s is %s", ErrWrongState, row.Name, row.State)
	}
	return row, err
}

func (tx *Tx) saveScaleSet(row sqlitedb.ScaleSet) error {
	return tx.q.SaveScaleSet(tx.ctx, sqlitedb.SaveScaleSetParams(row))
}

// changeScaleSetError says what is wrong with a set now, after what was wrong before.
func (tx *Tx) changeScaleSetError(row *sqlitedb.ScaleSet, code, message string) error {
	info, err := ErrorInfo{Code: code, Message: message}.after(errorInfoOfScaleSet(*row), tx.now)
	putScaleSetError(row, info)
	return err
}

func putScaleSetError(row *sqlitedb.ScaleSet, info ErrorInfo) {
	row.ErrorCode, row.ErrorMessage, row.ErrorSince = info.Code, info.Message, stamp(info.Since)
}
