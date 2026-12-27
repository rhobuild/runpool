-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Images :many
SELECT * FROM runner_images ORDER BY reference, digest;

-- name: Image :one
SELECT * FROM runner_images WHERE reference = @reference AND digest = @digest;

-- name: ImageIn :one
SELECT * FROM runner_images WHERE reference = @reference AND state = @state;

-- name: SaveImage :exec
INSERT INTO runner_images (reference, digest, runner_version, runner_published_at,
    state, state_at, error_code, error_message, error_since,
    check_passed_at, consecutive_start_failures, runner_eol_at, runner_eol_source)
VALUES (@reference, @digest, @runner_version, @runner_published_at,
    @state, @state_at, @error_code, @error_message, @error_since,
    @check_passed_at, @consecutive_start_failures, @runner_eol_at, @runner_eol_source)
ON CONFLICT (reference, digest) DO UPDATE SET
    runner_version = excluded.runner_version, runner_published_at = excluded.runner_published_at,
    state = excluded.state, state_at = excluded.state_at, error_code = excluded.error_code,
    error_message = excluded.error_message, error_since = excluded.error_since,
    check_passed_at = excluded.check_passed_at, consecutive_start_failures = excluded.consecutive_start_failures,
    runner_eol_at = excluded.runner_eol_at, runner_eol_source = excluded.runner_eol_source;

-- name: RetireImage :exec
UPDATE runner_images SET state = 'retiring', state_at = @now, error_code = '', error_message = '', error_since = 0
WHERE reference = @reference AND state = @state;

-- name: DeleteImage :exec
DELETE FROM runner_images WHERE reference = @reference AND digest = @digest;
