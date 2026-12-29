-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: OpenRunners :many
SELECT * FROM runners WHERE state <> 'removed' OR absent_from_assigned_jobs_since = 0 OR absent_at_github_since = 0 ORDER BY id;

-- The conditions of the next two are those of the index runners_of_jobs, which is all that the second one reads.
-- name: LastJobs :many
SELECT * FROM runners
WHERE state = 'removed' AND absent_from_assigned_jobs_since <> 0 AND absent_at_github_since <> 0
    AND (first_busy_at <> 0 OR job_json <> '{}')
ORDER BY removed_at DESC, id DESC LIMIT @most;

-- name: CountJobs :one
SELECT count(*) FROM runners
WHERE state = 'removed' AND absent_from_assigned_jobs_since <> 0 AND absent_at_github_since <> 0
    AND (first_busy_at <> 0 OR job_json <> '{}');

-- name: Runner :one
SELECT * FROM runners WHERE id = @id;

-- name: RunnerNamed :one
SELECT * FROM runners WHERE name = @name;

-- name: TakenResources :one
SELECT CAST(coalesce(sum(nano_cpus), 0) AS INTEGER) AS nano_cpus, CAST(coalesce(sum(memory_bytes), 0) AS INTEGER) AS memory_bytes,
    CAST(coalesce(sum(swap_bytes), 0) AS INTEGER) AS swap_bytes
FROM runners WHERE state <> 'removed';

-- name: RunnersInImage :one
SELECT count(*) FROM runners WHERE state <> 'removed' AND image_reference = @image_reference AND image_digest = @image_digest;

-- name: NextRunnerID :one
UPDATE host SET highest_runner_id = highest_runner_id + 1 WHERE id = 1 RETURNING highest_runner_id;

-- name: AddRunner :one
INSERT INTO runners (id, name, purpose, scale_set_id, profile, image_reference, image_digest, runner_version,
    nano_cpus, memory_bytes, swap_bytes, state, created_at)
VALUES (@id, @name, @purpose, @scale_set_id, @profile, @image_reference, @image_digest, @runner_version,
    @nano_cpus, @memory_bytes, @swap_bytes, 'creating', @created_at)
RETURNING *;

-- name: SaveRunner :exec
INSERT INTO runners (id, name, purpose, scale_set_id, profile, image_reference, image_digest, runner_version,
    nano_cpus, memory_bytes, swap_bytes,
    state, created_at, provisioned_at, registered_at, stop_due_at, first_busy_at, finished_at, removed_at,
    github_id, absent_from_assigned_jobs_since, absent_at_github_since,
    exit_code, stop_reason, gateway_error, gateway_error_since, job_json)
VALUES (@id, @name, @purpose, @scale_set_id, @profile, @image_reference, @image_digest, @runner_version,
    @nano_cpus, @memory_bytes, @swap_bytes,
    @state, @created_at, @provisioned_at, @registered_at, @stop_due_at, @first_busy_at, @finished_at, @removed_at,
    @github_id, @absent_from_assigned_jobs_since, @absent_at_github_since,
    @exit_code, @stop_reason, @gateway_error, @gateway_error_since, @job_json)
ON CONFLICT (id) DO UPDATE SET state = excluded.state, provisioned_at = excluded.provisioned_at,
    registered_at = excluded.registered_at, stop_due_at = excluded.stop_due_at, first_busy_at = excluded.first_busy_at,
    finished_at = excluded.finished_at, removed_at = excluded.removed_at, github_id = excluded.github_id,
    absent_from_assigned_jobs_since = excluded.absent_from_assigned_jobs_since,
    absent_at_github_since = excluded.absent_at_github_since, exit_code = excluded.exit_code,
    stop_reason = excluded.stop_reason, gateway_error = excluded.gateway_error,
    gateway_error_since = excluded.gateway_error_since, job_json = excluded.job_json;

-- The + keeps SQLite, here and in the next one, from the index runners_of_scale_set, by
-- which it would read the whole history of the set.
-- name: RecordJobsUncounted :exec
UPDATE runners SET absent_from_assigned_jobs_since = @now
WHERE absent_from_assigned_jobs_since = 0 AND +scale_set_id = @scale_set_id AND state IN ('finished', 'removed')
    AND finished_at < @finished_before;

-- The first condition leaves nobody out. It is that of the index runners_open,
-- which SQLite does not find by the last one.
-- name: RunnersThatStay :one
SELECT count(*) FROM runners
WHERE (state <> 'removed' OR absent_from_assigned_jobs_since = 0 OR absent_at_github_since = 0)
    AND +scale_set_id = @scale_set_id AND (state <> 'removed' OR absent_at_github_since = 0);

-- name: DeleteOldRunners :execrows
DELETE FROM runners WHERE id IN (
    SELECT old.id FROM runners AS old
    WHERE old.state = 'removed' AND old.absent_from_assigned_jobs_since <> 0 AND old.absent_at_github_since <> 0
        AND old.removed_at <= @removed_until
    ORDER BY old.removed_at LIMIT @most);
