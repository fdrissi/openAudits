package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

// GoneJob is the kind of job that deletes the PDFs of an audit that is not there any more. Its payload is a GonePayload.
const GoneJob = "reports-gone"

type GonePayload struct {
	AuditID string `json:"auditId"`
}

// DeletedError is for an audit that the owner deleted for good.
type DeletedError struct{ ByName, At string }

func (e *DeletedError) Error() string { return "the audit was deleted for good" }

// ErrNotArchived is for a report that has to be in the archive first.
var ErrNotArchived = errors.New("the audit is not archived")

// deleted returns a DeletedError for one that was deleted for good, to whoever could write to it, and else ErrNotFound.
func deleted(ctx context.Context, q db.Queryer, who access.Person, id string) error {
	var e DeletedError
	err := q.QueryRowContext(ctx,
		`SELECT trim(u.first_name || ' ' || u.last_name), d.deleted_at FROM deleted_audits d JOIN users u ON u.id = d.deleted_by
		 WHERE d.id = ? AND d.company_id = ? AND ? IN (SELECT value FROM json_each(d.own))`, id, who.CompanyID, who.ID).Scan(&e.ByName, &e.At)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return &e
}

// OnDelete names one more who is told about audits that are deleted for good.
func (s *Service) OnDelete(told Removed) { s.deleted = append(s.deleted, told) }

// Deletion says what goes with an archived audit.
func (s *Service) Deletion(ctx context.Context, who access.Person, id string) (model.AuditDeletion, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.AuditDeletion{}, err
	}
	defer tx.Rollback()
	_, out, err := deletion(ctx, tx, who, id)
	return out, err
}

func deletion(ctx context.Context, tx *sql.Tx, who access.Person, id string) (matter, model.AuditDeletion, error) {
	var out model.AuditDeletion
	if !who.IsOwner() {
		return matter{}, out, access.ErrNotAllowed
	}
	m, _, err := closedFor(ctx, tx, who, id, model.MayRemoveAudits)
	if err != nil {
		return m, out, err
	}
	if !m.archived {
		return m, out, ErrNotArchived
	}
	report, err := ReportOf(ctx, tx, who.CompanyID, id)
	if err != nil {
		return m, out, err
	}
	out = model.AuditDeletion{ChecklistName: report.ChecklistName, SiteName: report.Site.Name, Date: report.Date}
	err = tx.QueryRowContext(ctx,
		`SELECT (SELECT count(*) FROM files WHERE kind = 'photo' AND (archived_at IS NULL OR kept = 1) AND (audit_id = ?1 OR action_id IN (SELECT id FROM actions WHERE audit_id = ?1))),
		   (SELECT count(*) FROM actions WHERE audit_id = ?1 AND given_at IS NOT NULL)`, id).Scan(&out.Photos, &out.Actions)
	return m, out, err
}

// DeleteForGood takes an archived audit away with everything of it. What the schedule counted stays. A second time it
// does nothing.
func (s *Service) DeleteForGood(ctx context.Context, who access.Person, id string, in model.DeleteAudit) error {
	return access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		if !who.IsOwner() {
			return access.ErrNotAllowed
		}
		if gone, err := has(ctx, tx, `SELECT 1 FROM deleted_audits WHERE id = ? AND company_id = ?`, id, who.CompanyID); err != nil || gone {
			return err
		}
		m, about, err := deletion(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(in.ChecklistName), strings.TrimSpace(about.ChecklistName)) {
			return refuse("checklistName", "This is not the name of the checklist. Type it as it is above.")
		}
		own, err := json.Marshal(m.own)
		if err != nil {
			return err
		}
		now := s.now()
		// The history of its actions can go only once this is there.
		if _, err := tx.ExecContext(ctx, `INSERT INTO deleted_audits (id, company_id, checklist_name, site_name, audit_date, own, deleted_by, deleted_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, who.CompanyID, about.ChecklistName, about.SiteName, about.Date, string(own), who.ID, db.Time(now)); err != nil {
			return err
		}
		for _, told := range s.deleted {
			if err := told(ctx, tx, who.CompanyID, id); err != nil {
				return err
			}
		}
		var files string
		if err := tx.QueryRowContext(ctx, `SELECT json_group_array(id) FROM files WHERE audit_id = ?1 OR action_id IN (SELECT id FROM actions WHERE audit_id = ?1)`, id).Scan(&files); err != nil {
			return err
		}
		var ids []string
		if err := json.Unmarshal([]byte(files), &ids); err != nil {
			return err
		}
		if err := DropFiles(ctx, tx, who.CompanyID, ids, now); err != nil {
			return err
		}
		for _, query := range goes {
			if _, err := tx.ExecContext(ctx, query, id); err != nil {
				return err
			}
		}
		return jobs.Add(ctx, tx, GoneJob, GoneJob+":"+id, GonePayload{id}, now)
	})
}

// goes is what is taken away with an audit, in an order in which nothing refers to what is gone. The rows of its files
// stay without what they said, until their copies are deleted.
var goes = func() []string {
	const (
		ofActions = `(SELECT id FROM actions WHERE audit_id = ?1)`
		ofEvents  = `(SELECT id FROM action_events WHERE action_id IN ` + ofActions + `)`
	)
	return []string{
		`UPDATE files SET kept = 0, event_id = NULL, link_email = NULL, name = '', marks = '[]' WHERE audit_id = ?1 OR action_id IN ` + ofActions,
		`DELETE FROM jobs WHERE key = 'report:' || ?1
		   OR key IN (SELECT 'mail:' || id FROM sends WHERE audit_id = ?1)
		   OR key IN (SELECT 'approval-mail:' || id FROM approval_mails WHERE audit_id = ?1)
		   OR key IN (SELECT 'approval-remind:' || audit_id || ':' || round FROM audit_approvals WHERE audit_id = ?1)
		   OR key IN (SELECT 'action-mail:' || event_id || ':' || email FROM action_mails WHERE event_id IN ` + ofEvents + `)`,
		`DELETE FROM action_mails WHERE event_id IN ` + ofEvents,
		`DELETE FROM action_requests WHERE action_id IN ` + ofActions,
		`DELETE FROM action_link_sessions WHERE link_hash IN (SELECT token_hash FROM action_links WHERE action_id IN ` + ofActions + `)`,
		`DELETE FROM action_links WHERE action_id IN ` + ofActions,
		`DELETE FROM reminder_actions WHERE action_id IN ` + ofActions,
		`DELETE FROM action_events WHERE action_id IN ` + ofActions,
		`DELETE FROM actions WHERE audit_id = ?1`,
		`DELETE FROM send_recipients WHERE send_id IN (SELECT id FROM sends WHERE audit_id = ?1)`,
		`DELETE FROM sends WHERE audit_id = ?1`,
		// The planned audit stays done, on time or late as it was.
		`UPDATE occurrences SET late = (SELECT coalesce(first_finished_at, finished_at) > occurrences.due_at FROM audits WHERE id = ?1), audit_id = NULL WHERE audit_id = ?1`,
		// Its answers, approvals and corrections go with it.
		`DELETE FROM audits WHERE id = ?1`,
	}
}()
