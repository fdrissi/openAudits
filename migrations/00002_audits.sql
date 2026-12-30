-- rev is a counter the phone raises with every change. A lower or equal one arriving later changes nothing.

-- +goose Up
CREATE TABLE audits (
    id                   TEXT PRIMARY KEY,
    company_id           TEXT NOT NULL REFERENCES companies (id),
    checklist_version_id TEXT NOT NULL REFERENCES checklist_versions (id),
    site_id              TEXT NOT NULL REFERENCES sites (id),
    auditor_id           TEXT NOT NULL REFERENCES users (id),
    -- The day at the site, such as 2027-01-12.
    audit_date           TEXT NOT NULL,
    status               TEXT NOT NULL DEFAULT 'in_progress',
    summary              TEXT NOT NULL DEFAULT '',
    -- The strokes as JSON. Empty when the person typed their name instead.
    signature            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(signature)),
    signed_name          TEXT NOT NULL DEFAULT '',
    signed_at            TEXT,
    started_at           TEXT NOT NULL,
    finished_at          TEXT,
    rev                  INTEGER NOT NULL,
    -- The result, kept up to date with every answer and fixed when the audit is finished.
    score                INTEGER,
    result               TEXT NOT NULL,
    passed               INTEGER NOT NULL,
    failed               INTEGER NOT NULL,
    not_applicable       INTEGER NOT NULL,
    unanswered           INTEGER NOT NULL,
    -- The ids of the questions whose answer fails the audit, and the result of each section, as JSON.
    critical             TEXT NOT NULL CHECK (json_valid(critical)),
    sections             TEXT NOT NULL CHECK (json_valid(sections)),
    -- The names, brand colour and actions as they were at finish, as JSON. Null while in progress.
    snapshot             TEXT CHECK (json_valid(snapshot)),
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
) STRICT;
CREATE INDEX audits_company_date ON audits (company_id, audit_date DESC, started_at DESC, id DESC);
CREATE INDEX audits_site ON audits (site_id);

CREATE TABLE answers (
    audit_id    TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    question_id TEXT NOT NULL,
    -- JSON: text, a number, or null when the answer was cleared.
    value       TEXT NOT NULL CHECK (json_valid(value)),
    comment     TEXT NOT NULL DEFAULT '',
    rev         INTEGER NOT NULL,
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (audit_id, question_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE actions (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    audit_id      TEXT NOT NULL REFERENCES audits (id),
    question_id   TEXT NOT NULL,
    text          TEXT NOT NULL,
    -- Who fixes it: a person here, or the email of someone outside.
    fixer_user_id TEXT REFERENCES users (id),
    fixer_email   TEXT,
    priority      TEXT NOT NULL,
    due_date      TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open',
    rev           INTEGER NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    CHECK ((fixer_user_id IS NULL) <> (fixer_email IS NULL))
) STRICT;
CREATE INDEX actions_audit ON actions (audit_id);
CREATE INDEX actions_company_due ON actions (company_id, status, due_date);

-- A phone that lost its line can still have a change on its way. It must not bring a removed audit back.
CREATE TABLE removed_audits (
    company_id TEXT NOT NULL REFERENCES companies (id),
    id         TEXT NOT NULL,
    removed_at TEXT NOT NULL,
    PRIMARY KEY (company_id, id)
) STRICT, WITHOUT ROWID;

CREATE TABLE jobs (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    -- Says what the job is about, so that asking twice makes one job.
    key        TEXT NOT NULL UNIQUE,
    payload    TEXT NOT NULL CHECK (json_valid(payload)),
    run_at     TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    done_at    TEXT,
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX jobs_waiting ON jobs (kind, run_at) WHERE done_at IS NULL;
