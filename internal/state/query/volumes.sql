-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Volumes :many
SELECT sqlc.embed(cache_volumes), sqlc.embed(targets)
FROM cache_volumes JOIN targets ON targets.id = cache_volumes.target_id ORDER BY cache_volumes.last_used_at, cache_volumes.name;

-- name: Volume :one
SELECT * FROM cache_volumes WHERE name = @name;

-- name: VolumeOfRunner :one
SELECT name FROM cache_volumes WHERE runner_id = @runner_id;

-- name: FreeVolume :one
SELECT name FROM cache_volumes WHERE target_id = @target_id AND runner_id IS NULL AND retiring = 0
ORDER BY last_used_at DESC, name LIMIT 1;

-- name: TakeVolume :exec
INSERT INTO cache_volumes (name, target_id, runner_id, last_used_at) VALUES (@name, @target_id, @runner_id, @last_used_at)
ON CONFLICT (name) DO UPDATE SET runner_id = excluded.runner_id, last_used_at = excluded.last_used_at;

-- name: ReturnVolume :exec
UPDATE cache_volumes SET runner_id = NULL, last_used_at = @last_used_at WHERE runner_id = @runner_id;

-- name: SetVolumeSize :execrows
UPDATE cache_volumes SET size_bytes = @size_bytes, measured_at = @measured_at WHERE name = @name;

-- name: RetireVolume :execrows
UPDATE cache_volumes SET retiring = 1 WHERE name = @name;

-- name: DeleteVolume :exec
DELETE FROM cache_volumes WHERE name = @name;
