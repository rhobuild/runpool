-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: ScaleSets :many
SELECT * FROM scale_sets ORDER BY id;

-- name: ScaleSet :one
SELECT * FROM scale_sets WHERE id = @id;

-- name: WantedScaleSet :one
SELECT * FROM scale_sets
WHERE server = @server AND scope = @scope AND target_github_id = @target_github_id
    AND runner_group_github_id = @runner_group_github_id AND profile = @profile AND architecture = @architecture
    AND additional_labels_json = @additional_labels_json AND state <> 'retiring';

-- name: NextScaleSetID :one
UPDATE host SET highest_scale_set_id = highest_scale_set_id + 1 WHERE id = 1 RETURNING highest_scale_set_id;

-- name: SaveScaleSet :exec
INSERT INTO scale_sets (id, name, server, scope, target_github_id, url, runner_group_github_id, runner_group_name,
    profile, architecture, additional_labels_json, labels_last_requested_at_json, github_id, state,
    error_code, error_message, error_since, assigned_jobs, assigned_jobs_counted_at, last_contact_at,
    consecutive_start_failures, start_retry_at)
VALUES (@id, @name, @server, @scope, @target_github_id, @url, @runner_group_github_id, @runner_group_name,
    @profile, @architecture, @additional_labels_json, @labels_last_requested_at_json, @github_id, @state,
    @error_code, @error_message, @error_since, @assigned_jobs, @assigned_jobs_counted_at, @last_contact_at,
    @consecutive_start_failures, @start_retry_at)
ON CONFLICT (id) DO UPDATE SET url = excluded.url, runner_group_name = excluded.runner_group_name,
    labels_last_requested_at_json = excluded.labels_last_requested_at_json,
    github_id = excluded.github_id, state = excluded.state,
    error_code = excluded.error_code, error_message = excluded.error_message, error_since = excluded.error_since,
    assigned_jobs = excluded.assigned_jobs, assigned_jobs_counted_at = excluded.assigned_jobs_counted_at,
    last_contact_at = excluded.last_contact_at, consecutive_start_failures = excluded.consecutive_start_failures,
    start_retry_at = excluded.start_retry_at;

-- name: DeleteScaleSet :exec
DELETE FROM scale_sets WHERE id = @id;
