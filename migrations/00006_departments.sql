-- Departments, fixers and tags of a company, and its branding. A name_key is the name in small letters, written with
-- fold(). It keeps a name unique among the ones in use without regard to case, also with letters such as É.

-- +goose Up
-- The picture of a logo never changes and is never deleted: a finished report can point to it.
CREATE TABLE logos (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES companies (id),
    type       TEXT NOT NULL CHECK (type IN ('image/png', 'image/jpeg')),
    content    BLOB NOT NULL,
    created_at TEXT NOT NULL
) STRICT;
-- +goose StatementBegin
CREATE TRIGGER logos_no_update BEFORE UPDATE ON logos
BEGIN
    SELECT RAISE(ABORT, 'a logo never changes');
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER logos_no_delete BEFORE DELETE ON logos
BEGIN
    SELECT RAISE(ABORT, 'a logo is never deleted');
END;
-- +goose StatementEnd
ALTER TABLE companies ADD COLUMN logo_id TEXT REFERENCES logos (id);

CREATE TABLE departments (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES companies (id),
    name          TEXT NOT NULL,
    name_key      TEXT NOT NULL,
    short_name    TEXT NOT NULL DEFAULT '',
    usual_start   TEXT NOT NULL DEFAULT '',
    usual_finish  TEXT NOT NULL DEFAULT '',
    -- Who approves more time on an action.
    extra_time_by TEXT NOT NULL DEFAULT 'admin' CHECK (extra_time_by IN ('admin', 'auditor')),
    logo_id       TEXT REFERENCES logos (id),
    archived_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX departments_name ON departments (company_id, name_key) WHERE archived_at IS NULL;

-- Who fixes things: a person of the company, or somebody outside with a name and an email.
CREATE TABLE fixers (
    id                TEXT PRIMARY KEY,
    company_id        TEXT NOT NULL REFERENCES companies (id),
    user_id           TEXT REFERENCES users (id),
    -- Empty for a person of the company, who has both already.
    name              TEXT NOT NULL DEFAULT '',
    name_key          TEXT NOT NULL DEFAULT '',
    email             TEXT NOT NULL DEFAULT '' CHECK (email = lower(email)),
    cc                TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(cc)),
    -- NULL for every department.
    department_id     TEXT REFERENCES departments (id),
    approval_required INTEGER NOT NULL DEFAULT 0 CHECK (approval_required IN (0, 1)),
    is_default        INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    archived_at       TEXT,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    CHECK ((user_id IS NULL) = (email <> '') AND (user_id IS NULL) = (name <> ''))
) STRICT;
CREATE UNIQUE INDEX fixers_person ON fixers (company_id, user_id) WHERE archived_at IS NULL AND user_id IS NOT NULL;
CREATE UNIQUE INDEX fixers_name ON fixers (company_id, name_key) WHERE archived_at IS NULL AND user_id IS NULL;
CREATE UNIQUE INDEX fixers_email ON fixers (company_id, email) WHERE archived_at IS NULL AND user_id IS NULL;
-- One default for every department together, and one for each.
CREATE UNIQUE INDEX fixers_default ON fixers (company_id, coalesce(department_id, '')) WHERE is_default = 1 AND archived_at IS NULL;

ALTER TABLE users ADD COLUMN department_id TEXT REFERENCES departments (id);
ALTER TABLE sites ADD COLUMN department_id TEXT REFERENCES departments (id);
ALTER TABLE sites ADD COLUMN usual_fixer_id TEXT REFERENCES fixers (id);
ALTER TABLE sites ADD COLUMN name_key TEXT NOT NULL DEFAULT '';
CREATE INDEX sites_department ON sites (department_id);

-- Until now two sites could have the same name. The first one keeps it and the others get a number, or their id when
-- there is a site with that number already.
UPDATE sites SET name = sites.name || ' (' || again.place || ')'
FROM (SELECT id, row_number() OVER (PARTITION BY company_id, fold(name) ORDER BY created_at, id) AS place FROM sites WHERE archived_at IS NULL) AS again
WHERE again.id = sites.id AND again.place > 1;
UPDATE sites SET name = sites.name || ' (' || sites.id || ')'
FROM (SELECT id, row_number() OVER (PARTITION BY company_id, fold(name) ORDER BY created_at, id) AS place FROM sites WHERE archived_at IS NULL) AS again
WHERE again.id = sites.id AND again.place > 1;
UPDATE sites SET name_key = fold(name);
CREATE UNIQUE INDEX sites_name ON sites (company_id, name_key) WHERE archived_at IS NULL;

CREATE TABLE tag_categories (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    name        TEXT NOT NULL,
    name_key    TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    shown_on    TEXT NOT NULL CHECK (shown_on IN ('sites', 'people', 'reports')),
    archived_at TEXT, -- a category that is not active
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX tag_categories_name ON tag_categories (company_id, name_key) WHERE archived_at IS NULL;

CREATE TABLE tags (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    category_id TEXT NOT NULL REFERENCES tag_categories (id),
    name        TEXT NOT NULL,
    name_key    TEXT NOT NULL,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX tags_name ON tags (company_id, name_key) WHERE archived_at IS NULL;
CREATE INDEX tags_category ON tags (category_id);

CREATE TABLE site_tags (
    site_id TEXT NOT NULL REFERENCES sites (id),
    tag_id  TEXT NOT NULL REFERENCES tags (id),
    PRIMARY KEY (site_id, tag_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX site_tags_tag ON site_tags (tag_id);

-- For the last score and the usual auditor of each site in the list.
CREATE INDEX audits_finished ON audits (site_id, audit_date, finished_at, auditor_id) WHERE status = 'finished';

-- Copied from the fixer when the action is made: somebody has to check the fix before the action closes.
ALTER TABLE actions ADD COLUMN approval_required INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE actions DROP COLUMN approval_required;
DROP INDEX audits_finished;
DROP TABLE site_tags;
DROP TABLE tags;
DROP TABLE tag_categories;
DROP INDEX sites_name;
DROP INDEX sites_department;
ALTER TABLE sites DROP COLUMN name_key;
ALTER TABLE sites DROP COLUMN usual_fixer_id;
ALTER TABLE sites DROP COLUMN department_id;
ALTER TABLE users DROP COLUMN department_id;
DROP TABLE fixers;
DROP TABLE departments;
ALTER TABLE companies DROP COLUMN logo_id;
DROP TABLE logos;
