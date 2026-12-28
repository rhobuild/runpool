-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: SaveTarget :one
INSERT INTO targets (server, scope, github_id, enterprise_slug, url) VALUES (@server, @scope, @github_id, @enterprise_slug, @url)
ON CONFLICT (server, scope, github_id, enterprise_slug) DO UPDATE SET server = excluded.server,
    enterprise_slug = excluded.enterprise_slug, url = excluded.url
RETURNING id;

-- name: Target :one
SELECT * FROM targets WHERE id = @id;

-- name: DeleteUnusedTargets :exec
DELETE FROM targets
WHERE NOT EXISTS (SELECT 1 FROM scale_sets WHERE target_id = targets.id)
    AND NOT EXISTS (SELECT 1 FROM cache_volumes WHERE target_id = targets.id);
