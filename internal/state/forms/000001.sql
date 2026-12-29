-- SPDX-License-Identifier: Apache-2.0
-- SPDX-FileCopyrightText: 2026 Rhobuild

-- SQLite keeps the comments that are inside a statement, and .schema prints them,
-- so what a reader of the file needs is inside, and not before it.

CREATE TABLE host (
    -- The rules of every table:
    -- _at     a moment, in milliseconds since 1970. 0 is never.
    -- _since  the start of what still goes on, in the same unit. 0 when nothing does.
    --         Beside a code it is of that code, and another code begins it anew.
    --         Beside failures with no code it is of the first in a row, whatever failed
    --         in each.
    -- _json   a list or an object, whose moments are texts of RFC 3339. The program
    --         refuses a field that it does not know, so a new field needs a new version
    --         of the schema.
    -- id      is Runpool's own, and github_id is GitHub's, which is 0 until GitHub gave
    --         one. target_id and the like name a row of that table.

    -- One row: the instance that the file belongs to, and what is known of its machine.
    id                       INTEGER PRIMARY KEY CONSTRAINT host_id CHECK (id = 1),
    instance                 TEXT NOT NULL CONSTRAINT host_instance CHECK (instance <> ''),

    -- Since when the controller that has the instance, or the last one that had it, writes here
    -- with no gap: its start, or its first word after some minutes with none, as when the machine
    -- slept. What is older here may have ended since, and nobody wrote it.
    controller_heard_since   INTEGER NOT NULL DEFAULT 0,
    -- The start of the first controller, of those that came one after the other and ended within
    -- minutes, and did not get to say whether the machine takes jobs. Whoever says it ends it.
    starting_since           INTEGER NOT NULL DEFAULT 0,

    -- Each file system that Runpool uses, with what it holds and how many bytes are free. A
    -- measure that fails says why, and leaves the last good one with its moment.
    disks_json               TEXT NOT NULL DEFAULT '[]',
    disks_measured_at        INTEGER NOT NULL DEFAULT 0,
    disks_error              TEXT NOT NULL DEFAULT '',
    disks_error_since        INTEGER NOT NULL DEFAULT 0,

    -- The machine's own networks, and none of Docker's: closed to each job, but for what the
    -- file opens to it. The moment is when the gateway of every runner was last seen to have
    -- the whole list.
    host_cidrs_json          TEXT NOT NULL DEFAULT '[]',
    host_cidrs_applied_at    INTEGER NOT NULL DEFAULT 0,

    -- What Docker last said of itself: its ID, name, version and architecture, whether the
    -- containers go on while it starts again, and what it has of the machine. {} until then.
    -- It does not say how much swap there is: that is read beside it, or why it was not.
    -- The images below are of this one: another ID or architecture retires them all.
    engine_json              TEXT NOT NULL DEFAULT '{}',

    -- The last check of the machine, passed or not: under which isolation it ran, by which
    -- ways the machine heard no container at all, and what failed in it.
    checked_isolation_mode   TEXT NOT NULL DEFAULT '',
    isolation_checked_at     INTEGER NOT NULL DEFAULT 0,
    isolation_unheard_json   TEXT NOT NULL DEFAULT '[]',
    isolation_failures_json  TEXT NOT NULL DEFAULT '[]',
    isolation_failing_since  INTEGER NOT NULL DEFAULT 0,

    -- May a new runner start? Unknown until something has judged it, and none starts then.
    -- The moment is of the last change of the state or of the code, which says why it is closed.
    admission_state          TEXT NOT NULL DEFAULT 'unknown' CONSTRAINT host_admission_state
        CHECK (admission_state IN ('unknown', 'open', 'closed')),
    admission_code           TEXT NOT NULL DEFAULT '',
    admission_message        TEXT NOT NULL DEFAULT '',
    admission_changed_at     INTEGER NOT NULL DEFAULT 0,

    -- Each address of the configuration, with a runner group, for which there is no scale set,
    -- and since when and why. These are addresses, and not rows of targets.
    unserved_targets_json    TEXT NOT NULL DEFAULT '[]',

    -- The last id that was given. The next one is one more, so none is given again once its
    -- row is gone: GitHub may still have what had it. It is known before the row is made,
    -- since the name of a scale set has it. An older copy of this file begins both again,
    -- and a name that GitHub has by then is passed over.
    highest_scale_set_id     INTEGER NOT NULL DEFAULT 0,
    highest_runner_id        INTEGER NOT NULL DEFAULT 0,

    CONSTRAINT host_json CHECK (json_valid(disks_json) AND json_type(disks_json) = 'array'
        AND json_valid(host_cidrs_json) AND json_type(host_cidrs_json) = 'array'
        AND json_valid(engine_json) AND json_type(engine_json) = 'object'
        AND json_valid(isolation_unheard_json) AND json_type(isolation_unheard_json) = 'array'
        AND json_valid(isolation_failures_json) AND json_type(isolation_failures_json) = 'array'
        AND json_valid(unserved_targets_json) AND json_type(unserved_targets_json) = 'array'),
    CONSTRAINT host_disks CHECK ((disks_measured_at <> 0 OR disks_json = '[]') AND (disks_error = '') = (disks_error_since = 0)),
    CONSTRAINT host_host_cidrs CHECK (host_cidrs_applied_at <> 0 OR host_cidrs_json = '[]'),
    CONSTRAINT host_isolation CHECK ((checked_isolation_mode = '') = (isolation_checked_at = 0)
        AND (isolation_failures_json = '[]') = (isolation_failing_since = 0) AND (isolation_checked_at <> 0 OR isolation_failing_since = 0)
        AND (isolation_checked_at <> 0 OR isolation_unheard_json = '[]')),
    CONSTRAINT host_admission CHECK ((admission_state = 'closed') = (admission_code <> '') AND (admission_code <> '' OR admission_message = '')
        AND (admission_state = 'unknown') = (admission_changed_at = 0))
) STRICT;

