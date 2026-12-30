-- Ids are UUIDv7 in text. Times are UTC text of one fixed width, so they sort as they read.

-- +goose Up
CREATE TABLE companies (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    short_name   TEXT NOT NULL DEFAULT '',
    usual_start  TEXT NOT NULL DEFAULT '',
    usual_finish TEXT NOT NULL DEFAULT '',
    brand_colour TEXT NOT NULL DEFAULT '#1F3A5F',
    archived_at  TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
) STRICT;

CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    email         TEXT NOT NULL UNIQUE CHECK (email = lower(email)),
    -- Empty for a person who has no way to sign in.
    password_hash TEXT NOT NULL DEFAULT '',
    first_name    TEXT NOT NULL,
    last_name     TEXT NOT NULL DEFAULT '',
    job_title     TEXT NOT NULL DEFAULT '',
    short_name    TEXT NOT NULL DEFAULT '',
    time_zone     TEXT NOT NULL,
    is_owner      INTEGER NOT NULL DEFAULT 0 CHECK (is_owner IN (0, 1)),
    disabled_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;
CREATE INDEX users_company ON users (company_id);

CREATE TABLE sessions (
    token_hash   BLOB PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users (id),
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
) STRICT;
CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);

CREATE TABLE sign_in_attempts (
    email_hash   BLOB NOT NULL,
    address_hash BLOB NOT NULL,
    at           TEXT NOT NULL
) STRICT;
CREATE INDEX sign_in_attempts_email ON sign_in_attempts (email_hash, at);
CREATE INDEX sign_in_attempts_address ON sign_in_attempts (address_hash, at);
CREATE INDEX sign_in_attempts_at ON sign_in_attempts (at);

CREATE TABLE sites (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    name        TEXT NOT NULL,
    code        TEXT NOT NULL DEFAULT '',
    address     TEXT NOT NULL DEFAULT '',
    postcode    TEXT NOT NULL DEFAULT '',
    latitude    REAL,
    longitude   REAL,
    time_zone   TEXT NOT NULL,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE INDEX sites_company ON sites (company_id);

CREATE TABLE checklists (
    id                 TEXT PRIMARY KEY,
    company_id         TEXT NOT NULL REFERENCES companies (id),
    name               TEXT NOT NULL,
    current_version_id TEXT REFERENCES checklist_versions (id),
    archived_at        TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
) STRICT;
CREATE INDEX checklists_company ON checklists (company_id);

CREATE TABLE checklist_versions (
    id           TEXT PRIMARY KEY,
    checklist_id TEXT NOT NULL REFERENCES checklists (id),
    number       INTEGER NOT NULL,
    content      TEXT NOT NULL CHECK (json_valid(content)),
    published_at TEXT NOT NULL,
    UNIQUE (checklist_id, number)
) STRICT;

-- An audit points at the version it was started with, so an old report never changes.
-- +goose StatementBegin
CREATE TRIGGER checklist_versions_no_update BEFORE UPDATE ON checklist_versions
BEGIN
    SELECT RAISE(ABORT, 'a published checklist version never changes');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER checklist_versions_no_delete BEFORE DELETE ON checklist_versions
BEGIN
    SELECT RAISE(ABORT, 'a published checklist version is never deleted');
END;
-- +goose StatementEnd
