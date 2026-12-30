package mail

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

// ErrTooMany means that more reports were chosen than go out at once.
var ErrTooMany = errors.New("too many reports to email at once")

// UsualEmails says what would go out if these reports were emailed again, each the way of its own checklist.
func (s *Service) UsualEmails(ctx context.Context, who access.Person, ids []string) (model.ReportEmails, error) {
	if len(ids) > audits.MaxTogether {
		return model.ReportEmails{}, ErrTooMany
	}
	sum := newSum()
	for _, id := range ids {
		in, how, err := usualSend(ctx, s.db.Read, who, id)
		if err == nil {
			sum.add(in, how)
		} else if err := sum.leaveOut(ctx, s.db.Read, who, id, err); err != nil {
			return model.ReportEmails{}, err
		}
	}
	return sum.ReportEmails, nil
}

// EmailAgain sends them. The same ids of emails again are the same emails.
func (s *Service) EmailAgain(ctx context.Context, who access.Person, emails []model.ReportEmail) (model.ReportEmails, error) {
	if len(emails) > audits.MaxTogether {
		return model.ReportEmails{}, ErrTooMany
	}
	sum := newSum()
	for _, one := range emails {
		// Each on its own, so that the others who write are not kept waiting for 200 of them.
		err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
			in, how, err := usualSend(ctx, tx, who, one.AuditID)
			if err == nil {
				err = s.save(ctx, tx, who, one.AuditID, one.SendID, in)
			}
			if err == nil {
				sum.add(in, how)
				return nil
			}
			return sum.leaveOut(ctx, tx, who, one.AuditID, err)
		})
		if err != nil {
			return model.ReportEmails{}, err
		}
	}
	return sum.ReportEmails, nil
}

// usualSend is the email that a report goes out with when nobody writes another. The error is a Refusal when the report
// cannot go to anybody.
func usualSend(ctx context.Context, q db.Queryer, who access.Person, auditID string) (in model.SaveSend, how model.Delivery, err error) {
	seen, err := audits.Sees(ctx, q, who, auditID)
	if err != nil {
		return in, how, err
	}
	if !seen {
		return in, how, audits.ErrNotFound
	}
	var status model.AuditStatus
	var siteID, checklistID string
	var archived bool
	err = q.QueryRowContext(ctx,
		`SELECT a.status, a.site_id, v.checklist_id, a.archived_at IS NOT NULL FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?`, auditID).
		Scan(&status, &siteID, &checklistID, &archived)
	if err != nil {
		return in, how, err
	}
	switch {
	case archived:
		return in, how, audits.ErrArchived
	case status == model.AuditStatusWaiting:
		return in, how, &audits.Refusal{First: "It has to be approved first."}
	case status != model.AuditStatusFinished:
		return in, how, audits.ErrOnPhone
	}
	if how, err = deliveryOf(ctx, q, who.CompanyID, checklistID); err != nil {
		return in, how, err
	}
	site, err := recipientsOf(ctx, q, who.CompanyID, siteID)
	if err != nil {
		return in, how, err
	}
	in = model.SaveSend{Recipients: validation.UsualRecipients(how, site), Subject: how.Subject, Message: how.Message}
	if len(in.Recipients) == 0 {
		return in, how, &audits.Refusal{First: "Nobody usually gets its report. Open it and choose who does."}
	}
	return in, how, check(in)
}

func recipientsOf(ctx context.Context, q db.Queryer, companyID, siteID string) ([]model.Recipient, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, email FROM site_recipients WHERE site_id = ? AND company_id = ? ORDER BY email`, siteID, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.Recipient
	for rows.Next() {
		var r model.Recipient
		if err := rows.Scan(&r.Kind, &r.Email); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// sum counts what goes out.
type sum struct {
	model.ReportEmails
	people map[string]bool
}

func newSum() *sum {
	return &sum{ReportEmails: model.ReportEmails{LeftOut: []model.LeftOut{}}, people: map[string]bool{}}
}

func (s *sum) add(in model.SaveSend, how model.Delivery) {
	s.Reports++
	if how.Combined {
		s.Emails++
	} else {
		s.Emails += len(in.Recipients)
	}
	for _, r := range in.Recipients {
		s.people[strings.ToLower(r.Email)] = true
	}
	s.People = len(s.people)
}

// leaveOut keeps why one report does not go out. An error that is about more than this one comes back.
func (s *sum) leaveOut(ctx context.Context, q db.Queryer, who access.Person, id string, err error) error {
	reason := audits.Reason(err)
	var refusal *audits.Refusal
	if errors.As(err, &refusal) {
		reason = refusal.First
	}
	if reason == "" {
		return err
	}
	name, err := audits.NameFor(ctx, q, who, id)
	s.LeftOut = append(s.LeftOut, model.LeftOut{ID: id, Name: name, Reason: reason})
	return err
}
