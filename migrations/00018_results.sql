-- +goose Up

-- How each question of an audit counted, for the ones that were asked when it was finished. What has no result, such as
-- a text, has a row of noughts. Whether an audit counts in a figure is only for its row in audits to say.
CREATE TABLE answer_results (
    audit_id       TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    question_id    TEXT NOT NULL,
    -- Where the question was in that version of the checklist.
    section_id     TEXT NOT NULL,
    place          INTEGER NOT NULL,
    passed         INTEGER NOT NULL CHECK (passed IN (0, 1)),
    failed         INTEGER NOT NULL CHECK (failed IN (0, 1)),
    not_applicable INTEGER NOT NULL CHECK (not_applicable IN (0, 1)),
    -- A failed answer that failed the whole audit.
    critical       INTEGER NOT NULL CHECK (critical IN (0, 1)),
    PRIMARY KEY (audit_id, question_id),
    CHECK (passed + failed + not_applicable <= 1 AND critical <= failed)
) STRICT, WITHOUT ROWID;
CREATE INDEX answer_results_failed ON answer_results (audit_id, question_id) WHERE failed = 1;

-- judged is the function of the app that counts the answers, in internal/db.
INSERT INTO answer_results (audit_id, question_id, section_id, place, passed, failed, not_applicable, critical)
SELECT a.id, j.value ->> 0, j.value ->> 1, j.key, j.value ->> 2, j.value ->> 3, j.value ->> 4, j.value ->> 5
FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id,
    json_each(judged(v.content, (SELECT json_group_object(question_id, json(value)) FROM answers WHERE audit_id = a.id))) j
WHERE a.status IN ('finished', 'waiting');

-- The photos of the answers of an audit, which can be counted without reading their rows.
CREATE INDEX files_photos ON files (audit_id, question_id) WHERE kind = 'photo' AND action_id IS NULL AND archived_at IS NULL AND stored_at IS NOT NULL;

-- Photos can be downloaded too. A CHECK cannot change, so the table is made again.
CREATE TABLE downloads_new (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    user_id    TEXT NOT NULL REFERENCES users (id),
    kind       TEXT NOT NULL CHECK (kind IN ('pdfs', 'export', 'photos')),
    -- What was asked for: a model.DownloadRequest.
    request    TEXT NOT NULL CHECK (json_valid(request)),
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'ready', 'failed')),
    -- How many PDFs, audits or photos there are, and how many of them are done.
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
INSERT INTO downloads_new SELECT id, company_id, user_id, kind, request, status, total, done, left_out, problem, name, size, access, until, created_at FROM downloads;
DROP TABLE downloads;
ALTER TABLE downloads_new RENAME TO downloads;
CREATE UNIQUE INDEX downloads_waiting ON downloads (user_id, kind) WHERE status = 'waiting';
CREATE INDEX downloads_user ON downloads (user_id, created_at);

-- +goose Down

-- A file with photos that was made stays in the data folder: only its row knows of it.
DELETE FROM jobs WHERE kind = 'download-photos';
CREATE TABLE downloads_old (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    user_id    TEXT NOT NULL REFERENCES users (id),
    kind       TEXT NOT NULL CHECK (kind IN ('pdfs', 'export')),
    request    TEXT NOT NULL CHECK (json_valid(request)),
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'ready', 'failed')),
    total      INTEGER NOT NULL DEFAULT 0,
    done       INTEGER NOT NULL DEFAULT 0,
    left_out   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(left_out)),
    problem    TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL DEFAULT '',
    size       INTEGER NOT NULL DEFAULT 0,
    access     TEXT NOT NULL DEFAULT '',
    until      TEXT,
    created_at TEXT NOT NULL
) STRICT;
INSERT INTO downloads_old SELECT id, company_id, user_id, kind, request, status, total, done, left_out, problem, name, size, access, until, created_at FROM downloads WHERE kind <> 'photos';
DROP TABLE downloads;
ALTER TABLE downloads_old RENAME TO downloads;
CREATE UNIQUE INDEX downloads_waiting ON downloads (user_id, kind) WHERE status = 'waiting';
CREATE INDEX downloads_user ON downloads (user_id, created_at);
DROP INDEX files_photos;
DROP TABLE answer_results;
