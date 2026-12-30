-- Finding actions by their words, and reminders to those who still have to fix some.

-- +goose Up
-- The question and what to do in small letters. Both never change once the action counts.
ALTER TABLE actions ADD COLUMN search_key TEXT NOT NULL DEFAULT '';
UPDATE actions SET search_key = fold(question || char(10) || text) WHERE given_at IS NOT NULL;

-- One press of the button. The id comes from the browser, so that a press that is sent twice counts once.
CREATE TABLE reminders (
    -- Counts up, so that it is certain which of two came later.
    number     INTEGER PRIMARY KEY,
    id         TEXT NOT NULL UNIQUE,
    company_id TEXT NOT NULL REFERENCES companies (id),
    user_id    TEXT NOT NULL REFERENCES users (id),
    at         TEXT NOT NULL
) STRICT;

-- The one email that a fixer gets about it.
CREATE TABLE reminder_mails (
    reminder_id TEXT NOT NULL REFERENCES reminders (id),
    email       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts    INTEGER NOT NULL DEFAULT 0,
    -- In plain words, never what the mail server said.
    last_error  TEXT NOT NULL DEFAULT '',
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (reminder_id, email)
) STRICT, WITHOUT ROWID;

-- What that email is about.
CREATE TABLE reminder_actions (
    action_id   TEXT NOT NULL REFERENCES actions (id),
    reminder_id TEXT NOT NULL REFERENCES reminders (id),
    email       TEXT NOT NULL,
    at          TEXT NOT NULL,
    PRIMARY KEY (action_id, reminder_id),
    FOREIGN KEY (reminder_id, email) REFERENCES reminder_mails (reminder_id, email)
) STRICT, WITHOUT ROWID;
CREATE INDEX reminder_actions_mail ON reminder_actions (reminder_id, email);

-- +goose Down
DROP TABLE reminder_actions;
DROP TABLE reminder_mails;
DROP TABLE reminders;
ALTER TABLE actions DROP COLUMN search_key;
