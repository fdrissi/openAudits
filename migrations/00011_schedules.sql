-- The schedule: what is audited where, by whom and on which days, and every audit that comes from it.

-- +goose Up
CREATE TABLE schedules (
    id           TEXT PRIMARY KEY,
    company_id   TEXT NOT NULL REFERENCES companies (id),
    title        TEXT NOT NULL,
    title_key    TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    description  TEXT NOT NULL DEFAULT '',
    -- Counts the changes, so that one that is sent twice counts once and two people do not overwrite each other.
    rev          INTEGER NOT NULL,
    -- The first day without audits, for one that was stopped.
    stopped_from TEXT,
    created_by   TEXT NOT NULL REFERENCES users (id),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
) STRICT;
CREATE INDEX schedules_company ON schedules (company_id, title_key);

-- What a schedule says from one day on until the day before until_on. A change adds a new one, and the audits from
-- before keep theirs. The last one has no until_on, unless the schedule was stopped.
CREATE TABLE schedule_versions (
    id           TEXT PRIMARY KEY,
    schedule_id  TEXT NOT NULL REFERENCES schedules (id),
    from_on      TEXT NOT NULL,
    until_on     TEXT,
    checklist_id TEXT NOT NULL REFERENCES checklists (id),
    -- A model.Rule as JSON, with its first day and its end.
    rule         TEXT NOT NULL CHECK (json_valid(rule)),
    -- Times of the day at the site, such as 08:00. start_time can be empty.
    start_time   TEXT NOT NULL,
    finish_by    TEXT NOT NULL,
    -- How long before it is due the people get an email. NULL for none.
    warn_number  INTEGER CHECK (warn_number > 0),
    warn_unit    TEXT NOT NULL DEFAULT 'hours' CHECK (warn_unit IN ('hours', 'days')),
    -- Who else gets an email when it is done or late. Empty for nobody.
    notify       TEXT NOT NULL DEFAULT '',
    locks        INTEGER NOT NULL CHECK (locks IN (0, 1)),
    swaps        INTEGER NOT NULL CHECK (swaps IN (0, 1)),
    -- How long before the start time it can be started. Both 0 for not at all.
    early_days   INTEGER NOT NULL CHECK (early_days >= 0),
    early_hours  INTEGER NOT NULL CHECK (early_hours >= 0),
    created_at   TEXT NOT NULL
) STRICT;
CREATE INDEX schedule_versions_schedule ON schedule_versions (schedule_id, from_on);
CREATE INDEX schedule_versions_checklist ON schedule_versions (checklist_id);

CREATE TABLE schedule_sites (
    version_id TEXT NOT NULL REFERENCES schedule_versions (id),
    site_id    TEXT NOT NULL REFERENCES sites (id),
    PRIMARY KEY (version_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX schedule_sites_site ON schedule_sites (site_id);

CREATE TABLE schedule_people (
    version_id TEXT NOT NULL REFERENCES schedule_versions (id),
    user_id    TEXT NOT NULL REFERENCES users (id),
    PRIMARY KEY (version_id, user_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX schedule_people_user ON schedule_people (user_id);

-- One audit at one site on one day.
CREATE TABLE occurrences (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    schedule_id TEXT NOT NULL REFERENCES schedules (id),
    version_id  TEXT NOT NULL REFERENCES schedule_versions (id),
    site_id     TEXT NOT NULL REFERENCES sites (id),
    -- The day at the site. The two moments come from it, with the times of the version and the time zone of the site.
    day         TEXT NOT NULL,
    opens_at    TEXT NOT NULL,
    due_at      TEXT NOT NULL,
    -- dropped is for a day that a change of the schedule took away. A phone may have started it before that.
    state       TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'started', 'done', 'skipped', 'dropped')),
    state_at    TEXT NOT NULL,
    -- Why it was skipped.
    reason      TEXT NOT NULL DEFAULT '',
    -- Who does it, when that is not anyone of the schedule.
    assigned_to TEXT REFERENCES users (id),
    -- The one audit that holds it.
    audit_id    TEXT UNIQUE REFERENCES audits (id),
    CHECK ((audit_id IS NOT NULL) = (state IN ('started', 'done'))),
    UNIQUE (schedule_id, site_id, day)
) STRICT;
CREATE INDEX occurrences_company ON occurrences (company_id, day);
CREATE INDEX occurrences_version ON occurrences (version_id, day);
CREATE INDEX occurrences_site ON occurrences (site_id, day);

-- What the phone said the audit was started from. apart says why it does not hold that one, and is empty when it does.
ALTER TABLE audits ADD COLUMN occurrence_id TEXT;
ALTER TABLE audits ADD COLUMN apart TEXT NOT NULL DEFAULT '';
-- By how many minutes the clock of the phone was ahead when the audit arrived. Less than 0 is behind.
ALTER TABLE audits ADD COLUMN clock_off INTEGER NOT NULL DEFAULT 0;
CREATE INDEX audits_occurrence ON audits (occurrence_id) WHERE occurrence_id IS NOT NULL;

-- +goose Down
DROP INDEX audits_occurrence;
ALTER TABLE audits DROP COLUMN clock_off;
ALTER TABLE audits DROP COLUMN apart;
ALTER TABLE audits DROP COLUMN occurrence_id;
DROP TABLE occurrences;
DROP TABLE schedule_people;
DROP TABLE schedule_sites;
DROP TABLE schedule_versions;
DROP TABLE schedules;
