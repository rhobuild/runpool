-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- A moment (_at, _since) is in milliseconds since 1970, and 0 is never. What
-- ends in _json is a list or an object, and the program refuses to read one with
-- a field that it does not know, so a new field needs a new form.

-- The instance to which the store belongs, and what is known of its machine, in
-- one row. A failure leaves what was known before it, with the moment of that.
CREATE TABLE host (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    instance          TEXT NOT NULL,

    disks_json        TEXT NOT NULL DEFAULT '[]',
    disks_at          INTEGER NOT NULL DEFAULT 0,
    disks_error       TEXT NOT NULL DEFAULT '',
    disks_since       INTEGER NOT NULL DEFAULT 0,

    networks_json     TEXT NOT NULL DEFAULT '[]',
    networks_at       INTEGER NOT NULL DEFAULT 0,

    engine_json       TEXT NOT NULL DEFAULT '{}',
    proof_at          INTEGER NOT NULL DEFAULT 0,
    proof_failed_json TEXT NOT NULL DEFAULT '[]',
    proof_since       INTEGER NOT NULL DEFAULT 0,

    -- Open when it was judged and has no code, so it is closed until then.
    admission_code    TEXT NOT NULL DEFAULT '',
    admission_text    TEXT NOT NULL DEFAULT '',
    admission_since   INTEGER NOT NULL DEFAULT 0,

    -- The entries of the configuration that are closed and have no scale set.
    entries_json      TEXT NOT NULL DEFAULT '[]',

    -- How many scale sets it ever had. The next one takes the next number, since
    -- GitHub may still have one whose row is gone.
    sets_made         INTEGER NOT NULL DEFAULT 0,
    -- And how many runners, so that a late word about one whose row is gone never
    -- reaches another. SQLite's own count is lost when a move makes a table again.
    runners_made      INTEGER NOT NULL DEFAULT 0
) STRICT;

-- The scale sets, each from before GitHub is asked for it until it is deleted
-- there. A server numbers repositories and organizations apart, and the sets of
-- each of them begin again, so no number says by itself which one it is.
CREATE TABLE scale_sets (
    id            INTEGER PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,

    server        TEXT NOT NULL,
    scope         TEXT NOT NULL,
    -- GitHub's number of it, which a new name does not change. An enterprise has
    -- its name here.
    address       TEXT NOT NULL COLLATE NOCASE,
    url           TEXT NOT NULL,
    runner_group  INTEGER NOT NULL,
    group_name    TEXT NOT NULL,
    profile       TEXT NOT NULL COLLATE NOCASE,
    architecture  TEXT NOT NULL,
    -- Those beside the name of the profile, sorted, so one list has one text.
    labels_json   TEXT NOT NULL COLLATE NOCASE,
    asked_json    TEXT NOT NULL DEFAULT '{}',

    set_number    INTEGER NOT NULL DEFAULT 0, -- 0 until GitHub gave one
    state         TEXT NOT NULL CHECK (state IN ('wanted', 'serving', 'refused', 'leaving')),
    trouble_code  TEXT NOT NULL DEFAULT '',
    trouble_text  TEXT NOT NULL DEFAULT '',
    trouble_since INTEGER NOT NULL DEFAULT 0,

    assigned      INTEGER NOT NULL DEFAULT 0,
    assigned_at   INTEGER NOT NULL DEFAULT 0,
    contact_at    INTEGER NOT NULL DEFAULT 0,

    failures      INTEGER NOT NULL DEFAULT 0,
    not_before    INTEGER NOT NULL DEFAULT 0
) STRICT;

-- What is wanted has one scale set, beside any number that leave.
CREATE UNIQUE INDEX scale_sets_wanted
    ON scale_sets (server, scope, address, runner_group, profile, architecture, labels_json)
    WHERE state <> 'leaving';

CREATE UNIQUE INDEX scale_sets_at_github ON scale_sets (server, scope, address, set_number) WHERE set_number <> 0;

