-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- name: AddHost :exec
INSERT INTO host (id, instance) VALUES (1, @instance);

-- name: Instance :one
SELECT instance FROM host WHERE id = 1;

-- name: Host :one
SELECT * FROM host WHERE id = 1;

-- name: SetControllerHeard :exec
UPDATE host SET controller_heard_since = @controller_heard_since, starting_since = @starting_since WHERE id = 1;

-- name: SetDisks :exec
UPDATE host SET disks_json = @disks_json, disks_measured_at = @disks_measured_at,
    disks_error = @disks_error, disks_error_since = @disks_error_since
WHERE id = 1;

-- name: SetHostCIDRs :exec
UPDATE host SET host_cidrs_json = @host_cidrs_json, host_cidrs_applied_at = @host_cidrs_applied_at WHERE id = 1;

-- name: SetEngine :exec
UPDATE host SET engine_json = @engine_json WHERE id = 1;

-- name: SetIsolationCheck :exec
UPDATE host SET checked_isolation_mode = @checked_isolation_mode, isolation_checked_at = @isolation_checked_at,
    isolation_unheard_json = @isolation_unheard_json, isolation_failures_json = @isolation_failures_json,
    isolation_failing_since = @isolation_failing_since
WHERE id = 1;

-- name: SetAdmission :exec
UPDATE host SET admission_state = @admission_state, admission_code = @admission_code, admission_message = @admission_message,
    admission_changed_at = @admission_changed_at
WHERE id = 1;

-- name: SetUnservedTargets :exec
UPDATE host SET unserved_targets_json = @unserved_targets_json WHERE id = 1;
