-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: AddHost :exec
INSERT INTO host (id, instance) VALUES (1, @instance);

-- name: Instance :one
SELECT instance FROM host WHERE id = 1;

-- name: Host :one
SELECT * FROM host WHERE id = 1;

-- name: SetDisks :exec
UPDATE host SET disks_json = @disks_json, disks_at = @disks_at, disks_error = @disks_error, disks_since = @disks_since
WHERE id = 1;

-- name: SetNetworks :exec
UPDATE host SET networks_json = @networks_json, networks_at = @networks_at WHERE id = 1;

-- name: SetEngine :exec
UPDATE host SET engine_json = @engine_json WHERE id = 1;

-- name: SetProof :exec
UPDATE host SET proof_at = @proof_at, proof_failed_json = @proof_failed_json, proof_since = @proof_since WHERE id = 1;

-- name: SetAdmission :exec
UPDATE host SET admission_code = @admission_code, admission_text = @admission_text, admission_since = @admission_since
WHERE id = 1;

-- name: SetEntries :exec
UPDATE host SET entries_json = @entries_json WHERE id = 1;
