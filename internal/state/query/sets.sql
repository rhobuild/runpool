-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: ScaleSets :many
SELECT sqlc.embed(scale_sets), sqlc.embed(targets)
FROM scale_sets JOIN targets ON targets.id = scale_sets.target_id ORDER BY scale_sets.id;

-- One that is retired is found by ScaleSets alone, since nothing is to be written in it.
-- name: ScaleSet :one
SELECT * FROM scale_sets WHERE id = @id AND state <> 'retired';

-- The states are in the words of the index, or SQLite does not find the row by it.
-- name: WantedScaleSet :one
SELECT * FROM scale_sets
WHERE target_id = @target_id AND runner_group_github_id = @runner_group_github_id AND profile = @profile
    AND architecture = @architecture AND additional_labels_json = @additional_labels_json AND state NOT IN ('retiring', 'retired');

-- name: OtherScaleSetAtGitHub :one
SELECT name FROM scale_sets
WHERE target_id = @target_id AND github_id = @github_id AND github_id <> 0 AND state <> 'retired' AND id <> @id;

-- name: NextScaleSetID :one
UPDATE host SET highest_scale_set_id = highest_scale_set_id + 1 WHERE id = 1 RETURNING highest_scale_set_id;

-- name: SaveScaleSet :exec
INSERT INTO scale_sets (id, name, target_id, runner_group_github_id, runner_group_name, runner_group_public,
    profile, architecture, additional_labels_json, labels_last_requested_at_json, github_id, state, state_changed_at,
    error_code, error_message, error_since, assigned_jobs, assigned_jobs_counted_at, last_contact_at,
    session_error, session_changed_at, consecutive_start_failures, start_failing_since, start_retry_at,
    runner_error, runner_error_since, runner_error_until)
VALUES (@id, @name, @target_id, @runner_group_github_id, @runner_group_name, @runner_group_public,
    @profile, @architecture, @additional_labels_json, @labels_last_requested_at_json, @github_id, @state, @state_changed_at,
    @error_code, @error_message, @error_since, @assigned_jobs, @assigned_jobs_counted_at, @last_contact_at,
    @session_error, @session_changed_at, @consecutive_start_failures, @start_failing_since, @start_retry_at,
    @runner_error, @runner_error_since, @runner_error_until)
ON CONFLICT (id) DO UPDATE SET runner_group_name = excluded.runner_group_name, runner_group_public = excluded.runner_group_public,
    labels_last_requested_at_json = excluded.labels_last_requested_at_json,
    github_id = excluded.github_id, state = excluded.state, state_changed_at = excluded.state_changed_at,
    error_code = excluded.error_code, error_message = excluded.error_message, error_since = excluded.error_since,
    assigned_jobs = excluded.assigned_jobs, assigned_jobs_counted_at = excluded.assigned_jobs_counted_at,
    last_contact_at = excluded.last_contact_at, session_error = excluded.session_error, session_changed_at = excluded.session_changed_at,
    consecutive_start_failures = excluded.consecutive_start_failures, start_failing_since = excluded.start_failing_since,
    start_retry_at = excluded.start_retry_at, runner_error = excluded.runner_error, runner_error_since = excluded.runner_error_since,
    runner_error_until = excluded.runner_error_until;

-- The two that come with each answer of GitHub touch no index, so each writes the one page of the row.
-- name: SetLastContact :execrows
UPDATE scale_sets SET last_contact_at = @now WHERE id = @id AND state <> 'retired';

-- A later count stays, unless its moment is to come: that is of a clock that was put back.
-- name: SetAssignedJobs :execrows
UPDATE scale_sets SET assigned_jobs = @assigned_jobs, assigned_jobs_counted_at = @counted_at
WHERE id = @id AND state <> 'retired'
  AND ((assigned_jobs_counted_at, assigned_jobs) < (@counted_at, @assigned_jobs) OR assigned_jobs_counted_at > @now);

-- These two come each minute, or with each job, and most often there is nothing to end.
-- name: EndSessionError :exec
UPDATE scale_sets SET session_error = '', session_changed_at = @now WHERE id = @id AND session_error <> '';

-- name: EndRunnerError :exec
UPDATE scale_sets SET runner_error = '', runner_error_since = 0, runner_error_until = 0 WHERE id = @id AND runner_error <> '';

-- name: DeleteOldScaleSets :exec
DELETE FROM scale_sets WHERE state = 'retired' AND NOT EXISTS (SELECT 1 FROM runners WHERE scale_set_id = scale_sets.id);
