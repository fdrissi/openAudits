package actions

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/approvals"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

// askFor writes down who is asked to check a fix that comes in: the approver of the rule that fits now, but not for what
// they fixed themselves, and the owner when there is no rule or nobody else.
func (s *Service) askFor(ctx context.Context, tx *sql.Tx, who Who, a action) error {
	rules, err := approvals.Load(ctx, tx, who.CompanyID, model.ApprovalKindActions)
	if err != nil {
		return err
	}
	people, err := approvals.People(ctx, tx, who.CompanyID, model.MayApproveActions)
	if err != nil {
		return err
	}
	var first, own []string
	if rule, ok := approvals.Wins(rules, a.place); ok {
		first, own = []string{rule.ApproverID}, []string{who.ID, a.fixerUserID}
	}
	_, err = tx.ExecContext(ctx, `UPDATE actions SET asked_id = nullif(?, '') WHERE id = ?`, checks(people, a, first, own), a.ID)
	return err
}

// checks returns who of these people checks a fix. The owner comes first in people, and may check their own.
func checks(people []approvals.Person, a action, first, own []string) string {
	asked := approvals.Asked(people, model.MayApproveActions, a.place, first, own)
	if asked == nil {
		asked = approvals.Asked(people, model.MayApproveActions, a.place, nil, nil)
	}
	if asked == nil {
		return ""
	}
	return asked.ID
}

// AskAgain finds somebody else for the fixes that wait for a person who may not approve them any more, and has them
// told. That person does not see the ones that are done any longer because of it. It belongs to every change of what somebody may do, and of the department of a site.
func AskAgain(ctx context.Context, tx *sql.Tx, companyID string, now time.Time) error {
	s := &Service{now: func() time.Time { return now }}
	days, err := s.days(ctx, tx, companyID)
	if err != nil {
		return err
	}
	who := Who{Person: access.App(companyID)}
	who.ID = "app" // without one it would be somebody with a link
	all, err := s.read(ctx, tx, who, days, ` AND a.asked_id IS NOT NULL ORDER BY a.id`)
	if err != nil || len(all) == 0 {
		return err
	}
	people, err := approvals.People(ctx, tx, companyID, model.MayApproveActions)
	if err != nil {
		return err
	}
	for _, a := range all {
		if slices.ContainsFunc(people, func(p approvals.Person) bool { return p.ID == a.askedID && p.Can(model.MayApproveActions, a.place) }) {
			continue
		}
		asked := ""
		if a.Status == waiting {
			asked = checks(people, a, nil, []string{a.fixedBy, a.fixerUserID})
		}
		if _, err := tx.ExecContext(ctx, `UPDATE actions SET asked_id = nullif(?, '') WHERE id = ?`, asked, a.ID); err != nil {
			return err
		}
		at := slices.IndexFunc(people, func(p approvals.Person) bool { return p.ID == asked })
		if at < 0 {
			continue
		}
		var event string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM action_events WHERE action_id = ? AND what = 'fixed' ORDER BY rev DESC LIMIT 1`, a.ID).Scan(&event); err != nil {
			return err
		}
		email := people[at].Email
		if _, err := tx.ExecContext(ctx, `INSERT INTO action_mails (event_id, email, updated_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, event, email, db.Time(now)); err != nil {
			return err
		}
		if err := jobs.Add(ctx, tx, MailJob, MailJob+":"+event+":"+email, MailPayload{companyID, a.ID, event, email, PartAsked}, now); err != nil {
			return err
		}
	}
	return nil
}
