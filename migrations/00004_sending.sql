-- Sending the report by email: the mail server, how each checklist is mailed, and what was sent to whom.

-- +goose Up
-- An outside service of a company. For now there is one kind: its mail server.
CREATE TABLE connections (
    company_id TEXT NOT NULL REFERENCES companies (id),
    kind       TEXT NOT NULL CHECK (kind IN ('mail')),
    -- What is not secret, as JSON.
    settings   TEXT NOT NULL CHECK (json_valid(settings)),
    -- The password, encrypted with a key that is not in the database. Null when there is none.
    secret     BLOB,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (company_id, kind)
) STRICT;

-- A checklist without a row here is mailed the way a new one is.
CREATE TABLE report_settings (
    checklist_id    TEXT PRIMARY KEY REFERENCES checklists (id),
    company_id      TEXT NOT NULL REFERENCES companies (id),
    site_recipients INTEGER NOT NULL,
    -- Lists of addresses, as JSON.
    "to"            TEXT NOT NULL CHECK (json_valid("to")),
    cc              TEXT NOT NULL CHECK (json_valid(cc)),
    bcc             TEXT NOT NULL CHECK (json_valid(bcc)),
    subject         TEXT NOT NULL,
    message         TEXT NOT NULL,
    attach_pdf      INTEGER NOT NULL,
    highlights      INTEGER NOT NULL,
    combined        INTEGER NOT NULL,
    updated_at      TEXT NOT NULL
) STRICT;
CREATE INDEX report_settings_company ON report_settings (company_id);

CREATE TABLE site_recipients (
    site_id    TEXT NOT NULL REFERENCES sites (id),
    company_id TEXT NOT NULL REFERENCES companies (id),
    kind       TEXT NOT NULL CHECK (kind IN ('to', 'cc', 'bcc')),
    email      TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (site_id, email)
) STRICT;
CREATE INDEX site_recipients_company ON site_recipients (company_id);

CREATE TABLE sends (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    audit_id   TEXT NOT NULL REFERENCES audits (id),
    created_by TEXT NOT NULL REFERENCES users (id),
    subject    TEXT NOT NULL,
    message    TEXT NOT NULL,
    -- How the checklist was mailed when the send came in, so that a retry says the same as the first try.
    attach_pdf INTEGER NOT NULL,
    highlights INTEGER NOT NULL,
    combined   INTEGER NOT NULL,
    -- saved is a file on disk, for when there is no mail server.
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'saved', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- Why the last try failed, in our own words.
    last_error TEXT NOT NULL DEFAULT '',
    sent_at    TEXT,
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX sends_audit ON sends (audit_id, created_at);

-- Each address has its own state, so that a retry never mails somebody who already got it.
CREATE TABLE send_recipients (
    send_id    TEXT NOT NULL REFERENCES sends (id),
    email      TEXT NOT NULL COLLATE NOCASE,
    kind       TEXT NOT NULL CHECK (kind IN ('to', 'cc', 'bcc')),
    -- The order they were given in.
    place      INTEGER NOT NULL,
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'saved', 'failed')),
    last_error TEXT NOT NULL DEFAULT '',
    -- Set before the email is handed over and cleared by the answer. One that stays may have arrived.
    handed_at  TEXT,
    PRIMARY KEY (send_id, email)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE send_recipients;
DROP TABLE sends;
DROP TABLE site_recipients;
DROP TABLE report_settings;
DROP TABLE connections;