CREATE TABLE targets (
    -- What a scale set takes jobs from: a repository, an organization or an enterprise. It is
    -- one address, while an entry of targets in the configuration may have several.
    id               INTEGER PRIMARY KEY,
    server           TEXT NOT NULL COLLATE NOCASE CONSTRAINT targets_server CHECK (server <> ''),
    scope            TEXT NOT NULL CONSTRAINT targets_scope CHECK (scope IN ('repository', 'organization', 'enterprise')),
    -- A new name leaves the id as it is. GitHub gives no id of an enterprise, so its slug,
    -- the name in its URL, stands for it, and the id is 0.
    github_id        INTEGER NOT NULL,
    enterprise_slug  TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    url              TEXT NOT NULL CONSTRAINT targets_url CHECK (url <> ''), -- as last seen

    UNIQUE (server, scope, github_id, enterprise_slug),
    CONSTRAINT targets_github_id CHECK (github_id >= 0 AND (scope = 'enterprise') = (github_id = 0)),
    CONSTRAINT targets_enterprise_slug CHECK ((scope = 'enterprise') = (enterprise_slug <> ''))
) STRICT;

CREATE TABLE scale_sets (
    -- The runner scale sets of GitHub, each for one target, runner group, profile,
    -- architecture and list of labels. A row is there from before GitHub is asked for the set
    -- until no runner of the history is of it.

    -- Its indexes are rules: scale_sets_wanted, that what is wanted has one row, and
    -- scale_sets_at_github, that no two rows are of one set of GitHub.
    id                             INTEGER PRIMARY KEY,
    name                           TEXT NOT NULL UNIQUE,

    target_id                      INTEGER NOT NULL REFERENCES targets (id),
    runner_group_github_id         INTEGER NOT NULL CONSTRAINT scale_sets_runner_group_github_id CHECK (runner_group_github_id > 0),
    runner_group_name              TEXT NOT NULL, -- as last seen
    -- Whether that group lets in public repositories, or the one repository is public, as last seen.
    runner_group_public            INTEGER NOT NULL DEFAULT 0 CONSTRAINT scale_sets_runner_group_public CHECK (runner_group_public IN (0, 1)),
    profile                        TEXT NOT NULL COLLATE NOCASE,
    architecture                   TEXT NOT NULL,
    -- Beside the name of the profile, which is a label too. Sorted with no regard to capitals,
    -- so one list has one text.
    additional_labels_json         TEXT NOT NULL COLLATE NOCASE,
    labels_last_requested_at_json  TEXT NOT NULL DEFAULT '{}', -- for each label that a job asked for, when one last did

    github_id                      INTEGER NOT NULL DEFAULT 0,
    -- creating   GitHub is to be asked for it, or its answer was lost
    -- serving    GitHub has it, also while it has an error
    -- failed     it is wanted, takes no jobs because of its error, and is tried again
    -- retiring   nobody wants it any more, and GitHub may still have it
    -- retired    GitHub deleted it or never made it, or was out of reach for so long that
    --            it is given up
    state                          TEXT NOT NULL CONSTRAINT scale_sets_state
        CHECK (state IN ('creating', 'serving', 'failed', 'retiring', 'retired')),
    state_changed_at               INTEGER NOT NULL,
    error_code                     TEXT NOT NULL DEFAULT '',
    error_message                  TEXT NOT NULL DEFAULT '',
    error_since                    INTEGER NOT NULL DEFAULT 0,

    -- How many jobs it has, those that run among them, as GitHub last said or its runners
    -- showed since.
    assigned_jobs                  INTEGER NOT NULL DEFAULT 0,
    assigned_jobs_counted_at       INTEGER NOT NULL DEFAULT 0,
    last_contact_at                INTEGER NOT NULL DEFAULT 0, -- when GitHub last answered in its session
    -- What is wrong with that session, and when that began, whatever failed since. With nothing
    -- wrong it is when that ended.
    session_error                  TEXT NOT NULL DEFAULT '',
    session_changed_at             INTEGER NOT NULL DEFAULT 0,

    -- The starts of its runners. One that works ends the three, and so does the end of the set.
    consecutive_start_failures     INTEGER NOT NULL DEFAULT 0,
    start_failing_since            INTEGER NOT NULL DEFAULT 0,
    start_retry_at                 INTEGER NOT NULL DEFAULT 0, -- no other start before it

    -- Why the last of them that started took no job, as when GitHub gave it no credential. One
    -- that has a job ends the three, or that is let go for want of one, and so does the end of the
    -- set. They say something until the last moment: with no other runner by then, no job waits.
    runner_error                   TEXT NOT NULL DEFAULT '',
    runner_error_since             INTEGER NOT NULL DEFAULT 0,
    runner_error_until             INTEGER NOT NULL DEFAULT 0,

    CONSTRAINT scale_sets_identity CHECK (name <> '' AND profile <> '' AND architecture <> ''),
    CONSTRAINT scale_sets_json CHECK (json_valid(additional_labels_json) AND json_type(additional_labels_json) = 'array'
        AND json_valid(labels_last_requested_at_json) AND json_type(labels_last_requested_at_json) = 'object'),
    CONSTRAINT scale_sets_github_id CHECK (github_id >= 0 AND (state <> 'serving' OR github_id <> 0)),
    CONSTRAINT scale_sets_failed CHECK (state <> 'failed' OR error_code <> ''),
    CONSTRAINT scale_sets_retired CHECK (state <> 'retired' OR error_code = '' AND consecutive_start_failures = 0
        AND session_error = '' AND runner_error = ''),
    CONSTRAINT scale_sets_error CHECK ((error_code = '') = (error_since = 0) AND (error_code <> '' OR error_message = '')),
    CONSTRAINT scale_sets_assigned_jobs CHECK (assigned_jobs >= 0 AND (assigned_jobs = 0 OR assigned_jobs_counted_at <> 0)),
    CONSTRAINT scale_sets_start_failures CHECK (consecutive_start_failures >= 0
        AND (consecutive_start_failures = 0) = (start_failing_since = 0) AND (consecutive_start_failures <> 0 OR start_retry_at = 0)),
    CONSTRAINT scale_sets_session_error CHECK (session_error = '' OR session_changed_at <> 0),
    CONSTRAINT scale_sets_runner_error CHECK ((runner_error = '') = (runner_error_since = 0) AND (runner_error = '') = (runner_error_until = 0))
) STRICT;

