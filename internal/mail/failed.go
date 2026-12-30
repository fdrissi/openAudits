package mail

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"audit/internal/model"
	"audit/internal/validation"
)

// tellFailed mails those who asked to know when a question fails: one email to each address, with every question
// that failed for it. That is done once, however often the audit is sent back.
func (s *Service) tellFailed(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport, again bool) error {
	if again {
		return nil
	}
	var addresses []string
	questions, written := map[string][]failed{}, map[string]string{}
	for _, f := range failedOf(report) {
		emails, err := toldAbout(ctx, tx, companyID, report.Site.ID, f.q.EmailOnFail)
		if err != nil {
			return err
		}
		if len(emails) == 0 && f.q.EmailOnFail != "" {
			s.log.Warn("nobody to tell that a question failed", "audit", report.ID, "question", f.q.ID)
		}
		for _, email := range emails {
			key := strings.ToLower(email)
			if written[key] == "" {
				addresses, written[key] = append(addresses, key), email
			}
			questions[key] = append(questions[key], f)
		}
	}
	for _, key := range addresses {
		in := failedMail(report, questions[key])
		in.Recipients = []model.Recipient{{Kind: model.RecipientTo, Email: written[key]}}
		// Short and without the PDF: the report is a link away.
		if err := s.add(ctx, tx, companyID, report.Auditor.ID, report.ID, uuid.Must(uuid.NewV7()).String(), in, model.Delivery{Combined: true}); err != nil {
			return err
		}
	}
	return nil
}

func failedMail(report model.AuditReport, list []failed) model.SaveSend {
	with := validation.Filling{Checklist: oneLine(report.ChecklistName), Site: oneLine(report.Site.Name), Date: report.Date}
	many, these := "1 question", "This question"
	if len(list) > 1 {
		many, these = fmt.Sprintf("%d questions", len(list)), fmt.Sprintf("These %d questions", len(list))
	}
	var message strings.Builder
	message.WriteString(validation.Fill("Hello,\n"+these+" failed in the audit [checklist] at [site] on [date].\n", with))
	for _, f := range list {
		message.WriteString("\n" + f.String())
		if comment := strings.TrimSpace(lines(f.comment)); comment != "" {
			message.WriteString("\nComment: " + comment)
		}
		message.WriteString("\n")
	}
	message.WriteString("\nYou get this because the checklist names you for " + strings.ToLower(these) + ".")
	return model.SaveSend{Subject: validation.Fill(many+" failed: [checklist], [site], [date]", with), Message: message.String()}
}

// toldAbout is who a question names. A person who left gets nothing.
func toldAbout(ctx context.Context, tx *sql.Tx, companyID, siteID, who string) ([]string, error) {
	switch who {
	case "":
		return nil, nil
	case model.SiteManager:
		return inCharge(ctx, tx, companyID, siteID)
	}
	return emailsOf(ctx, tx, `SELECT email FROM users WHERE company_id = ? AND id = ? AND disabled_at IS NULL`, companyID, who)
}

// inCharge is who a site answers to: those its reports go to, and without them its usual fixer.
func inCharge(ctx context.Context, tx *sql.Tx, companyID, siteID string) ([]string, error) {
	emails, err := emailsOf(ctx, tx, `SELECT email FROM site_recipients WHERE company_id = ? AND site_id = ? AND kind = 'to' ORDER BY email`, companyID, siteID)
	if len(emails) > 0 || err != nil {
		return emails, err
	}
	return emailsOf(ctx, tx,
		`SELECT coalesce(u.email, f.email) FROM sites s JOIN fixers f ON f.id = s.usual_fixer_id LEFT JOIN users u ON u.id = f.user_id
		 WHERE s.company_id = ? AND s.id = ? AND f.archived_at IS NULL AND u.disabled_at IS NULL`, companyID, siteID)
}

func emailsOf(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, err
		}
		list = append(list, email)
	}
	return list, errors.Join(rows.Err(), rows.Close())
}
