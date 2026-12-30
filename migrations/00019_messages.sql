-- +goose Up

-- What is told to people in the app. A draft can lack everything but its title.
CREATE TABLE messages (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    author_id     TEXT NOT NULL REFERENCES users (id),
    rev           INTEGER NOT NULL,
    -- For which part of the company: all of it, the sites without a department, one department, or not chosen yet.
    place         TEXT NOT NULL CHECK (place IN ('', 'all', 'none', 'department')),
    department_id TEXT REFERENCES departments (id),
    -- People are chosen by name. Sites stand for the people who run them.
    send_to       TEXT NOT NULL CHECK (send_to IN ('people', 'sites')),
    title         TEXT NOT NULL,
    text          TEXT NOT NULL,
    frequency     TEXT NOT NULL CHECK (frequency IN ('once', 'daily')),
    -- Days and a time on the clocks of whoever reads it. Empty when they are not chosen yet.
    start_on      TEXT NOT NULL,
    end_on        TEXT NOT NULL,
    start_time    TEXT NOT NULL,
    must_confirm  INTEGER NOT NULL CHECK (must_confirm IN (0, 1)),
    published_at  TEXT,
    stopped_at    TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    CHECK ((place = 'department') = (department_id IS NOT NULL)),
    CHECK (published_at IS NULL OR place <> '' AND text <> '' AND start_on <> '' AND end_on >= start_on AND start_time <> ''),
    CHECK (stopped_at IS NULL OR published_at IS NOT NULL)
) STRICT;
CREATE INDEX messages_company ON messages (company_id, updated_at);
CREATE INDEX messages_running ON messages (company_id, end_on) WHERE published_at IS NOT NULL AND stopped_at IS NULL;

-- What was chosen in the form: people, or sites.
CREATE TABLE message_targets (
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    TEXT REFERENCES users (id),
    site_id    TEXT REFERENCES sites (id),
    CHECK ((user_id IS NULL) <> (site_id IS NULL))
) STRICT;
CREATE UNIQUE INDEX message_targets_one ON message_targets (message_id, coalesce(user_id, site_id));

-- Who gets a message, written down when it is published. left_at is since when somebody does not get it any more,
-- because they are disabled or have nothing to do any more with what it is for.
CREATE TABLE message_people (
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users (id),
    added_at   TEXT NOT NULL,
    left_at    TEXT,
    PRIMARY KEY (message_id, user_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX message_people_user ON message_people (user_id, message_id);

-- Who read it and when, for each day of a daily one. One that is shown once has its first day here.
CREATE TABLE message_reads (
    message_id   TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    day          TEXT NOT NULL,
    user_id      TEXT NOT NULL REFERENCES users (id),
    read_at      TEXT NOT NULL,
    confirmed_at TEXT,
    PRIMARY KEY (message_id, day, user_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE message_reminders (
    id         TEXT PRIMARY KEY,
    message_id TEXT NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users (id),
    at         TEXT NOT NULL
) STRICT;
CREATE INDEX message_reminders_message ON message_reminders (message_id, at);

-- One email for each person of a reminder.
CREATE TABLE message_mails (
    id          TEXT PRIMARY KEY,
    reminder_id TEXT NOT NULL REFERENCES message_reminders (id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users (id),
    -- The day of the message that it reminds of.
    day         TEXT NOT NULL,
    email       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts    INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT NOT NULL DEFAULT '',
    updated_at  TEXT NOT NULL,
    UNIQUE (reminder_id, user_id)
) STRICT;

CREATE TABLE user_tags (
    user_id TEXT NOT NULL REFERENCES users (id),
    tag_id  TEXT NOT NULL REFERENCES tags (id),
    PRIMARY KEY (user_id, tag_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX user_tags_tag ON user_tags (tag_id);

-- The emails that could not be sent are asked for on two pages.
CREATE INDEX schedule_mails_failed ON schedule_mails (updated_at) WHERE status = 'failed';
CREATE INDEX action_mails_failed ON action_mails (updated_at) WHERE status = 'failed';
CREATE INDEX reminder_mails_failed ON reminder_mails (updated_at) WHERE status = 'failed';
CREATE INDEX approval_mails_failed ON approval_mails (updated_at) WHERE status = 'failed';
CREATE INDEX person_mails_failed ON person_mails (updated_at) WHERE status = 'failed';
CREATE INDEX message_mails_failed ON message_mails (updated_at) WHERE status = 'failed';

-- +goose Down

DELETE FROM jobs WHERE kind IN ('message-mail', 'message-people');
DROP INDEX person_mails_failed;
DROP INDEX approval_mails_failed;
DROP INDEX reminder_mails_failed;
DROP INDEX action_mails_failed;
DROP INDEX schedule_mails_failed;
DROP TABLE user_tags;
DROP TABLE message_mails;
DROP TABLE message_reminders;
DROP TABLE message_reads;
DROP TABLE message_people;
DROP TABLE message_targets;
DROP TABLE messages;
