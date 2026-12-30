-- Extra fields about an audit itself, and tags on questions that group them in a report.

-- +goose Up
-- checklist_id and department_id are empty for every one.
CREATE TABLE extra_fields (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    checklist_id  TEXT REFERENCES checklists (id),
    department_id TEXT REFERENCES departments (id),
    name          TEXT NOT NULL,
    name_key      TEXT NOT NULL,
    -- The newest row in extra_field_versions.
    version       INTEGER NOT NULL,
    in_list       INTEGER NOT NULL CHECK (in_list IN (0, 1)),
    required      INTEGER NOT NULL CHECK (required IN (0, 1)),
    place         INTEGER NOT NULL,
    archived_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX extra_fields_name ON extra_fields (company_id, name_key) WHERE archived_at IS NULL;

-- What a phone showed can be older than what the field is now, and the value is held to what it showed.
CREATE TABLE extra_field_versions (
    field_id TEXT NOT NULL REFERENCES extra_fields (id),
    version  INTEGER NOT NULL,
    label    TEXT NOT NULL,
    type     TEXT NOT NULL CHECK (type IN ('text', 'number', 'email', 'list')),
    -- The texts to choose from, as JSON. Only a list has some.
    choices  TEXT NOT NULL CHECK (json_valid(choices)),
    PRIMARY KEY (field_id, version)
) STRICT, WITHOUT ROWID;

-- The fields that an audit has. An empty value was not filled in, and refused says why another one was not kept.
CREATE TABLE audit_fields (
    audit_id TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    field_id TEXT NOT NULL,
    version  INTEGER NOT NULL,
    value    TEXT NOT NULL DEFAULT '',
    refused  TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (audit_id, field_id),
    FOREIGN KEY (field_id, version) REFERENCES extra_field_versions (field_id, version)
) STRICT, WITHOUT ROWID;
CREATE INDEX audit_fields_field ON audit_fields (field_id);

-- A question holds the code itself, so a code never changes.
CREATE TABLE report_tags (
    id           TEXT PRIMARY KEY,
    company_id   TEXT NOT NULL REFERENCES companies (id),
    checklist_id TEXT REFERENCES checklists (id),
    code         TEXT NOT NULL,
    code_key     TEXT NOT NULL,
    description  TEXT NOT NULL,
    archived_at  TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX report_tags_code ON report_tags (company_id, coalesce(checklist_id, ''), code_key) WHERE archived_at IS NULL;

-- The texts that the questions have as tags until now, once for each checklist.
INSERT INTO report_tags (id, company_id, checklist_id, code, code_key, description, created_at, updated_at)
SELECT new_id(), company_id, id, min(tag), fold(tag), min(tag), max(updated_at), max(updated_at)
FROM (
    SELECT c.company_id, c.id, c.updated_at, trim(t.value) AS tag
    FROM (
        SELECT checklist_id, content FROM checklist_drafts
        UNION ALL SELECT v.checklist_id, v.content FROM checklist_versions v JOIN checklists c ON c.current_version_id = v.id
    ) x JOIN checklists c ON c.id = x.checklist_id, json_tree(x.content) t
    WHERE t.type = 'text' AND t.path LIKE '$.sections%.tags'
)
WHERE tag <> ''
GROUP BY company_id, id, fold(tag);

-- +goose Down
DROP TABLE report_tags;
DROP TABLE audit_fields;
DROP TABLE extra_field_versions;
DROP TABLE extra_fields;
