-- What people may do and where: roles, the access rules in them and what each person has besides. And how a person gets a password.

-- +goose Up
CREATE TABLE roles (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    name        TEXT NOT NULL,
    name_key    TEXT NOT NULL,
    -- What the form starts with. It gives nothing by itself.
    type        TEXT NOT NULL CHECK (type IN ('auditor', 'admin')),
    description TEXT NOT NULL DEFAULT '',
    -- Counts the changes, so that two people do not overwrite each other.
    rev         INTEGER NOT NULL DEFAULT 1,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX roles_name ON roles (company_id, name_key) WHERE archived_at IS NULL;

CREATE TABLE access_rules (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    name        TEXT NOT NULL,
    name_key    TEXT NOT NULL,
    -- places has rows in access_rule_places. The other two have their parts or permissions in gives, as JSON.
    kind        TEXT NOT NULL CHECK (kind IN ('places', 'parts', 'permissions')),
    gives       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(gives)),
    rev         INTEGER NOT NULL DEFAULT 1,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX access_rules_name ON access_rules (company_id, name_key) WHERE archived_at IS NULL;

CREATE TABLE access_rule_places (
    rule_id       TEXT NOT NULL REFERENCES access_rules (id),
    department_id TEXT REFERENCES departments (id),
    site_id       TEXT REFERENCES sites (id),
    checklist_id  TEXT REFERENCES checklists (id),
    CHECK ((department_id IS NOT NULL) + (site_id IS NOT NULL) + (checklist_id IS NOT NULL) = 1)
) STRICT;
CREATE UNIQUE INDEX access_rule_places_one ON access_rule_places (rule_id, coalesce(department_id, site_id, checklist_id));

CREATE TABLE role_access_rules (
    role_id TEXT NOT NULL REFERENCES roles (id),
    rule_id TEXT NOT NULL REFERENCES access_rules (id),
    PRIMARY KEY (role_id, rule_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX role_access_rules_rule ON role_access_rules (rule_id);

-- NULL for the owner, who may do everything, and for a person who may do nothing.
ALTER TABLE users ADD COLUMN role_id TEXT REFERENCES roles (id);
CREATE INDEX users_role ON users (role_id);
-- The parts of the app that the person uses. One that is off takes away what the role gives there.
ALTER TABLE users ADD COLUMN uses_app INTEGER NOT NULL DEFAULT 1 CHECK (uses_app IN (0, 1));
ALTER TABLE users ADD COLUMN uses_web INTEGER NOT NULL DEFAULT 1 CHECK (uses_web IN (0, 1));
ALTER TABLE users ADD COLUMN uses_results INTEGER NOT NULL DEFAULT 1 CHECK (uses_results IN (0, 1));
ALTER TABLE users ADD COLUMN keeps_audits INTEGER NOT NULL DEFAULT 0 CHECK (keeps_audits IN (0, 1));
-- Somebody else chose the password, so that the person has to choose one first.
ALTER TABLE users ADD COLUMN new_password INTEGER NOT NULL DEFAULT 0 CHECK (new_password IN (0, 1));
ALTER TABLE users ADD COLUMN rev INTEGER NOT NULL DEFAULT 1;

-- The sites and checklists of one person. Without a row of a kind it is all that the role covers.
CREATE TABLE user_places (
    user_id      TEXT NOT NULL REFERENCES users (id),
    site_id      TEXT REFERENCES sites (id),
    checklist_id TEXT REFERENCES checklists (id),
    CHECK ((site_id IS NOT NULL) + (checklist_id IS NOT NULL) = 1)
) STRICT;
CREATE UNIQUE INDEX user_places_one ON user_places (user_id, coalesce(site_id, checklist_id));

-- What a person had until ended_at, a model.Access as access.Column gives it, and the department a site had until then. A phone without
-- signal may have started an audit before that. Both are kept for 30 days.
CREATE TABLE access_before (
    user_id  TEXT NOT NULL REFERENCES users (id),
    access   TEXT NOT NULL CHECK (json_valid(access)),
    ended_at TEXT NOT NULL
) STRICT;
CREATE INDEX access_before_user ON access_before (user_id, ended_at);
CREATE TABLE site_departments_before (
    site_id       TEXT NOT NULL REFERENCES sites (id),
    department_id TEXT REFERENCES departments (id),
    ended_at      TEXT NOT NULL
) STRICT;
CREATE INDEX site_departments_before_site ON site_departments_before (site_id, ended_at);

-- Who started an audit. It is theirs, as it is the auditor's.
ALTER TABLE audits ADD COLUMN created_by TEXT REFERENCES users (id);
UPDATE audits SET created_by = auditor_id;

CREATE VIEW first_roles (role, type, description, rule, gives) AS
VALUES ('Auditor', 'auditor', 'Does audits and sees the reports.', 'Audits and reports', '["do_audits","remove_audits","see_results"]'),
       ('Admin', 'admin', 'May do everything that the owner can give.', 'Everything', '["do_audits","remove_audits","set_up","manage_people","see_results","see_all_actions","approve_actions"]');
INSERT INTO roles (id, company_id, name, name_key, type, description, created_at, updated_at)
SELECT new_id(), c.id, f.role, fold(f.role), f.type, f.description, c.created_at, c.created_at FROM companies c CROSS JOIN first_roles f;
INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at)
SELECT new_id(), c.id, f.rule, fold(f.rule), 'permissions', f.gives, c.created_at, c.created_at FROM companies c CROSS JOIN first_roles f;
INSERT INTO role_access_rules (role_id, rule_id)
SELECT r.id, a.id FROM first_roles f JOIN roles r ON r.name = f.role JOIN access_rules a ON a.name = f.rule AND a.company_id = r.company_id;
-- Every company has them from its first moment, however it was made.
-- +goose StatementBegin
CREATE TRIGGER companies_roles AFTER INSERT ON companies BEGIN
    INSERT INTO roles (id, company_id, name, name_key, type, description, created_at, updated_at)
    SELECT new_id(), NEW.id, role, fold(role), type, description, NEW.created_at, NEW.created_at FROM first_roles;
    INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at)
    SELECT new_id(), NEW.id, rule, fold(rule), 'permissions', gives, NEW.created_at, NEW.created_at FROM first_roles;
    INSERT INTO role_access_rules (role_id, rule_id)
    SELECT r.id, a.id FROM first_roles f JOIN roles r ON r.company_id = NEW.id AND r.name = f.role JOIN access_rules a ON a.company_id = NEW.id AND a.name = f.rule;
END;
-- +goose StatementEnd

-- A company has one owner. Until now nothing held that, so the first one stays it.
UPDATE users SET is_owner = 0, role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND name = 'Admin')
WHERE is_owner = 1 AND EXISTS (SELECT 1 FROM users o WHERE o.company_id = users.company_id AND o.is_owner = 1 AND (o.created_at, o.id) < (users.created_at, users.id));
UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND name = 'Auditor') WHERE is_owner = 0 AND role_id IS NULL;
CREATE UNIQUE INDEX users_owner ON users (company_id) WHERE is_owner = 1;

