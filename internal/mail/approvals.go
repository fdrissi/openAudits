package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
)

// remindJob has whoever is asked about an audit that still waits told once more.
func (s *Service) remindJob(ctx context.Context, raw []byte) error {
	var p audits.RemindPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if err := s.audits.Remind(ctx, p); err != nil {
		return err
	}
	s.queue.Wake()
	return nil
}

// approvalJob sends one email about an approval: to whoever has to decide, or to the auditor about what was decided.
func (s *Service) approvalJob(ctx context.Context, raw []byte) error {
	var p audits.ApprovalMailPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	about, err := s.audits.Told(ctx, p.ID)
	if err != nil || about.AuditID == "" {
		return err
	}
	return s.sendWaiting(ctx, tried{"approval_mails", "id", p.ID, about.Email}, func() (sending, error) {
		if about.Report.ID == "" {
			return nil, nil
		}
		mail, err := aboutApproval(about)
		if err != nil {
			return nil, err
		}
		own := links{path: "/approve"}
		switch about.Kind {
		case "asked", "reminder":
			saving := context.WithoutCancel(ctx)
			own.of = []string{about.AuditID}
			own.add = func(tx *sql.Tx, auditID string) (string, error) {
				return audits.NewLink(saving, tx, auditID, about.Round, about.UserID, s.now())
			}
			// The link of the first email goes on working beside the one of the reminder.
			own.sent = func(*sql.Tx, string, string) error { return nil }
			own.drop = func(tx *sql.Tx, token string) error { return audits.DropLink(saving, tx, token) }
		default:
			mail.body.link = s.origin + "/audits/" + about.AuditID + "/report"
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, about.CompanyID, p.ID, about.Email, attempt, own, func(links map[string]string) email {
				if link := links[about.AuditID]; link != "" {
					mail.body.link = link
				}
				return mail
			})
		}, nil
	})
}

// aboutApproval writes the email about an approval, all but a link that is only for one person.
func aboutApproval(about audits.ApprovalMail) (email, error) {
	report := about.Report
	zone, err := time.LoadLocation(report.Site.TimeZone)
	if err != nil {
		zone = time.UTC
	}
	when := func(text string) (string, error) {
		at, err := db.ParseTime(text)
		return inWords(at.In(zone)), err
	}
	name := cut(oneLine(report.ChecklistName), 90) + ", " + cut(oneLine(report.Site.Name), 60)
	mail := email{at: about.At}
	facts := "\n\nChecklist: " + oneLine(report.ChecklistName) + "\nSite: " + oneLine(report.Site.Name) + "\nDate: " + dayInWords(report.Date)
	if about.Kind == "asked" || about.Kind == "reminder" {
		finished, err := when(*report.FinishedAt)
		if err != nil {
			return mail, err
		}
		start := "Approve: "
		mail.body.message = "Hello,\n" + orSomebody(report.Auditor.Name) + " finished an audit. Its report goes out only after you have approved it."
		if about.Kind == "reminder" {
			start = "Reminder, approve: "
			mail.body.message = "Hello,\nThis audit is still waiting for you. Its report goes out only after you have approved it."
		}
		mail.subject = start + name
		mail.body.message += facts + "\nAuditor: " + oneLine(report.Auditor.Name) + "\nFinished: " + finished
		mail.body.highlights = highlightsOf(report)
		mail.body.linkText = "Look at it and decide here, without signing in. The link works until somebody has decided, for 30 days at most. It is only for you, so please do not pass it on:"
		return mail, nil
	}
	a := report.Approval
	at, err := when(a.At)
	if err != nil {
		return mail, err
	}
	if about.Kind == "sent_back" {
		mail.subject = "Sent back: " + name
		mail.body.message = "Hello,\n" + orSomebody(a.ByName) + " looked at your audit and sent it back." + facts + "\nSent back: " + at + "\n\nWhat needs to change:\n" + strings.TrimSpace(lines(a.Comment))
		mail.body.after = "Everything you filled in is still there. Change what is needed, sign it again and finish it again."
		mail.body.linkText = "The audit is here, after signing in:"
		return mail, nil
	}
	mail.subject = "Approved: " + name
	mail.body.message = "Hello,\n" + orSomebody(a.ByName) + " approved your audit. There is nothing left for you to do." + facts + "\nApproved: " + at
	mail.body.linkText = "The report is here, after signing in:"
	return mail, nil
}
