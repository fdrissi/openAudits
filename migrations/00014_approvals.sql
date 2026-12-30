-- Audits and fixes that wait for a yes: the rules that ask for it, who decided what, and the emails and links for it.

-- +goose Up
CREATE TABLE approval_rules (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES companies (id),
    kind        TEXT NOT NULL CHECK (kind IN ('audits', 'actions')),
    approver_id TEXT NOT NULL REFERENCES users (id),
    -- Who decides when the approver did the audit. Without one it is the owner.
    stand_in_id TEXT REFERENCES users (id),
    signature   INTEGER NOT NULL DEFAULT 0 CHECK (signature IN (0, 1)),
    rev         INTEGER NOT NULL DEFAULT 1,
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;
CREATE INDEX approval_rules_company ON approval_rules (company_id, kind) WHERE archived_at IS NULL;

-- What a rule is for. Without a row of a kind it is for all of them.
CREATE TABLE approval_rule_places (
    rule_id       TEXT NOT NULL REFERENCES approval_rules (id),
    department_id TEXT REFERENCES departments (id),
    site_id       TEXT REFERENCES sites (id),
    checklist_id  TEXT REFERENCES checklists (id),
    CHECK ((department_id IS NOT NULL) + (site_id IS NOT NULL) + (checklist_id IS NOT NULL) = 1)
) STRICT;
CREATE UNIQUE INDEX approval_rule_places_one ON approval_rule_places (rule_id, coalesce(department_id, site_id, checklist_id));

-- The audits of this person need approval, also when no rule asks for it.
ALTER TABLE users ADD COLUMN needs_approval INTEGER NOT NULL DEFAULT 0 CHECK (needs_approval IN (0, 1));

-- How often it was finished, and when that was the first time. A schedule counts that time.
ALTER TABLE audits ADD COLUMN rounds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE audits ADD COLUMN first_finished_at TEXT;
UPDATE audits SET rounds = 1, first_finished_at = finished_at WHERE status = 'finished';
CREATE INDEX audits_waiting ON audits (company_id) WHERE status = 'waiting';
CREATE INDEX audits_sent_back ON audits (company_id) WHERE status = 'sent_back';

-- One row for every time that an audit was finished and had to wait, with what was decided.
CREATE TABLE audit_approvals (
    audit_id     TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    round        INTEGER NOT NULL,
    -- The rule as it was then. rule_id is NULL when only the person needed approval.
    rule_id      TEXT REFERENCES approval_rules (id),
    approver_id  TEXT NOT NULL REFERENCES users (id),
    stand_in_id  TEXT REFERENCES users (id),
    signature    INTEGER NOT NULL CHECK (signature IN (0, 1)),
    -- Who is asked now. NULL when nobody may decide.
    asked_id     TEXT REFERENCES users (id),
    asked_at     TEXT NOT NULL,
    auditor_id   TEXT NOT NULL REFERENCES users (id),
    decision     TEXT CHECK (decision IN ('approved', 'sent_back')),
    decided_by   TEXT REFERENCES users (id),
    -- The name as it was then, so that the report never changes.
    decided_name TEXT NOT NULL DEFAULT '',
    decided_at   TEXT,
    comment      TEXT NOT NULL DEFAULT '',
    -- A model.Signature.
    signed       TEXT CHECK (json_valid(signed)),
    -- The model.AuditReport of a version that was sent back.
    report       TEXT CHECK (json_valid(report)),
    PRIMARY KEY (audit_id, round),
    CHECK ((decision IS NULL) = (decided_by IS NULL) AND (decision IS NULL) = (decided_at IS NULL) AND (decision IS 'sent_back') = (report IS NOT NULL))
) STRICT, WITHOUT ROWID;

-- A version that was sent back shows this file, so its copies stay when the auditor takes it away.
ALTER TABLE files ADD COLUMN kept INTEGER NOT NULL DEFAULT 0 CHECK (kept IN (0, 1));

-- Who is asked to check the fix, once it is there. Until now that was whoever gave the action.
ALTER TABLE actions ADD COLUMN asked_id TEXT REFERENCES users (id);
UPDATE actions SET asked_id = given_by WHERE status = 'waiting';
CREATE INDEX actions_asked ON actions (asked_id, status, due_date) WHERE asked_id IS NOT NULL;

-- The report waits until the audit is approved.
ALTER TABLE sends ADD COLUMN held INTEGER NOT NULL DEFAULT 0 CHECK (held IN (0, 1));

-- A link in an email with which one person decides about one audit. Only a hash of the secret in it is kept.
CREATE TABLE approval_links (
    token_hash BLOB PRIMARY KEY,
    audit_id   TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    round      INTEGER NOT NULL,
    user_id    TEXT NOT NULL REFERENCES users (id),
    created_at TEXT NOT NULL,
    ends_at    TEXT NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX approval_links_audit ON approval_links (audit_id);
CREATE TABLE approval_link_sessions (
    token_hash BLOB PRIMARY KEY,
    link_hash  BLOB NOT NULL REFERENCES approval_links (token_hash) ON DELETE CASCADE,
    expires_at TEXT NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX approval_link_sessions_expires ON approval_link_sessions (expires_at);
CREATE INDEX approval_link_sessions_link ON approval_link_sessions (link_hash);

-- The emails to who decides and to the auditor.
CREATE TABLE approval_mails (
    id         TEXT PRIMARY KEY,
    audit_id   TEXT NOT NULL REFERENCES audits (id) ON DELETE CASCADE,
    round      INTEGER NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('asked', 'reminder', 'approved', 'sent_back')),
    user_id    TEXT NOT NULL REFERENCES users (id),
    email      TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'dropped', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    -- In plain words, never what the mail server said.
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX approval_mails_audit ON approval_mails (audit_id);

-- Whoever could do everything that a rule can give still can.
UPDATE access_rules SET gives = json_insert(gives, '$[#]', 'approve_audits'), rev = rev + 1
WHERE kind = 'permissions' AND (SELECT count(DISTINCT value) FROM json_each(gives)) = 7;
DROP VIEW first_roles;
CREATE VIEW first_roles (role, type, description, rule, gives) AS
VALUES ('Auditor', 'auditor', 'Does audits and sees the reports.', 'Audits and reports', '["do_audits","remove_audits","see_results"]'),
       ('Admin', 'admin', 'May do everything that the owner can give.', 'Everything', '["do_audits","remove_audits","set_up","manage_people","see_results","see_all_actions","approve_actions","approve_audits"]');

-- +goose Down
-- Before this there was no approval: what waits was finished, and what was sent back is in progress. A report that
-- waited does not go out by itself.
UPDATE sends SET held = 0, status = 'failed', last_error = 'It waited for approval when approvals were taken away. Send the report again.' WHERE held = 1;
UPDATE audits SET status = 'finished' WHERE status = 'waiting';
UPDATE audits SET status = 'in_progress' WHERE status = 'sent_back';
UPDATE access_rules SET gives = (SELECT json_group_array(value) FROM json_each(access_rules.gives) WHERE value <> 'approve_audits'), rev = rev + 1
WHERE EXISTS (SELECT 1 FROM json_each(gives) WHERE value = 'approve_audits');
DROP VIEW first_roles;
CREATE VIEW first_roles (role, type, description, rule, gives) AS
VALUES ('Auditor', 'auditor', 'Does audits and sees the reports.', 'Audits and reports', '["do_audits","remove_audits","see_results"]'),
       ('Admin', 'admin', 'May do everything that the owner can give.', 'Everything', '["do_audits","remove_audits","set_up","manage_people","see_results","see_all_actions","approve_actions"]');
DELETE FROM jobs WHERE kind IN ('approval-mail', 'approval-remind');
DROP TABLE approval_mails;
DROP TABLE approval_link_sessions;
DROP TABLE approval_links;
ALTER TABLE sends DROP COLUMN held;
DROP INDEX actions_asked;
ALTER TABLE actions DROP COLUMN asked_id;
ALTER TABLE files DROP COLUMN kept;
DROP TABLE audit_approvals;
DROP INDEX audits_waiting;
DROP INDEX audits_sent_back;
ALTER TABLE audits DROP COLUMN first_finished_at;
ALTER TABLE audits DROP COLUMN rounds;
ALTER TABLE users DROP COLUMN needs_approval;
DROP TABLE approval_rule_places;
DROP TABLE approval_rules;
