-- The changes to a checklist that are not published yet, and actions that fall away when an audit is finished.

-- +goose Up
-- One for each checklist, made at its first change. rev goes up with every save, so that two pages never write over
-- each other. published_rev is the state that the current version was made of.
CREATE TABLE checklist_drafts (
    checklist_id  TEXT PRIMARY KEY REFERENCES checklists (id),
    content       TEXT NOT NULL CHECK (json_valid(content)),
    rev           INTEGER NOT NULL,
    published_rev INTEGER NOT NULL DEFAULT 0,
    updated_by    TEXT NOT NULL REFERENCES users (id),
    updated_at    TEXT NOT NULL
) STRICT, WITHOUT ROWID;

-- An action of a question that turned out to be hidden when its audit was finished. It is kept, and nobody has to do it.
ALTER TABLE actions ADD COLUMN archived_at TEXT;

-- +goose Down
ALTER TABLE actions DROP COLUMN archived_at;
DROP TABLE checklist_drafts;
