// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Job is the job of a runner, as GitHub names it. It is for a person to read:
// that there is one decides something, and never what it says.
type Job struct {
	Repository string   `json:"repository"` // with its owner
	Name       string   `json:"name"`
	RunID      int64    `json:"runID"`
	Labels     []string `json:"labels"` // that it asked for
	Result     string   `json:"result"` // empty until GitHub says one
}

// RecordJobStarted keeps which job GitHub gave a runner of a set. It may come late, so
// also after the job is over, and the result stays.
func (tx *Tx) RecordJobStarted(scaleSetID int64, runner string, job Job) error {
	return tx.keepJob(scaleSetID, runner, func(row *sqlitedb.Runner, before Job) Job {
		job.Result = before.Result
		return job
	})
}

// RecordJobCompleted keeps how the job of a runner of a set ended. From now on GitHub
// counts it no more among the assigned jobs. It names the job too, since
// RecordJobStarted may be lost.
func (tx *Tx) RecordJobCompleted(scaleSetID int64, runner string, job Job) error {
	return tx.keepJob(scaleSetID, runner, func(row *sqlitedb.Runner, _ Job) Job {
		row.AbsentFromAssignedJobsSince = tx.since(row.AbsentFromAssignedJobsSince)
		return job
	})
}

// keepJob writes what change makes of the job of a runner, which has to be of the set whose
// message names it: the runner of another set would leave the count of that one, and be
// stopped with its job.
func (tx *Tx) keepJob(scaleSetID int64, name string, change func(row *sqlitedb.Runner, before Job) Job) error {
	row, err := tx.q.RunnerNamed(tx.ctx, name)
	if err != nil {
		return runnerError(name, err)
	}
	if row.ScaleSetID != key(scaleSetID) {
		return fmt.Errorf("%w: a runner %s of the scale set of the row %d", ErrNotFound, name, scaleSetID)
	}
	var before Job
	if err := decode("job_json", row.JobJSON, &before); err != nil {
		return err
	}
	job := change(&row, before)
	job.Repository, job.Name, job.Result = cut(job.Repository), cut(job.Name), cut(job.Result)
	job.Labels = cutLabels(job.Labels)
	if row.JobJSON, err = encode(job); err != nil {
		return err
	}
	return tx.saveRunner(row)
}

// cutLabels holds the labels of a job to the limit of one text, all together.
func cutLabels(labels []string) (held []string) {
	left := textLimit
	for _, label := range labels {
		label = cut(label)
		if left -= len(label) + 1; left < 0 {
			break
		}
		held = append(held, label)
	}
	return held
}

// RecordJobsUncounted is of the runners of a set that finished before a moment:
// GitHub counts their jobs no more among the assigned ones of the set.
func (tx *Tx) RecordJobsUncounted(scaleSetID int64, finishedBefore time.Time) error {
	if _, err := tx.scaleSet(scaleSetID); err != nil {
		return err
	}
	return tx.q.RecordJobsUncounted(tx.ctx, sqlitedb.RecordJobsUncountedParams{
		Now: stamp(tx.now), ScaleSetID: key(scaleSetID), FinishedBefore: stamp(finishedBefore)})
}
