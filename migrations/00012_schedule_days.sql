-- One day of a schedule handed over, covered or skipped, and the emails about it.

-- +goose Up
-- Counts the times somebody handed it over, skipped it or took that back, so that two people do not overwrite each other.
ALTER TABLE occurrences ADD COLUMN rev INTEGER NOT NULL DEFAULT 0;
-- Who gave it to assigned_to. That person can take it back.
ALTER TABLE occurrences ADD COLUMN assigned_by TEXT REFERENCES users (id);
CREATE INDEX occurrences_assigned ON occurrences (assigned_to, day) WHERE assigned_to IS NOT NULL;
ALTER TABLE occurrences ADD COLUMN skipped_by TEXT REFERENCES users (id);
-- When the people get the email before it is due, and when that was queued. That is done once, also when the time changes.
ALTER TABLE occurrences ADD COLUMN warn_at TEXT;
ALTER TABLE occurrences ADD COLUMN warned_at TEXT;
-- When the emails to somebody else were queued.
ALTER TABLE occurrences ADD COLUMN late_told_at TEXT;
ALTER TABLE occurrences ADD COLUMN done_told_at TEXT;
CREATE INDEX occurrences_warn ON occurrences (warn_at) WHERE warn_at IS NOT NULL AND warned_at IS NULL;
CREATE INDEX occurrences_due ON occurrences (due_at) WHERE state IN ('planned', 'started');

-- One email to one address about some of the audits.
CREATE TABLE schedule_mails (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    kind       TEXT NOT NULL CHECK (kind IN ('before', 'handed', 'late', 'done')),
    email      TEXT NOT NULL,
    -- Who that is, when it is a person of the company who has to do the audits.
    user_id    TEXT REFERENCES users (id),
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- In plain words, never what the mail server said.
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

CREATE TABLE schedule_mail_items (
    mail_id       TEXT NOT NULL REFERENCES schedule_mails (id),
    occurrence_id TEXT NOT NULL REFERENCES occurrences (id),
    PRIMARY KEY (mail_id, occurrence_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX schedule_mail_items_occurrence ON schedule_mail_items (occurrence_id);

-- Every fixer gets an email about what they still have to fix on each Monday morning after this. NULL when it is off.
ALTER TABLE companies ADD COLUMN weekly_after TEXT;

-- +goose Down
ALTER TABLE companies DROP COLUMN weekly_after;
DROP TABLE schedule_mail_items;
DROP TABLE schedule_mails;
DROP INDEX occurrences_due;
DROP INDEX occurrences_warn;
ALTER TABLE occurrences DROP COLUMN done_told_at;
ALTER TABLE occurrences DROP COLUMN late_told_at;
ALTER TABLE occurrences DROP COLUMN warned_at;
ALTER TABLE occurrences DROP COLUMN warn_at;
ALTER TABLE occurrences DROP COLUMN skipped_by;
DROP INDEX occurrences_assigned;
ALTER TABLE occurrences DROP COLUMN assigned_by;
ALTER TABLE occurrences DROP COLUMN rev;
