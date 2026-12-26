-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: OpenRunners :many
SELECT * FROM runners WHERE state <> 'gone' OR settled_at = 0 OR left_at = 0 ORDER BY id;

-- name: Runner :one
SELECT * FROM runners WHERE id = @id;

-- name: RunnerNamed :one
SELECT * FROM runners WHERE name = @name;

-- name: Taken :one
SELECT CAST(coalesce(sum(cpu), 0) AS INTEGER) AS cpu, CAST(coalesce(sum(memory), 0) AS INTEGER) AS memory,
    CAST(coalesce(sum(swap), 0) AS INTEGER) AS swap
FROM runners WHERE state <> 'gone';

-- name: NextRunner :one
UPDATE host SET runners_made = runners_made + 1 WHERE id = 1 RETURNING runners_made;

-- name: AddRunner :one
INSERT INTO runners (id, name, purpose, scale_set, profile, image, cpu, memory, swap, state, created_at)
VALUES (@id, @name, @purpose, @scale_set, @profile, @image, @cpu, @memory, @swap, 'creating', @created_at)
RETURNING *;

-- name: SaveRunner :exec
INSERT INTO runners (id, name, purpose, scale_set, profile, image, cpu, memory, swap,
    state, created_at, ready_at, ordered_at, deadline_at, busy_at, ended_at, gone_at,
    runner_number, settled_at, left_at, exit_code, outcome, gateway_error, gateway_since, job_json)
VALUES (@id, @name, @purpose, @scale_set, @profile, @image, @cpu, @memory, @swap,
    @state, @created_at, @ready_at, @ordered_at, @deadline_at, @busy_at, @ended_at, @gone_at,
    @runner_number, @settled_at, @left_at, @exit_code, @outcome, @gateway_error, @gateway_since, @job_json)
ON CONFLICT (id) DO UPDATE SET state = excluded.state, ready_at = excluded.ready_at,
    ordered_at = excluded.ordered_at, deadline_at = excluded.deadline_at, busy_at = excluded.busy_at,
    ended_at = excluded.ended_at, gone_at = excluded.gone_at, runner_number = excluded.runner_number,
    settled_at = excluded.settled_at, left_at = excluded.left_at, exit_code = excluded.exit_code,
    outcome = excluded.outcome, gateway_error = excluded.gateway_error, gateway_since = excluded.gateway_since,
    job_json = excluded.job_json;

-- name: Settle :exec
UPDATE runners SET settled_at = @now
WHERE settled_at = 0 AND scale_set = @scale_set AND state IN ('ended', 'gone') AND ended_at < @ended_before;

-- The first condition leaves nobody out. It is that of the index runners_open,
-- which SQLite does not find by the last one.
-- name: RunnersThatStay :one
SELECT count(*) FROM runners WHERE (state <> 'gone' OR settled_at = 0 OR left_at = 0)
    AND scale_set = @scale_set AND (state <> 'gone' OR left_at = 0);

-- name: Forget :execrows
DELETE FROM runners WHERE id IN (
    SELECT old.id FROM runners AS old
    WHERE old.state = 'gone' AND old.settled_at <> 0 AND old.left_at <> 0 AND old.gone_at <= @gone_by
    LIMIT @most);
