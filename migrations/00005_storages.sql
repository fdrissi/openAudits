-- Photo storage of one's own: buckets of a company beside the folder on this computer, and moving files to them.

-- +goose Up
-- The row 'local' is the folder on this computer. It belongs to no company, and every company can use it. Where a
-- storage is never changes, because files are there.
ALTER TABLE storages RENAME COLUMN kind TO provider;
ALTER TABLE storages ADD COLUMN company_id TEXT REFERENCES companies (id);
ALTER TABLE storages ADD COLUMN name TEXT NOT NULL DEFAULT '';
-- What is not secret, as JSON.
ALTER TABLE storages ADD COLUMN settings TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings));
-- The secret key, encrypted with a key that is not in the database.
ALTER TABLE storages ADD COLUMN secret BLOB;
-- New files of the company go to its active storage. When none is active they go to the folder.
ALTER TABLE storages ADD COLUMN active INTEGER NOT NULL DEFAULT 0;
-- Set when the owner removes a storage. The row stays, because removed files still name it.
ALTER TABLE storages ADD COLUMN retired_at TEXT;
CREATE UNIQUE INDEX storages_active ON storages (company_id) WHERE active = 1;
CREATE INDEX file_copies_storage ON file_copies (storage_id, file_id);

-- The last move of files between two storages, one for each company.
CREATE TABLE storage_moves (
    company_id TEXT PRIMARY KEY REFERENCES companies (id),
    -- Another one after each start, so that a job of an earlier start does nothing.
    run        TEXT NOT NULL,
    from_id    TEXT NOT NULL REFERENCES storages (id),
    to_id      TEXT NOT NULL REFERENCES storages (id),
    status     TEXT NOT NULL CHECK (status IN ('running', 'stopped', 'done')),
    -- Why it stopped or waits, in our own words. Empty when the owner stopped it.
    reason     TEXT NOT NULL DEFAULT '',
    moved      INTEGER NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

-- The files that the move could not take. They are still where they were.
CREATE TABLE storage_move_failures (
    company_id TEXT NOT NULL REFERENCES companies (id),
    file_id    TEXT NOT NULL REFERENCES files (id),
    reason     TEXT NOT NULL,
    PRIMARY KEY (company_id, file_id)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE storage_move_failures;
DROP TABLE storage_moves;
DROP INDEX file_copies_storage;
DROP INDEX storages_active;
ALTER TABLE storages DROP COLUMN retired_at;
ALTER TABLE storages DROP COLUMN active;
ALTER TABLE storages DROP COLUMN secret;
ALTER TABLE storages DROP COLUMN settings;
ALTER TABLE storages DROP COLUMN name;
ALTER TABLE storages DROP COLUMN company_id;
ALTER TABLE storages RENAME COLUMN provider TO kind;
