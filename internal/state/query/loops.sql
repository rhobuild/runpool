-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Loops :many
SELECT * FROM loops;

-- name: Loop :one
SELECT * FROM loops WHERE name = @name;

-- name: SaveLoop :exec
INSERT INTO loops (name, last_heartbeat_at, error, error_since) VALUES (@name, @last_heartbeat_at, @error, @error_since)
ON CONFLICT (name) DO UPDATE SET last_heartbeat_at = excluded.last_heartbeat_at, error = excluded.error,
    error_since = excluded.error_since;
