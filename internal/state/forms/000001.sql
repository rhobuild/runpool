-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- A moment (_at, _since) is in milliseconds since 1970, and 0 is never. What
-- ends in _json is a list or an object, and the program refuses to read one with
-- a field that it does not know, so a new field needs a new form.

-- The instance to which the store belongs, and what is known of its machine, in
-- one row. A failure leaves what was known before it, with the moment of that.
CREATE TABLE host (
    id                      INTEGER PRIMARY KEY CHECK (id = 1),
    instance                TEXT NOT NULL,

    disks_json              TEXT NOT NULL DEFAULT '[]',
    disks_measured_at       INTEGER NOT NULL DEFAULT 0,
    disks_error             TEXT NOT NULL DEFAULT '',
    disks_error_since       INTEGER NOT NULL DEFAULT 0,

    -- The machine's own networks, which no job may reach, and none of Docker's.
    host_cidrs_json         TEXT NOT NULL DEFAULT '[]',
    host_cidrs_applied_at   INTEGER NOT NULL DEFAULT 0,

    engine_json             TEXT NOT NULL DEFAULT '{}',
    isolation_checked_at    INTEGER NOT NULL DEFAULT 0,
    isolation_failures_json TEXT NOT NULL DEFAULT '[]',
    isolation_failing_since INTEGER NOT NULL DEFAULT 0,

    -- Open when it was judged and has no code, so it is closed until then.
    admission_code          TEXT NOT NULL DEFAULT '',
    admission_message       TEXT NOT NULL DEFAULT '',
    admission_changed_at    INTEGER NOT NULL DEFAULT 0,

    -- Each address with a runner group of the configuration for which there is no
    -- scale set, and why.
    unserved_targets_json   TEXT NOT NULL DEFAULT '[]',

    -- The id of the last scale set, which stays when its row is deleted. No other
    -- set ever takes it, since GitHub may still have the one that did.
    highest_scale_set_id    INTEGER NOT NULL DEFAULT 0,
    -- And that of the last runner, so that a late word about one whose row is
    -- deleted never reaches another. SQLite's own count is lost when a move makes a
    -- table again.
    highest_runner_id       INTEGER NOT NULL DEFAULT 0
) STRICT;

-- The scale sets, each from before GitHub is asked for it until it is deleted
-- there. A server counts the ids of repositories and of organizations apart, and
-- those of the sets begin again in each of them, so no id of GitHub says by itself
-- whose it is.
CREATE TABLE scale_sets (
    id                            INTEGER PRIMARY KEY,
    name                          TEXT NOT NULL UNIQUE,

    server                        TEXT NOT NULL,
    scope                         TEXT NOT NULL,
    -- GitHub's id of the target, which a new name does not change. An enterprise
    -- has its name here.
    target_github_id              TEXT NOT NULL COLLATE NOCASE,
    url                           TEXT NOT NULL,
    runner_group_github_id        INTEGER NOT NULL,
    runner_group_name             TEXT NOT NULL,
    profile                       TEXT NOT NULL COLLATE NOCASE,
    architecture                  TEXT NOT NULL,
    -- Those beside the name of the profile, sorted, so one list has one text.
    additional_labels_json        TEXT NOT NULL COLLATE NOCASE,
    labels_last_requested_at_json TEXT NOT NULL DEFAULT '{}',

    github_id                     INTEGER NOT NULL DEFAULT 0, -- 0 until GitHub gave one
    state                         TEXT NOT NULL CHECK (state IN ('creating', 'serving', 'failed', 'retiring')),
    error_code                    TEXT NOT NULL DEFAULT '',
    error_message                 TEXT NOT NULL DEFAULT '',
    error_since                   INTEGER NOT NULL DEFAULT 0,

    assigned_jobs                 INTEGER NOT NULL DEFAULT 0,
    assigned_jobs_counted_at      INTEGER NOT NULL DEFAULT 0,
    last_contact_at               INTEGER NOT NULL DEFAULT 0,

    consecutive_start_failures    INTEGER NOT NULL DEFAULT 0,
    start_retry_at                INTEGER NOT NULL DEFAULT 0 -- no runner of it starts before
) STRICT;

-- What is wanted has one scale set, beside any number that are retiring.
CREATE UNIQUE INDEX scale_sets_wanted
    ON scale_sets (server, scope, target_github_id, runner_group_github_id, profile, architecture, additional_labels_json)
    WHERE state <> 'retiring';

CREATE UNIQUE INDEX scale_sets_at_github ON scale_sets (server, scope, target_github_id, github_id) WHERE github_id <> 0;

