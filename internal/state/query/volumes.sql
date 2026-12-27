-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Volumes :many
SELECT * FROM cache_volumes ORDER BY last_used_at, name;

-- name: Volume :one
SELECT * FROM cache_volumes WHERE name = @name;

-- name: FreeVolume :one
SELECT name FROM cache_volumes
WHERE server = @server AND target_github_id = @target_github_id AND runner_id = 0 AND retiring = 0
ORDER BY last_used_at DESC, name LIMIT 1;

-- name: TakeVolume :exec
INSERT INTO cache_volumes (name, server, target_github_id, url, runner_id, last_used_at)
VALUES (@name, @server, @target_github_id, @url, @runner_id, @last_used_at)
ON CONFLICT (name) DO UPDATE SET url = excluded.url, runner_id = excluded.runner_id, last_used_at = excluded.last_used_at;

-- name: ReturnVolume :exec
UPDATE cache_volumes SET runner_id = 0, last_used_at = @last_used_at WHERE runner_id = @runner_id;

-- name: SetVolumeSize :execrows
UPDATE cache_volumes SET size_bytes = @size_bytes, measured_at = @measured_at WHERE name = @name;

-- name: RetireVolume :execrows
UPDATE cache_volumes SET retiring = 1 WHERE name = @name;

-- name: DeleteVolume :exec
DELETE FROM cache_volumes WHERE name = @name;
