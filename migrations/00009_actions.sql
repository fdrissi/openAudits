-- What happens to an action after its audit: its steps, who is asked what, the priorities, and the links for people without a login.

-- +goose Up
-- How soon something must be fixed. checklist_id is NULL for the ones that every checklist uses. A checklist with
-- priorities of its own uses only those. standard says which of the three from the start this was, whatever its name
-- is now: actions made on a phone name it that way.
CREATE TABLE priorities (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    checklist_id  TEXT REFERENCES checklists (id),
    standard      TEXT CHECK (standard IN ('low', 'medium', 'high')),
    name          TEXT NOT NULL,
    name_key      TEXT NOT NULL,
    department_id TEXT REFERENCES departments (id),
    due_in_days   INTEGER NOT NULL CHECK (due_in_days >= 0),
    colour        TEXT NOT NULL CHECK (colour IN ('red', 'amber', 'green', 'blue', 'grey')),
    is_default    INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    place         INTEGER NOT NULL,
    archived_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX priorities_name ON priorities (company_id, coalesce(checklist_id, ''), name_key) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX priorities_default ON priorities (company_id, coalesce(checklist_id, '')) WHERE is_default = 1 AND archived_at IS NULL;
CREATE UNIQUE INDEX priorities_standard ON priorities (company_id, standard) WHERE standard IS NOT NULL;

CREATE VIEW standard_priorities (standard, name, due_in_days, colour, is_default, place) AS
VALUES ('high', 'High', 1, 'red', 0, 1), ('medium', 'Medium', 2, 'amber', 1, 2), ('low', 'Low', 7, 'blue', 0, 3);
INSERT INTO priorities (id, company_id, standard, name, name_key, due_in_days, colour, is_default, place, created_at, updated_at)
SELECT new_id(), c.id, s.standard, s.name, fold(s.name), s.due_in_days, s.colour, s.is_default, s.place, c.created_at, c.created_at
FROM companies c CROSS JOIN standard_priorities s;
-- Every company has them from its first moment, however it was made.
-- +goose StatementBegin
CREATE TRIGGER companies_priorities AFTER INSERT ON companies BEGIN
    INSERT INTO priorities (id, company_id, standard, name, name_key, due_in_days, colour, is_default, place, created_at, updated_at)
    SELECT new_id(), NEW.id, standard, name, fold(name), due_in_days, colour, is_default, place, NEW.created_at, NEW.created_at FROM standard_priorities;
END;
-- +goose StatementEnd

-- status is open, in_progress, waiting (for approval) or closed. An action counts from given_at, when its audit was
-- finished: before that it is in no list, no email and no link. What it is about is copied at that moment, and what
-- its priority looked like when it was chosen, so that later changes elsewhere do not change it.
ALTER TABLE actions ADD COLUMN given_at TEXT;
ALTER TABLE actions ADD COLUMN given_by TEXT REFERENCES users (id);
ALTER TABLE actions ADD COLUMN question TEXT NOT NULL DEFAULT '';
-- The answer that led to it, as JSON.
ALTER TABLE actions ADD COLUMN source_answer TEXT;
ALTER TABLE actions ADD COLUMN priority_id TEXT REFERENCES priorities (id);
ALTER TABLE actions ADD COLUMN priority_name TEXT NOT NULL DEFAULT '';
ALTER TABLE actions ADD COLUMN priority_colour TEXT NOT NULL DEFAULT '';
ALTER TABLE actions ADD COLUMN department_id TEXT REFERENCES departments (id);
ALTER TABLE actions ADD COLUMN copy_to TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(copy_to));
-- The day it was fixed, as the fixer says.
ALTER TABLE actions ADD COLUMN fixed_on TEXT;
ALTER TABLE actions ADD COLUMN closed_at TEXT;
-- NULL when it was closed by link.
ALTER TABLE actions ADD COLUMN closed_by TEXT REFERENCES users (id);
CREATE INDEX actions_fixer ON actions (fixer_user_id, status, due_date);
CREATE INDEX actions_giver ON actions (given_by, status, due_date);
CREATE INDEX actions_done ON actions (company_id, closed_at) WHERE status = 'closed';

-- Everything that happened to an action, never changed afterwards. The id comes from the device that made the
-- change, so that one that is sent twice is kept once.
CREATE TABLE action_events (
    id         TEXT PRIMARY KEY,
    action_id  TEXT NOT NULL REFERENCES actions (id),
    company_id TEXT NOT NULL REFERENCES companies (id),
    -- What the action's rev became with it.
    rev        INTEGER NOT NULL,
    what       TEXT NOT NULL,
    status     TEXT NOT NULL,
    text       TEXT NOT NULL DEFAULT '',
    -- The due date asked for or given, or the day it was fixed.
    date       TEXT,
    -- What was said to a request for more time.
    answer     TEXT CHECK (answer IN ('yes', 'other', 'no')),
    -- A person who signed in, or the address the link was sent to.
    user_id    TEXT REFERENCES users (id),
    email      TEXT,
    at         TEXT NOT NULL,
    -- What the device said, when that is more than a minute away from at.
    phone_at   TEXT,
    CHECK ((user_id IS NULL) <> (email IS NULL)),
    UNIQUE (action_id, rev)
) STRICT;
-- +goose StatementBegin
CREATE TRIGGER action_events_no_update BEFORE UPDATE ON action_events BEGIN SELECT RAISE(ABORT, 'the history of an action never changes'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER action_events_no_delete BEFORE DELETE ON action_events BEGIN SELECT RAISE(ABORT, 'the history of an action never changes'); END;
-- +goose StatementEnd

-- Somebody asks for more time. The id is that of the event that asked. dropped is for a request that needs no answer
-- any more, because the action was fixed or got another fixer.
CREATE TABLE action_requests (
    id        TEXT PRIMARY KEY REFERENCES action_events (id),
    action_id TEXT NOT NULL REFERENCES actions (id),
    new_date  TEXT NOT NULL,
    reason    TEXT NOT NULL,
    state     TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'yes', 'other', 'no', 'dropped'))
) STRICT;
CREATE INDEX action_requests_action ON action_requests (action_id);
CREATE UNIQUE INDEX action_requests_open ON action_requests (action_id) WHERE state = 'open';