-- The images that jobs run in, each by the name that it is asked by and by its
-- digest. The engine keeps no word of who pulled an image, so its row alone says
-- that Runpool did, and stays until the image is out of the engine.
CREATE TABLE runner_images (
    reference                  TEXT NOT NULL,
    digest                     TEXT NOT NULL,
    runner_version             TEXT NOT NULL DEFAULT '',
    runner_published_at        INTEGER NOT NULL DEFAULT 0,

    state                      TEXT NOT NULL CHECK (state IN ('candidate', 'current', 'previous', 'failed', 'retiring')),
    state_at                   INTEGER NOT NULL DEFAULT 0,
    error_code                 TEXT NOT NULL DEFAULT '',
    error_message              TEXT NOT NULL DEFAULT '',
    error_since                INTEGER NOT NULL DEFAULT 0,

    check_passed_at            INTEGER NOT NULL DEFAULT 0,
    consecutive_start_failures INTEGER NOT NULL DEFAULT 0,

    runner_eol_at              INTEGER NOT NULL DEFAULT 0,
    runner_eol_source          TEXT NOT NULL DEFAULT '',

    PRIMARY KEY (reference, digest)
) STRICT;

-- A name has one image in each state, and any number that are retiring.
CREATE UNIQUE INDEX runner_images_in_state ON runner_images (reference, state) WHERE state <> 'retiring';

-- The runners, each from before its containers are made. Its row is its place on
-- the machine until it is removed, and what is known of it after.
CREATE TABLE runners (
    id                              INTEGER PRIMARY KEY,
    name                            TEXT NOT NULL UNIQUE,
    purpose                         TEXT NOT NULL CHECK (purpose IN ('job', 'probe')),
    -- The id of its set, or 0 for a probe that is of none. No other set ever has it,
    -- so it stays once the set is deleted. A foreign key would empty it, and write
    -- each row of a long history again.
    scale_set_id                    INTEGER NOT NULL,
    profile                         TEXT NOT NULL,
    image_digest                    TEXT NOT NULL,
    nano_cpus                       INTEGER NOT NULL, -- billionths of a processor
    memory_bytes                    INTEGER NOT NULL,
    swap_bytes                      INTEGER NOT NULL,

    state                           TEXT NOT NULL
        CHECK (state IN ('creating', 'provisioned', 'registered', 'finished', 'removed')),
    created_at                      INTEGER NOT NULL,
    provisioned_at                  INTEGER NOT NULL DEFAULT 0,
    registered_at                   INTEGER NOT NULL DEFAULT 0,
    stop_due_at                     INTEGER NOT NULL DEFAULT 0,
    first_busy_at                   INTEGER NOT NULL DEFAULT 0,
    finished_at                     INTEGER NOT NULL DEFAULT 0,
    removed_at                      INTEGER NOT NULL DEFAULT 0,

    -- GitHub's own id of it, 0 until it gave one; since when assigned_jobs of its
    -- set, which GitHub counts, has no job of it; and since when GitHub has no such
    -- runner, also when it never had one.
    github_id                       INTEGER NOT NULL DEFAULT 0,
    absent_from_assigned_jobs_since INTEGER NOT NULL DEFAULT 0,
    absent_at_github_since          INTEGER NOT NULL DEFAULT 0,

    exit_code                       INTEGER, -- NULL while nobody has seen it, since 0 is a good end
    stop_reason                     TEXT NOT NULL DEFAULT '', -- why Runpool stopped it, when it did
    gateway_error                   TEXT NOT NULL DEFAULT '',
    gateway_error_since             INTEGER NOT NULL DEFAULT 0,
    job_json                        TEXT NOT NULL DEFAULT '{}'
) STRICT;

-- What is still open, beside a history that is much longer.
CREATE INDEX runners_open ON runners (id)
    WHERE state <> 'removed' OR absent_from_assigned_jobs_since = 0 OR absent_at_github_since = 0;

-- The cache volumes, each from before the engine makes it until it is out of the
-- engine. One that is retiring is given to nobody, and goes once no runner has it.
CREATE TABLE cache_volumes (
    -- It is drawn, and no count gives it: with a former copy of the store the count
    -- would begin again, and the engine still has what was made since.
    name             TEXT NOT NULL PRIMARY KEY,
    -- The one repository whose jobs use it, by GitHub's id of it.
    server           TEXT NOT NULL,
    target_github_id TEXT NOT NULL,
    url              TEXT NOT NULL,

    -- The id of the runner that has it, which is never a removed one, or 0 while it
    -- is free.
    runner_id        INTEGER NOT NULL,
    last_used_at     INTEGER NOT NULL,
    retiring         INTEGER NOT NULL DEFAULT 0 CHECK (retiring IN (0, 1)),

    size_bytes       INTEGER NOT NULL DEFAULT 0,
    measured_at      INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE UNIQUE INDEX cache_volumes_taken ON cache_volumes (runner_id) WHERE runner_id <> 0;

-- The last heartbeat of each loop of the controller, and since when its passes
-- fail. A new loop needs no new form.
CREATE TABLE loops (
    name              TEXT NOT NULL PRIMARY KEY,
    last_heartbeat_at INTEGER NOT NULL,
    error             TEXT NOT NULL DEFAULT '',
    error_since       INTEGER NOT NULL DEFAULT 0
) STRICT;
