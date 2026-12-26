-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Volumes :many
SELECT * FROM cache_volumes ORDER BY used_at, name;

-- name: Volume :one
SELECT * FROM cache_volumes WHERE name = @name;

-- name: FreeVolume :one
SELECT name FROM cache_volumes WHERE server = @server AND address = @address AND runner = 0 AND leaving = 0
ORDER BY used_at DESC, name LIMIT 1;

-- name: NextVolume :one
UPDATE host SET volumes_made = volumes_made + 1 WHERE id = 1 RETURNING volumes_made, instance;

-- name: TakeVolume :exec
INSERT INTO cache_volumes (name, server, address, url, runner, used_at)
VALUES (@name, @server, @address, @url, @runner, @used_at)
ON CONFLICT (name) DO UPDATE SET url = excluded.url, runner = excluded.runner, used_at = excluded.used_at;

-- name: ReturnVolume :exec
UPDATE cache_volumes SET runner = 0, used_at = @used_at WHERE runner = @runner;

-- name: MeasureVolume :execrows
UPDATE cache_volumes SET bytes = @bytes, measured_at = @measured_at WHERE name = @name;

-- name: RetireVolume :execrows
UPDATE cache_volumes SET leaving = 1 WHERE name = @name;

-- name: DeleteVolume :exec
DELETE FROM cache_volumes WHERE name = @name;
