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
    entries_json      TEXT NOT NULL DEFAULT '[]'
) STRICT;