CREATE UNIQUE INDEX scale_sets_wanted
    ON scale_sets (target_id, runner_group_github_id, profile, architecture, additional_labels_json)
    WHERE state NOT IN ('retiring', 'retired');

CREATE UNIQUE INDEX scale_sets_at_github ON scale_sets (target_id, github_id) WHERE github_id <> 0 AND state <> 'retired';

CREATE TABLE runner_images (
    -- The images that jobs run in, or may, or did: each is a digest that a name had. A row is
    -- there until Runpool has no more to do with the image. The index runner_images_in_state is
    -- a rule: a name has one image in each state but retiring.
    reference                   TEXT NOT NULL, -- as the configuration writes it
    digest                      TEXT NOT NULL,
    -- The version of GitHub's runner that the digest has in it, and when GitHub published that
    -- version, or 0 when its age does not matter.
    runner_version              TEXT NOT NULL DEFAULT '',
    runner_published_at         INTEGER NOT NULL DEFAULT 0,

    -- candidate  it waits for its check, or for its runner to be old enough, and has no jobs
    -- current    new runners start from it
    -- previous   kept to go back to, until a job has finished in the current one
    -- failed     its check failed, or too many starts in a row did, and it may be tried again
    -- retiring   no runner starts from it, and it goes once none uses it
    state                       TEXT NOT NULL CONSTRAINT runner_images_state
        CHECK (state IN ('candidate', 'current', 'previous', 'failed', 'retiring')),
    state_changed_at            INTEGER NOT NULL,
    error_code                  TEXT NOT NULL DEFAULT '',
    error_message               TEXT NOT NULL DEFAULT '',
    error_since                 INTEGER NOT NULL DEFAULT 0,

    last_checked_at             INTEGER NOT NULL DEFAULT 0, -- passed or not
    check_passed_at             INTEGER NOT NULL DEFAULT 0,
    consecutive_start_failures  INTEGER NOT NULL DEFAULT 0,

    -- When GitHub gives no more jobs to that version of the runner, and who said so. From
    -- github, 0 is that it has no date yet. From runpool, it is reckoned. One statement writes
    -- it in every image that has the version.
    runner_eol_at               INTEGER NOT NULL DEFAULT 0,
    runner_eol_source           TEXT NOT NULL DEFAULT '' CONSTRAINT runner_images_runner_eol_source
        CHECK (runner_eol_source IN ('', 'github', 'runpool')),

    -- 1 when the machine had it before Runpool pulled it, so Runpool never removes it. Once the
    -- machine has it no more, what comes in its place is Runpool's.
    preexisting                 INTEGER NOT NULL DEFAULT 0 CONSTRAINT runner_images_preexisting CHECK (preexisting IN (0, 1)),

    PRIMARY KEY (reference, digest),
    CONSTRAINT runner_images_identity CHECK (reference <> '' AND digest <> ''),
    CONSTRAINT runner_images_runner_version CHECK (runner_version <> '' OR runner_published_at = 0 AND runner_eol_source = ''),
    CONSTRAINT runner_images_runner_eol CHECK ((runner_eol_source <> '' OR runner_eol_at = 0)
        AND (runner_eol_source <> 'runpool' OR runner_eol_at <> 0)),
    CONSTRAINT runner_images_check_passed CHECK ((state NOT IN ('current', 'previous') OR check_passed_at <> 0)
        AND (check_passed_at = 0 OR last_checked_at <> 0)),
    CONSTRAINT runner_images_failed CHECK (state <> 'failed' OR error_code <> ''),
    CONSTRAINT runner_images_error CHECK ((error_code = '') = (error_since = 0) AND (error_code <> '' OR error_message = '')),
    CONSTRAINT runner_images_start_failures CHECK (consecutive_start_failures >= 0)
) STRICT;

