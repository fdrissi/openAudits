-- Reports archived, corrected or deleted for good, and files that a job makes for one person to download.

-- +goose Up
ALTER TABLE audits ADD COLUMN archived_at TEXT;
ALTER TABLE audits ADD COLUMN archived_by TEXT REFERENCES users (id);
CREATE INDEX audits_archived ON audits (company_id, audit_date DESC, started_at DESC, id DESC) WHERE archived_at IS NOT NULL;
-- The person at the site who was in charge that day, when somebody filled that in afterwards.
ALTER TABLE audits ADD COLUMN in_charge_id TEXT REFERENCES users (id);

-- What is left of an audit that was deleted for good, so that a phone that still has it does not bring it back.
CREATE TABLE deleted_audits (
    id             TEXT PRIMARY KEY,
    company_id     TEXT NOT NULL REFERENCES companies (id),
    checklist_name TEXT NOT NULL,
    site_name      TEXT NOT NULL,
    audit_date     TEXT NOT NULL,
    -- The ids of the people whose own work it was, as JSON. Their phones can have it.
    own            TEXT NOT NULL CHECK (json_valid(own)),
    deleted_by     TEXT NOT NULL REFERENCES users (id),
    deleted_at     TEXT NOT NULL
) STRICT;
CREATE INDEX deleted_audits_company ON deleted_audits (company_id, deleted_at);
-- The history of an action goes only with its audit.
DROP TRIGGER action_events_no_delete;
-- +goose StatementBegin
CREATE TRIGGER action_events_no_delete BEFORE DELETE ON action_events
WHEN NOT EXISTS (SELECT 1 FROM actions a JOIN deleted_audits d ON d.id = a.audit_id WHERE a.id = OLD.action_id)
BEGIN SELECT RAISE(ABORT, 'the history of an action never changes'); END;
-- +goose StatementEnd

-- Several PDFs in one zip, or a large export. The file is in the data folder until the time in until.
CREATE TABLE downloads (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    user_id    TEXT NOT NULL REFERENCES users (id),
    kind       TEXT NOT NULL CHECK (kind IN ('pdfs', 'export')),
    -- What was asked for: a model.DownloadRequest.
    request    TEXT NOT NULL CHECK (json_valid(request)),
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'ready', 'failed')),
    -- How many PDFs or audits there are, and how many of them are done.
    total      INTEGER NOT NULL DEFAULT 0,
    done       INTEGER NOT NULL DEFAULT 0,
    -- The ones that are not in the file, each with the reason, as JSON.
    left_out   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(left_out)),
    -- Why there is no file, in plain words.
    problem    TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL DEFAULT '',
    size       INTEGER NOT NULL DEFAULT 0,
    -- What the person could see when it was made, so that nobody opens it who may see less by now.
    access     TEXT NOT NULL DEFAULT '',
    until      TEXT,
    created_at TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX downloads_waiting ON downloads (user_id, kind) WHERE status = 'waiting';
CREATE INDEX downloads_user ON downloads (user_id, created_at);

-- A planned audit that was done stays done when its audit is deleted for good, and late says how it was then. The table
-- is made again for that, since a CHECK cannot change. What refers to it waits meanwhile.
CREATE TEMP TABLE mail_items AS SELECT mail_id, occurrence_id FROM schedule_mail_items;
DELETE FROM schedule_mail_items;
CREATE TABLE occurrences_new (
    id           TEXT PRIMARY KEY,
    company_id   TEXT NOT NULL REFERENCES companies (id),
    schedule_id  TEXT NOT NULL REFERENCES schedules (id),
    version_id   TEXT NOT NULL REFERENCES schedule_versions (id),
    site_id      TEXT NOT NULL REFERENCES sites (id),
    -- The day at the site. The two moments come from it, with the times of the version and the time zone of the site.
    day          TEXT NOT NULL,
    opens_at     TEXT NOT NULL,
    due_at       TEXT NOT NULL,
    -- dropped is for a day that a change of the schedule took away. A phone may have started it before that.
    state        TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'started', 'done', 'skipped', 'dropped')),
    state_at     TEXT NOT NULL,
    -- Why it was skipped.
    reason       TEXT NOT NULL DEFAULT '',
    -- Who does it, when that is not anyone of the schedule.
    assigned_to  TEXT REFERENCES users (id),
    -- The one audit that holds it.
    audit_id     TEXT UNIQUE REFERENCES audits (id),
    -- Counts the times somebody handed it over, skipped it or took that back, so that two people do not overwrite each other.
    rev          INTEGER NOT NULL DEFAULT 0,
    -- Who gave it to assigned_to. That person can take it back.
    assigned_by  TEXT REFERENCES users (id),
    skipped_by   TEXT REFERENCES users (id),
    -- When the people get the email before it is due, and when that was queued. That is done once, also when the time changes.
    warn_at      TEXT,
    warned_at    TEXT,
    -- When the emails to somebody else were queued.
    late_told_at TEXT,
    done_told_at TEXT,
    -- Whether it was finished late, for one whose audit was deleted for good.
    late         INTEGER CHECK (late IN (0, 1)),
    CHECK (iif(state = 'done', (audit_id IS NULL) = (late IS NOT NULL), (audit_id IS NOT NULL) = (state = 'started') AND late IS NULL)),
    UNIQUE (schedule_id, site_id, day)
) STRICT;
INSERT INTO occurrences_new (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason, assigned_to, audit_id, rev, assigned_by, skipped_by, warn_at, warned_at, late_told_at, done_told_at)
SELECT id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason, assigned_to, audit_id, rev, assigned_by, skipped_by, warn_at, warned_at, late_told_at, done_told_at FROM occurrences;
DROP TABLE occurrences;
ALTER TABLE occurrences_new RENAME TO occurrences;
CREATE INDEX occurrences_company ON occurrences (company_id, day);
CREATE INDEX occurrences_version ON occurrences (version_id, day);
CREATE INDEX occurrences_site ON occurrences (site_id, day);
CREATE INDEX occurrences_assigned ON occurrences (assigned_to, day) WHERE assigned_to IS NOT NULL;
CREATE INDEX occurrences_warn ON occurrences (warn_at) WHERE warn_at IS NOT NULL AND warned_at IS NULL;
CREATE INDEX occurrences_due ON occurrences (due_at) WHERE state IN ('planned', 'started');
INSERT INTO schedule_mail_items (mail_id, occurrence_id) SELECT mail_id, occurrence_id FROM mail_items;
DROP TABLE mail_items;

