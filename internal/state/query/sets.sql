-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: Sets :many
SELECT * FROM scale_sets ORDER BY id;

-- name: Set :one
SELECT * FROM scale_sets WHERE id = @id;

-- name: SetWanted :one
SELECT * FROM scale_sets
WHERE server = @server AND scope = @scope AND address = @address AND runner_group = @runner_group
    AND profile = @profile AND architecture = @architecture AND labels_json = @labels_json AND state <> 'leaving';

-- name: NextSet :one
UPDATE host SET sets_made = sets_made + 1 WHERE id = 1 RETURNING sets_made;

-- name: SaveSet :exec
INSERT INTO scale_sets (id, name, server, scope, address, url, runner_group, group_name,
    profile, architecture, labels_json, asked_json, set_number, state,
    trouble_code, trouble_text, trouble_since, assigned, assigned_at, contact_at, failures, not_before)
VALUES (@id, @name, @server, @scope, @address, @url, @runner_group, @group_name,
    @profile, @architecture, @labels_json, @asked_json, @set_number, @state,
    @trouble_code, @trouble_text, @trouble_since, @assigned, @assigned_at, @contact_at, @failures, @not_before)
ON CONFLICT (id) DO UPDATE SET url = excluded.url, group_name = excluded.group_name, asked_json = excluded.asked_json,
    set_number = excluded.set_number, state = excluded.state,
    trouble_code = excluded.trouble_code, trouble_text = excluded.trouble_text, trouble_since = excluded.trouble_since,
    assigned = excluded.assigned, assigned_at = excluded.assigned_at, contact_at = excluded.contact_at,
    failures = excluded.failures, not_before = excluded.not_before;

-- name: DeleteSet :exec
DELETE FROM scale_sets WHERE id = @id;
