-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: AddHost :exec
INSERT INTO host (id, instance) VALUES (1, @instance);

-- name: Instance :one
SELECT instance FROM host WHERE id = 1;