CREATE UNIQUE INDEX runner_images_in_state ON runner_images (reference, state) WHERE state <> 'retiring';

CREATE TABLE runners (
    -- The runners, each with its gateway, for one job or one probe. A row is there from before
    -- their containers are made. It holds their room on the machine until they are removed, and
    -- is history after that.

    -- Its indexes: runners_open is of the few that somebody still waits for, which are asked for
    -- all the time beside a long history. runners_closed is of the rest, for whoever forgets the
    -- oldest, and runners_of_jobs of those among them that had a job, for whoever asks for the last
    -- and for how many. runners_of_scale_set is for the key, or the end of a set would read all the runners.
    id                               INTEGER PRIMARY KEY,
    name                             TEXT NOT NULL UNIQUE,
    -- A probe only sees whether a runner starts. GitHub never hears of it.
    purpose                          TEXT NOT NULL CONSTRAINT runners_purpose CHECK (purpose IN ('job', 'probe')),
    -- NULL for a probe of no set. A set whose starts fail has a probe of its own.
    scale_set_id                     INTEGER REFERENCES scale_sets (id),
    profile                          TEXT NOT NULL COLLATE NOCASE,
    image_reference                  TEXT NOT NULL,
    image_digest                     TEXT NOT NULL,
    runner_version                   TEXT NOT NULL DEFAULT '',
    -- All that it takes of the machine, its gateway included. The swap is beside the memory,
    -- and not the sum of the two, which is what Docker calls MemorySwap.
    nano_cpus                        INTEGER NOT NULL,
    memory_bytes                     INTEGER NOT NULL,
    swap_bytes                       INTEGER NOT NULL,

    -- creating     its containers are being made
    -- provisioned  they are there, and it has no credential yet, so it can take no job
    -- registered   GitHub knows it, and it may have a job
    -- finished     it works no more, and Docker may still have it
    -- removed      Docker has nothing of it
    state                            TEXT NOT NULL CONSTRAINT runners_state
        CHECK (state IN ('creating', 'provisioned', 'registered', 'finished', 'removed')),
    created_at                       INTEGER NOT NULL,
    provisioned_at                   INTEGER NOT NULL DEFAULT 0,
    registered_at                    INTEGER NOT NULL DEFAULT 0,
    stop_due_at                      INTEGER NOT NULL DEFAULT 0, -- when Runpool stops it, whatever its job does
    first_busy_at                    INTEGER NOT NULL DEFAULT 0, -- when it first said that it has a job
    finished_at                      INTEGER NOT NULL DEFAULT 0,
    removed_at                       INTEGER NOT NULL DEFAULT 0,

    github_id                        INTEGER NOT NULL DEFAULT 0,
    -- Since when assigned_jobs of its scale set, which GitHub counts, has no job of it, and since
    -- when GitHub has no such runner. While either is 0 somebody waits for it. One that was never
    -- registered had no job, and GitHub was never asked for a probe, nor for one that was not
    -- provisioned: what is so from the start is written at its end.
    absent_from_assigned_jobs_since  INTEGER NOT NULL DEFAULT 0,
    absent_at_github_since           INTEGER NOT NULL DEFAULT 0,

    exit_code                        INTEGER, -- of the runner and not of its gateway. NULL while it is not known, since 0 is a good end
    stop_reason                      TEXT NOT NULL DEFAULT '', -- the code of why Runpool stopped it, and empty when it finished by itself
    gateway_error                    TEXT NOT NULL DEFAULT '', -- why its gateway could not be given the rules that hold now
    gateway_error_since              INTEGER NOT NULL DEFAULT 0, -- since when it has not had them. A runner that is over keeps both as they were
    -- The one job that it had, as GitHub named it: its repository, its name, the id of its run,
    -- the labels that it asked for and its result. {} until GitHub says one.
    job_json                         TEXT NOT NULL DEFAULT '{}',

    CONSTRAINT runners_identity CHECK (name <> '' AND profile <> '' AND image_reference <> '' AND image_digest <> ''),
    CONSTRAINT runners_json CHECK (json_valid(job_json) AND json_type(job_json) = 'object'),
    CONSTRAINT runners_scale_set_id CHECK (purpose = 'probe' OR scale_set_id IS NOT NULL),
    CONSTRAINT runners_size CHECK (nano_cpus > 0 AND memory_bytes > 0 AND swap_bytes >= 0),
    CONSTRAINT runners_provisioned CHECK ((state <> 'creating' OR provisioned_at = 0) AND (state <> 'provisioned' OR provisioned_at <> 0)
        AND (registered_at = 0 OR provisioned_at <> 0)),
    CONSTRAINT runners_registered CHECK ((registered_at <> 0) = (stop_due_at <> 0) AND (registered_at <> 0) = (github_id <> 0) AND github_id >= 0
        AND (state <> 'provisioned' OR registered_at = 0) AND (state <> 'registered' OR registered_at <> 0)
        AND (purpose <> 'probe' OR registered_at = 0) AND (first_busy_at = 0 OR registered_at <> 0)),
    CONSTRAINT runners_finished CHECK ((state IN ('finished', 'removed')) = (finished_at <> 0)
        AND (finished_at <> 0 OR exit_code IS NULL AND stop_reason = '')),
    CONSTRAINT runners_removed CHECK ((state = 'removed') = (removed_at <> 0)),
    CONSTRAINT runners_absent CHECK (finished_at = 0 OR (registered_at <> 0 OR absent_from_assigned_jobs_since <> 0)
        AND (purpose = 'job' AND provisioned_at <> 0 OR absent_at_github_since <> 0)),
    CONSTRAINT runners_gateway_error CHECK ((gateway_error = '') = (gateway_error_since = 0))
) STRICT;