-- A link in an email with which a person chooses a password. One that was used or ended is gone. Only a hash of the
-- secret in it is kept.
CREATE TABLE password_links (
    token_hash BLOB PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id),
    kind       TEXT NOT NULL CHECK (kind IN ('welcome', 'forgotten')),
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
) STRICT;
CREATE INDEX password_links_user ON password_links (user_id);
-- Every time somebody asked for such a link, to limit that. The hashes are keyed.
CREATE TABLE password_asks (
    email_hash   BLOB NOT NULL,
    address_hash BLOB NOT NULL,
    at           TEXT NOT NULL
) STRICT;
CREATE INDEX password_asks_email ON password_asks (email_hash, at);
CREATE INDEX password_asks_address ON password_asks (address_hash, at);
-- The emails with these links. user_id is NULL until it is known who that is.
CREATE TABLE person_mails (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('welcome', 'forgotten')),
    email      TEXT NOT NULL,
    user_id    TEXT REFERENCES users (id),
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- In plain words, never what the mail server said.
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX person_mails_user ON person_mails (user_id, created_at);

-- +goose Down
DROP TABLE person_mails;
DROP TABLE password_asks;
DROP TABLE password_links;
DROP INDEX users_owner;
DROP TRIGGER companies_roles;
DROP VIEW first_roles;
ALTER TABLE audits DROP COLUMN created_by;
DROP TABLE site_departments_before;
DROP TABLE access_before;
DROP TABLE user_places;
ALTER TABLE users DROP COLUMN rev;
ALTER TABLE users DROP COLUMN new_password;
ALTER TABLE users DROP COLUMN keeps_audits;
ALTER TABLE users DROP COLUMN uses_results;
ALTER TABLE users DROP COLUMN uses_web;
ALTER TABLE users DROP COLUMN uses_app;
DROP INDEX users_role;
ALTER TABLE users DROP COLUMN role_id;
DROP TABLE role_access_rules;
DROP TABLE access_rule_places;
DROP TABLE access_rules;
DROP TABLE roles;
