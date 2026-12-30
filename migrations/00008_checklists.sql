-- Names of checklists that are unique in a company, what the list of checklists shows, and Get started put away.

-- +goose Up
ALTER TABLE checklists ADD COLUMN name_key TEXT NOT NULL DEFAULT '';
-- How many questions are active in what the builder shows, so that the list does not read every checklist.
ALTER TABLE checklists ADD COLUMN questions INTEGER NOT NULL DEFAULT 0;
-- Who changed it last, at updated_at. NULL when nobody has since it was made.
ALTER TABLE checklists ADD COLUMN updated_by TEXT REFERENCES users (id);

-- Until now two checklists could have the same name. The first one keeps it and the others get a number, or their id
-- when there is a checklist with that number already.
UPDATE checklists SET name = checklists.name || ' (' || again.place || ')'
FROM (SELECT id, row_number() OVER (PARTITION BY company_id, fold(name) ORDER BY created_at, id) AS place FROM checklists WHERE archived_at IS NULL) AS again
WHERE again.id = checklists.id AND again.place > 1;
UPDATE checklists SET name = checklists.name || ' (' || checklists.id || ')'
FROM (SELECT id, row_number() OVER (PARTITION BY company_id, fold(name) ORDER BY created_at, id) AS place FROM checklists WHERE archived_at IS NULL) AS again
WHERE again.id = checklists.id AND again.place > 1;
UPDATE checklists SET name_key = fold(name);
CREATE UNIQUE INDEX checklists_name ON checklists (company_id, name_key) WHERE archived_at IS NULL;

UPDATE checklists SET questions = (
    SELECT count(*)
    FROM (SELECT coalesce((SELECT content FROM checklist_drafts WHERE checklist_id = checklists.id),
                          (SELECT content FROM checklist_versions WHERE id = checklists.current_version_id)) AS content) AS now,
         json_each(now.content, '$.sections') AS section, json_each(section.value, '$.groups') AS part, json_each(part.value, '$.questions') AS question
    WHERE json_extract(question.value, '$.active'));
UPDATE checklists SET updated_at = d.updated_at, updated_by = d.updated_by FROM checklist_drafts AS d WHERE d.checklist_id = checklists.id;

-- At how many sites a checklist was used.
CREATE INDEX audits_checklist ON audits (checklist_version_id, site_id);

ALTER TABLE users ADD COLUMN start_put_away INTEGER NOT NULL DEFAULT 0 CHECK (start_put_away IN (0, 1));

-- +goose Down
ALTER TABLE users DROP COLUMN start_put_away;
DROP INDEX audits_checklist;
DROP INDEX checklists_name;
ALTER TABLE checklists DROP COLUMN updated_by;
ALTER TABLE checklists DROP COLUMN questions;
ALTER TABLE checklists DROP COLUMN name_key;