-- The link of a fixer without a login. Only the hash of its token is kept. It opens one action, as long as that
-- action is still with this address, until ends_at and never longer than 30 days after the action was closed.
CREATE TABLE action_links (
    token_hash BLOB PRIMARY KEY,
    action_id  TEXT NOT NULL REFERENCES actions (id),
    email      TEXT NOT NULL,
    created_at TEXT NOT NULL,
    ends_at    TEXT
) STRICT, WITHOUT ROWID;
CREATE INDEX action_links_action ON action_links (action_id);

-- An open window of such a link. It ends with the link.
CREATE TABLE action_link_sessions (
    token_hash BLOB PRIMARY KEY,
    link_hash  BLOB NOT NULL REFERENCES action_links (token_hash),
    expires_at TEXT NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX action_link_sessions_expires ON action_link_sessions (expires_at);
CREATE INDEX action_link_sessions_link ON action_link_sessions (link_hash);

-- Wrong tokens, to slow down somebody who guesses.
CREATE TABLE link_tries (
    address_hash BLOB NOT NULL,
    at           TEXT NOT NULL
) STRICT;
CREATE INDEX link_tries_address ON link_tries (address_hash, at);
CREATE INDEX link_tries_at ON link_tries (at);

-- One email about one event to one address.
CREATE TABLE action_mails (
    event_id   TEXT NOT NULL REFERENCES action_events (id),
    email      TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- In plain words, never what the mail server said.
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY (event_id, email)
) STRICT, WITHOUT ROWID;

-- The event that a photo of the fix came with. Until then nobody sees it but the one who is sending it.
ALTER TABLE files ADD COLUMN event_id TEXT REFERENCES action_events (id);
-- Who sent it by link. created_by is then the person who gave the action.
ALTER TABLE files ADD COLUMN link_email TEXT;
CREATE INDEX files_action ON files (action_id) WHERE action_id IS NOT NULL;

UPDATE actions SET priority_id = p.id, priority_name = p.name, priority_colour = p.colour
FROM priorities AS p WHERE p.company_id = actions.company_id AND p.standard = actions.priority;
UPDATE actions SET given_at = a.finished_at, given_by = a.auditor_id,
    question = coalesce((
        SELECT json_extract(question.value, '$.text')
        FROM checklist_versions AS v, json_each(v.content, '$.sections') AS section, json_each(section.value, '$.groups') AS part, json_each(part.value, '$.questions') AS question
        WHERE v.id = a.checklist_version_id AND json_extract(question.value, '$.id') = actions.question_id), ''),
    source_answer = (SELECT value FROM answers WHERE audit_id = a.id AND question_id = actions.question_id),
    department_id = coalesce((SELECT department_id FROM fixers AS f WHERE f.company_id = actions.company_id AND f.archived_at IS NULL
        AND (f.user_id = actions.fixer_user_id OR f.email = actions.fixer_email)), (SELECT department_id FROM sites WHERE id = a.site_id)),
    copy_to = coalesce((SELECT cc FROM fixers AS f WHERE f.company_id = actions.company_id AND f.archived_at IS NULL
        AND (f.user_id = actions.fixer_user_id OR f.email = actions.fixer_email)), '[]')
FROM audits AS a WHERE a.id = actions.audit_id AND a.status = 'finished' AND actions.archived_at IS NULL;
INSERT INTO action_events (id, action_id, company_id, rev, what, status, date, user_id, at)
SELECT id, id, company_id, rev, 'given', status, due_date, given_by, given_at FROM actions WHERE given_at IS NOT NULL;

-- +goose Down
DROP INDEX files_action;
ALTER TABLE files DROP COLUMN link_email;
ALTER TABLE files DROP COLUMN event_id;
DROP TABLE action_mails;
DROP TABLE link_tries;
DROP TABLE action_link_sessions;
DROP TABLE action_links;
DROP TABLE action_requests;
DROP TRIGGER action_events_no_delete;
DROP TABLE action_events;
DROP INDEX actions_done;
DROP INDEX actions_giver;
DROP INDEX actions_fixer;
ALTER TABLE actions DROP COLUMN closed_by;
ALTER TABLE actions DROP COLUMN closed_at;
ALTER TABLE actions DROP COLUMN fixed_on;
ALTER TABLE actions DROP COLUMN copy_to;
ALTER TABLE actions DROP COLUMN department_id;
ALTER TABLE actions DROP COLUMN priority_colour;
ALTER TABLE actions DROP COLUMN priority_name;
ALTER TABLE actions DROP COLUMN priority_id;
ALTER TABLE actions DROP COLUMN source_answer;
ALTER TABLE actions DROP COLUMN question;
ALTER TABLE actions DROP COLUMN given_by;
ALTER TABLE actions DROP COLUMN given_at;
-- What the older program does not know: everything that is not closed is open to it.
UPDATE actions SET status = 'open' WHERE status IN ('in_progress', 'waiting');
DROP TRIGGER companies_priorities;
DROP VIEW standard_priorities;
DROP TABLE priorities;
