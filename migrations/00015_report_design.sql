-- How the report of a checklist looks, and what was changed about a finished audit.

-- +goose Up
-- A checklist without a row has the usual look.
CREATE TABLE report_designs (
    checklist_id TEXT PRIMARY KEY REFERENCES checklists (id),
    company_id   TEXT NOT NULL REFERENCES companies (id),
    -- A model.ReportDesign.
    design       TEXT NOT NULL CHECK (json_valid(design)),
    updated_at   TEXT NOT NULL
) STRICT;
CREATE INDEX report_designs_company ON report_designs (company_id);

-- One row for everything that was changed after an audit was finished. Nothing here is ever edited.
CREATE TABLE audit_changes (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    audit_id  TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('auditor', 'in_charge', 'date', 'field', 'design')),
    -- What an extra field was called.
    label     TEXT NOT NULL DEFAULT '',
    -- The old and the new value, in words as they were then.
    before    TEXT NOT NULL DEFAULT '',
    after     TEXT NOT NULL DEFAULT '',
    -- Who was the auditor until then. It stays their own work.
    before_id TEXT REFERENCES users (id),
    by_id     TEXT NOT NULL REFERENCES users (id),
    by_name   TEXT NOT NULL,
    at        TEXT NOT NULL
) STRICT;
CREATE INDEX audit_changes_audit ON audit_changes (audit_id, id);

-- +goose Down
DROP TABLE audit_changes;
DROP TABLE report_designs;
