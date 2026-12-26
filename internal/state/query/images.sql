-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Images :many
SELECT * FROM runner_images ORDER BY reference, digest;

-- name: Image :one
SELECT * FROM runner_images WHERE reference = @reference AND digest = @digest;

-- name: ImageIn :one
SELECT * FROM runner_images WHERE reference = @reference AND state = @state;

-- name: SaveImage :exec
INSERT INTO runner_images (reference, digest, version, published_at,
    state, state_at, trouble_code, trouble_text, trouble_since,
    proved_at, failures, ends_at, ends_source)
VALUES (@reference, @digest, @version, @published_at,
    @state, @state_at, @trouble_code, @trouble_text, @trouble_since,
    @proved_at, @failures, @ends_at, @ends_source)
ON CONFLICT (reference, digest) DO UPDATE SET version = excluded.version, published_at = excluded.published_at,
    state = excluded.state, state_at = excluded.state_at, trouble_code = excluded.trouble_code,
    trouble_text = excluded.trouble_text, trouble_since = excluded.trouble_since,
    proved_at = excluded.proved_at, failures = excluded.failures,
    ends_at = excluded.ends_at, ends_source = excluded.ends_source;

-- name: ImageLeaves :exec
UPDATE runner_images SET state = 'leaving', state_at = @now, trouble_code = '', trouble_text = '', trouble_since = 0
WHERE reference = @reference AND state = @state;

-- name: DeleteImage :exec
DELETE FROM runner_images WHERE reference = @reference AND digest = @digest;
