-- Photos and other files, and what a person sets for themselves.

-- +goose Up
-- Where files are kept. Every file says which one has it, so that more can be added later.
CREATE TABLE storages (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    created_at TEXT NOT NULL
) STRICT;
INSERT INTO storages (id, kind, created_at) VALUES ('local', 'local', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));

CREATE TABLE files (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    -- photo and attachment belong to an audit, picture to a question of a checklist.
    kind        TEXT NOT NULL CHECK (kind IN ('photo', 'attachment', 'picture')),
    -- Not a foreign key: the row stays, archived, when its audit is removed.
    audit_id    TEXT,
    question_id TEXT NOT NULL,
    action_id   TEXT,
    name        TEXT NOT NULL,
    -- The size and the SHA-256 are of the file as the phone sends it. The width and height are of the full copy.
    type        TEXT NOT NULL,
    size        INTEGER NOT NULL,
    sha256      TEXT NOT NULL,
    width       INTEGER NOT NULL DEFAULT 0,
    height      INTEGER NOT NULL DEFAULT 0,
    -- What was drawn on it, as JSON, in the photo's own coordinates.
    marks       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(marks)),
    taken_at    TEXT NOT NULL,
    -- Null until the content has arrived.
    storage_id  TEXT REFERENCES storages (id),
    stored_at   TEXT,
    created_by  TEXT NOT NULL REFERENCES users (id),
    rev         INTEGER NOT NULL,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE INDEX files_audit ON files (audit_id);
CREATE INDEX files_company ON files (company_id);

CREATE TABLE file_copies (
    file_id    TEXT NOT NULL REFERENCES files (id),
    copy       TEXT NOT NULL CHECK (copy IN ('full', 'report', 'thumb')),
    storage_id TEXT NOT NULL REFERENCES storages (id),
    key        TEXT NOT NULL,
    type       TEXT NOT NULL,
    size       INTEGER NOT NULL,
    sha256     TEXT NOT NULL,
    PRIMARY KEY (file_id, copy)
) STRICT, WITHOUT ROWID;

-- Audits that were finished before there were files.
UPDATE audits SET snapshot = json_set(snapshot, '$.files', json('[]')) WHERE snapshot IS NOT NULL;

-- The strokes of the saved signature as JSON, offered when signing off.
ALTER TABLE users ADD COLUMN signature TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(signature));
ALTER TABLE users ADD COLUMN photo_quality TEXT NOT NULL DEFAULT 'standard';

-- +goose Down
ALTER TABLE users DROP COLUMN photo_quality;
ALTER TABLE users DROP COLUMN signature;
UPDATE audits SET snapshot = json_remove(snapshot, '$.files') WHERE snapshot IS NOT NULL;
DROP TABLE file_copies;
DROP TABLE files;
DROP TABLE storages;