CREATE INDEX runners_open ON runners (id) WHERE state <> 'removed' OR absent_from_assigned_jobs_since = 0 OR absent_at_github_since = 0;

CREATE INDEX runners_closed ON runners (removed_at) WHERE state = 'removed' AND absent_from_assigned_jobs_since <> 0 AND absent_at_github_since <> 0;

CREATE INDEX runners_of_jobs ON runners (removed_at) WHERE state = 'removed' AND absent_from_assigned_jobs_since <> 0 AND absent_at_github_since <> 0
    AND (first_busy_at <> 0 OR job_json <> '{}');

CREATE INDEX runners_of_scale_set ON runners (scale_set_id);

CREATE TABLE cache_volumes (
    -- The volumes of Docker with what the jobs of one repository leave for those that come
    -- after them. A row is there from before Docker makes the volume until Docker has it no
    -- more. Its name is drawn, and no count gives it, because an older copy of this file would
    -- begin the count again.
    name          TEXT NOT NULL PRIMARY KEY CONSTRAINT cache_volumes_name CHECK (name <> ''),
    target_id     INTEGER NOT NULL REFERENCES targets (id), -- always a repository
    runner_id     INTEGER UNIQUE REFERENCES runners (id), -- NULL while it is free
    last_used_at  INTEGER NOT NULL, -- when a runner last took it or gave it back
    -- 1 when it is given to nobody any more. A runner that has it keeps it until it is removed.
    retiring      INTEGER NOT NULL DEFAULT 0 CONSTRAINT cache_volumes_retiring CHECK (retiring IN (0, 1)),
    size_bytes    INTEGER NOT NULL DEFAULT 0,
    measured_at   INTEGER NOT NULL DEFAULT 0,

    CONSTRAINT cache_volumes_size_bytes CHECK (size_bytes >= 0 AND (size_bytes = 0 OR measured_at <> 0))
) STRICT;

CREATE TABLE loops (
    -- The parts of the controller that repeat their work for ever.
    name               TEXT NOT NULL PRIMARY KEY CONSTRAINT loops_name CHECK (name <> ''),
    -- When its last pass ended, well or not. A loop has no row until its first pass ends.
    last_heartbeat_at  INTEGER NOT NULL,
    error              TEXT NOT NULL DEFAULT '',
    error_since        INTEGER NOT NULL DEFAULT 0,

    CONSTRAINT loops_error CHECK ((error = '') = (error_since = 0))
) STRICT;