-- +goose Down
-- Before this there was no archive: what is in it is a report like any other. A planned audit whose audit was deleted
-- for good could not be done, so its day is gone.
UPDATE occurrences SET state = 'dropped', late = NULL WHERE late IS NOT NULL;
CREATE TEMP TABLE mail_items AS SELECT mail_id, occurrence_id FROM schedule_mail_items;
DELETE FROM schedule_mail_items;
CREATE TABLE occurrences_old (
    id           TEXT PRIMARY KEY,
    company_id   TEXT NOT NULL REFERENCES companies (id),
    schedule_id  TEXT NOT NULL REFERENCES schedules (id),
    version_id   TEXT NOT NULL REFERENCES schedule_versions (id),
    site_id      TEXT NOT NULL REFERENCES sites (id),
    day          TEXT NOT NULL,
    opens_at     TEXT NOT NULL,
    due_at       TEXT NOT NULL,
    state        TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'started', 'done', 'skipped', 'dropped')),
    state_at     TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    assigned_to  TEXT REFERENCES users (id),
    audit_id     TEXT UNIQUE REFERENCES audits (id),
    rev          INTEGER NOT NULL DEFAULT 0,
    assigned_by  TEXT REFERENCES users (id),
    skipped_by   TEXT REFERENCES users (id),
    warn_at      TEXT,
    warned_at    TEXT,
    late_told_at TEXT,
    done_told_at TEXT,
    CHECK ((audit_id IS NOT NULL) = (state IN ('started', 'done'))),
    UNIQUE (schedule_id, site_id, day)
) STRICT;
INSERT INTO occurrences_old (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason, assigned_to, audit_id, rev, assigned_by, skipped_by, warn_at, warned_at, late_told_at, done_told_at)
SELECT id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason, assigned_to, audit_id, rev, assigned_by, skipped_by, warn_at, warned_at, late_told_at, done_told_at FROM occurrences;
DROP TABLE occurrences;
ALTER TABLE occurrences_old RENAME TO occurrences;
CREATE INDEX occurrences_company ON occurrences (company_id, day);
CREATE INDEX occurrences_version ON occurrences (version_id, day);
CREATE INDEX occurrences_site ON occurrences (site_id, day);
CREATE INDEX occurrences_assigned ON occurrences (assigned_to, day) WHERE assigned_to IS NOT NULL;
CREATE INDEX occurrences_warn ON occurrences (warn_at) WHERE warn_at IS NOT NULL AND warned_at IS NULL;
CREATE INDEX occurrences_due ON occurrences (due_at) WHERE state IN ('planned', 'started');
INSERT INTO schedule_mail_items (mail_id, occurrence_id) SELECT mail_id, occurrence_id FROM mail_items;
DROP TABLE mail_items;
DELETE FROM jobs WHERE kind IN ('download-pdfs', 'download-export', 'download-gone', 'reports-gone');
INSERT INTO removed_audits (company_id, id, removed_at) SELECT company_id, id, deleted_at FROM deleted_audits WHERE true ON CONFLICT DO NOTHING;
DROP TABLE downloads;
DROP TRIGGER action_events_no_delete;
-- +goose StatementBegin
CREATE TRIGGER action_events_no_delete BEFORE DELETE ON action_events BEGIN SELECT RAISE(ABORT, 'the history of an action never changes'); END;
-- +goose StatementEnd
DROP TABLE deleted_audits;
ALTER TABLE audits DROP COLUMN in_charge_id;
DROP INDEX audits_archived;
ALTER TABLE audits DROP COLUMN archived_by;
ALTER TABLE audits DROP COLUMN archived_at;
