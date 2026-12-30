package audits

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// ApprovalMail is what an email about an approval is made of.
type ApprovalMail struct {
	CompanyID, AuditID, UserID, Email string
	// Kind is asked or reminder for whoever has to decide, and approved or sent_back for the auditor.
	Kind   string
	Round  int
	At     time.Time
	Report model.AuditReport
}

// Told returns what an email about an approval says. Report has no ID when nobody has to hear it any more: somebody
// else is asked by now, a newer one is on its way, or the audit went on without it.
func (s *Service) Told(ctx context.Context, id string) (ApprovalMail, error) {
	m, at, counts := ApprovalMail{}, "", false
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT a.company_id, m.audit_id, m.user_id, m.email, m.kind, m.round, m.created_at,
		   u.disabled_at IS NULL AND u.email = m.email AND a.rounds = m.round AND a.archived_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM approval_mails n WHERE n.audit_id = m.audit_id AND n.round = m.round AND n.user_id = m.user_id AND n.id > m.id)
		   AND CASE m.kind WHEN 'approved' THEN a.status = 'finished' WHEN 'sent_back' THEN a.status = 'sent_back' ELSE a.status = 'waiting' AND p.asked_id = m.user_id END
		 FROM approval_mails m JOIN audits a ON a.id = m.audit_id JOIN users u ON u.id = m.user_id JOIN audit_approvals p ON p.audit_id = m.audit_id AND p.round = m.round
		 WHERE m.id = ?`, id).Scan(&m.CompanyID, &m.AuditID, &m.UserID, &m.Email, &m.Kind, &m.Round, &at, &counts)
	if errors.Is(err, sql.ErrNoRows) {
		return m, nil // the audit was deleted
	}
	if err != nil {
		return m, err
	}
	if m.At, err = db.ParseTime(at); err != nil || !counts {
		return m, err
	}
	m.Report, err = s.Report(ctx, access.App(m.CompanyID), m.AuditID)
	return m, err
}
