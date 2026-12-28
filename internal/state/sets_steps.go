// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// MarkScaleSetServing keeps the id of a set that GitHub has, which begins to serve,
// and nothing is wrong with it then. One that serves already may get another id,
// when GitHub had lost it, and what is wrong with that one stays.
func (tx *Tx) MarkScaleSetServing(id int64, githubID int) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		if err := tx.identifyScaleSet(row, githubID); err != nil {
			return err
		}
		if ScaleSetState(row.State) != ScaleSetServing {
			tx.setScaleSetState(row, ScaleSetServing)
			putScaleSetError(row, ErrorInfo{})
		}
		return nil
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// FailScaleSet has a set fail, and keeps why.
func (tx *Tx) FailScaleSet(id int64, code, message string) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		tx.setScaleSetState(row, ScaleSetFailed)
		return tx.changeScaleSetError(row, code, message)
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// FailScaleSetMadeOtherwise has a set fail that GitHub has and that is not as it was
// asked for. It keeps why, and the id by which it is deleted there.
func (tx *Tx) FailScaleSetMadeOtherwise(id int64, githubID int, code, message string) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		if err := tx.identifyScaleSet(row, githubID); err != nil {
			return err
		}
		tx.setScaleSetState(row, ScaleSetFailed)
		return tx.changeScaleSetError(row, code, message)
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// identifyScaleSet gives a set the id that GitHub has it by, which is of no other set
// of the target until that one is retired.
func (tx *Tx) identifyScaleSet(row *sqlitedb.ScaleSet, githubID int) error {
	if githubID < 1 {
		return errors.New("a scale set has no id of GitHub, so nothing says that it is there")
	}
	other, err := tx.q.OtherScaleSetAtGitHub(tx.ctx, sqlitedb.OtherScaleSetAtGitHubParams{
		TargetID: row.TargetID, GitHubID: int64(githubID), ID: row.ID})
	if err == nil {
		return fmt.Errorf("the id %d of GitHub is of the scale set %s, and not of %s", githubID, other, row.Name)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	row.GitHubID = int64(githubID)
	return nil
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

// changeScaleSetError says what is wrong with a set now, after what was wrong before.
func (tx *Tx) changeScaleSetError(row *sqlitedb.ScaleSet, code, message string) error {
	info, err := ErrorInfo{Code: code, Message: message}.after(errorInfoOfScaleSet(*row), tx.now)
	putScaleSetError(row, info)
	return err
}

func putScaleSetError(row *sqlitedb.ScaleSet, info ErrorInfo) {
	row.ErrorCode, row.ErrorMessage, row.ErrorSince = info.Code, info.Message, stamp(info.Since)
}

// endStartFailures ends what the starts of the runners of a set say: how many failed
// in a row, since when, and the wait.
func endStartFailures(row *sqlitedb.ScaleSet) {
	row.ConsecutiveStartFailures, row.StartFailingSince, row.StartRetryAt = 0, 0, 0
}

// RetireScaleSet is of a set that nobody wants any more, so why it failed, or what
// was wrong with it or with its starts, is told no more. When it is wanted again
// EnsureScaleSet makes another one beside it.
func (tx *Tx) RetireScaleSet(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		tx.setScaleSetState(row, ScaleSetRetiring)
		putScaleSetError(row, ErrorInfo{})
		endStartFailures(row)
		return nil
	}, ScaleSetCreating, ScaleSetServing, ScaleSetFailed)
}

// MarkScaleSetRetired is of a set that was retiring and that GitHub deleted or never
// made, or that is given up. It waits for each runner of the set to be removed and
// absent at GitHub, since nobody asks GitHub for the set after it. Their jobs are
// counted no more, since no message of the set comes any more. ForgetHistory ends the
// row.
func (tx *Tx) MarkScaleSetRetired(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		stay, err := tx.q.RunnersThatStay(tx.ctx, key(id))
		if err != nil {
			return err
		}
		if stay > 0 {
			return fmt.Errorf("%w: the scale set %s has %d runners that are not removed, or that GitHub may have", ErrWrongState, row.Name, stay)
		}
		if err := tx.q.RecordJobsUncounted(tx.ctx, sqlitedb.RecordJobsUncountedParams{
			Now: stamp(tx.now), ScaleSetID: key(id), FinishedBefore: math.MaxInt64}); err != nil {
			return err
		}
		tx.setScaleSetState(row, ScaleSetRetired)
		putScaleSetError(row, ErrorInfo{})
		endStartFailures(row)
		return nil
	}, ScaleSetRetiring)
}

// RecordContact keeps that GitHub answered in the session of a set.
func (tx *Tx) RecordContact(id int64) error {
	found, err := tx.q.SetLastContact(tx.ctx, sqlitedb.SetLastContactParams{Now: stamp(tx.now), ID: id})
	return scaleSetError(id, found, err)
}

// RecordAssignedJobs keeps how many jobs a set had when they were counted. The later
// count stays, whichever is written last: a message may come while what the runners
// showed before it is still to be written. Of two of one millisecond the greater stays,
// since a runner in vain ends by itself, and a job that nobody counts waits for ever. It
// is no contact, since the number may be of those runners and not of a message.
func (tx *Tx) RecordAssignedJobs(id int64, assigned int, countedAt time.Time) error {
	if assigned < 0 {
		return fmt.Errorf("a scale set has %d assigned jobs, which are never less than none", assigned)
	}
	if countedAt.IsZero() {
		return errors.New("the assigned jobs of a scale set have no moment, so nobody could tell a later count")
	}
	written, err := tx.q.SetAssignedJobs(tx.ctx, sqlitedb.SetAssignedJobsParams{
		AssignedJobs: int64(assigned), CountedAt: stamp(countedAt), Now: stamp(tx.now), ID: id})
	if err != nil || written > 0 {
		return err
	}
	_, err = tx.scaleSet(id) // It has a later count, or there is no such set.
	return err
}

// RecordStartFailure counts a start of a runner that failed, and gives how many
// did so in a row. The next one waits, also after a restart.
func (tx *Tx) RecordStartFailure(id int64, wait time.Duration) (failures int, err error) {
	err = tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		row.ConsecutiveStartFailures++
		row.StartFailingSince, row.StartRetryAt = tx.since(row.StartFailingSince), stamp(tx.now.Add(wait))
		failures = int(row.ConsecutiveStartFailures)
		return nil
	})
	return failures, err
}

// RecordStart is of a start of a runner that went well. It ends the failures in a
// row, and the wait.
func (tx *Tx) RecordStart(id int64) error {
	return tx.changeScaleSet(id, func(row *sqlitedb.ScaleSet) error {
		endStartFailures(row)
		return nil
	})
}
