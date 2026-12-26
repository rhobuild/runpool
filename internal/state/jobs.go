// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Job is the job of a runner, as GitHub names it. It is for a person to read:
// that there is one decides something, and never what it says.
type Job struct {
	Repository string   `json:"repository"` // with its owner
	Name       string   `json:"name"`
	Run        int64    `json:"run"`
	Labels     []string `json:"labels"` // that it asked for
	Result     string   `json:"result"` // empty until GitHub says one
}

// JobStarted keeps which job GitHub gave a runner. It may come late, so also
// after the job is over, and the result stays.
func (tx *Tx) JobStarted(runner string, job Job) error {
	return tx.keepJob(runner, func(row *sqlitedb.Runner, before Job) Job {
		job.Result = before.Result
		return job
	})
}

// JobCompleted keeps how the job of a runner ended, which settles it: from now on
// no number of GitHub has it. It names the job too, since JobStarted may be lost.
func (tx *Tx) JobCompleted(runner string, job Job) error {
	return tx.keepJob(runner, func(row *sqlitedb.Runner, _ Job) Job {
		row.SettledAt = tx.since(row.SettledAt)
		return job
	})
}

func (tx *Tx) keepJob(name string, change func(row *sqlitedb.Runner, before Job) Job) error {
	row, err := tx.q.RunnerNamed(tx.ctx, name)
	if err != nil {
		return runnerError(name, err)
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
		if left -= len(label) + 1; left < 0 {
			break
		}
		held = append(held, label)
	}
	return held
}

// Settle is of the runners of a set that ended before a moment: the number that
// GitHub says of the set has their jobs no more.
func (tx *Tx) Settle(set int64, endedBefore time.Time) error {
	return tx.q.Settle(tx.ctx, sqlitedb.SettleParams{Now: stamp(tx.now), ScaleSet: inSet(set), EndedBefore: stamp(endedBefore)})
}