-- The images that jobs run in, each by the name that it is asked by and by its
-- digest. The engine keeps no word of who pulled an image, so its row alone says
-- that Runpool did, and stays until the image is out of the engine.
CREATE TABLE runner_images (
    reference     TEXT NOT NULL,
    digest        TEXT NOT NULL,
    version       TEXT NOT NULL DEFAULT '',
    published_at  INTEGER NOT NULL DEFAULT 0,

    state         TEXT NOT NULL CHECK (state IN ('candidate', 'in_force', 'previous', 'refused', 'leaving')),
    state_at      INTEGER NOT NULL DEFAULT 0,
    trouble_code  TEXT NOT NULL DEFAULT '',
    trouble_text  TEXT NOT NULL DEFAULT '',
    trouble_since INTEGER NOT NULL DEFAULT 0,

    proved_at     INTEGER NOT NULL DEFAULT 0,
    failures      INTEGER NOT NULL DEFAULT 0,

    ends_at       INTEGER NOT NULL DEFAULT 0,
    ends_source   TEXT NOT NULL DEFAULT '',

    PRIMARY KEY (reference, digest)
) STRICT;

-- A name has one image in each state, and any number that leave.
CREATE UNIQUE INDEX runner_images_in_state ON runner_images (reference, state) WHERE state <> 'leaving';

-- The runners, each from before its containers are made. Its row is its place on
-- the machine until it is gone, and what is known of it after.
CREATE TABLE runners (
    id            INTEGER PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,
    purpose       TEXT NOT NULL CHECK (purpose IN ('job', 'proof')),
    -- The id of its set, or 0 for a proof that is of none. No other set ever has it,
    -- so it stays once the set is deleted. A foreign key would empty it, and write
    -- each row of a long history again.
    scale_set     INTEGER NOT NULL,
    profile       TEXT NOT NULL,
    image         TEXT NOT NULL,
    cpu           INTEGER NOT NULL,
    memory        INTEGER NOT NULL,
    swap          INTEGER NOT NULL,

    state         TEXT NOT NULL CHECK (state IN ('creating', 'ready', 'ordered', 'ended', 'gone')),
    created_at    INTEGER NOT NULL,
    ready_at      INTEGER NOT NULL DEFAULT 0,
    ordered_at    INTEGER NOT NULL DEFAULT 0,
    deadline_at   INTEGER NOT NULL DEFAULT 0,
    busy_at       INTEGER NOT NULL DEFAULT 0,
    ended_at      INTEGER NOT NULL DEFAULT 0,
    gone_at       INTEGER NOT NULL DEFAULT 0,

    -- GitHub's own number of it, 0 until it gave one; since when its job is in no
    -- number that GitHub says of the set; and since when GitHub has no such runner.
    runner_number INTEGER NOT NULL DEFAULT 0,
    settled_at    INTEGER NOT NULL DEFAULT 0,
    left_at       INTEGER NOT NULL DEFAULT 0,

    exit_code     INTEGER, -- NULL while nobody has seen it, since 0 is a good end
    outcome       TEXT NOT NULL DEFAULT '',
    gateway_error TEXT NOT NULL DEFAULT '',
    gateway_since INTEGER NOT NULL DEFAULT 0,
    job_json      TEXT NOT NULL DEFAULT '{}'
) STRICT;

-- What is still open, beside a history that is much longer.
CREATE INDEX runners_open ON runners (id) WHERE state <> 'gone' OR settled_at = 0 OR left_at = 0;

-- The cache volumes, each from before the engine makes it until it is out of the
-- engine. One that leaves is given to nobody, and goes once no runner has it.
CREATE TABLE cache_volumes (
    -- It is drawn, and no count gives it: with a former copy of the store the count
    -- would begin again, and the engine still has what was made since.
    name          TEXT NOT NULL PRIMARY KEY,
    -- The one repository whose jobs use it, by GitHub's number of it.
    server        TEXT NOT NULL,
    address       TEXT NOT NULL,
    url           TEXT NOT NULL,

    -- The one that has it, which is never gone, or 0 while it is free.
    runner        INTEGER NOT NULL,
    used_at       INTEGER NOT NULL,
    leaving       INTEGER NOT NULL DEFAULT 0 CHECK (leaving IN (0, 1)),

    bytes         INTEGER NOT NULL DEFAULT 0,
    measured_at   INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE UNIQUE INDEX cache_volumes_taken ON cache_volumes (runner) WHERE runner <> 0;

-- The last sign of life of each loop of the controller, and since when its passes
-- fail. A new loop needs no new form.
CREATE TABLE loops (
    name          TEXT NOT NULL PRIMARY KEY,
    beat_at       INTEGER NOT NULL,
    error         TEXT NOT NULL DEFAULT '',
    error_since   INTEGER NOT NULL DEFAULT 0
) STRICT;
