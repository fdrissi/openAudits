package mail

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
)

const (
	// undeliveredFor is how long an email that could not be sent is shown.
	undeliveredFor = 14 * 24 * time.Hour
	// maxUndelivered is how many of them are shown at a time.
	maxUndelivered = 100
)

// The table of each kind, the column of its id and the job that sends one of it. An email about an action or a reminder
// has its address in the key of its job as well.
var undelivered = map[model.EmailKind]struct {
	table, id string
	job       func(model.EmailKey) string
}{
	model.EmailSchedule: {"schedule_mails", "id", func(k model.EmailKey) string { return schedule.MailJob + ":" + k.ID }},
	model.EmailAction:   {"action_mails", "event_id", func(k model.EmailKey) string { return actions.MailJob + ":" + k.ID + ":" + k.To }},
	model.EmailReminder: {"reminder_mails", "reminder_id", func(k model.EmailKey) string { return actions.ReminderJob + ":" + k.ID + ":" + k.To }},
	model.EmailApproval: {"approval_mails", "id", func(k model.EmailKey) string { return audits.ApprovalMailJob + ":" + k.ID }},
	model.EmailMessage:  {"message_mails", "id", func(k model.EmailKey) string { return messages.MailJob + ":" + k.ID }},
	model.EmailPerson:   {"person_mails", "id", func(k model.EmailKey) string { return auth.MailJob + ":" + k.ID }},
}

// leftBehind is an email as the tables have it: what it was, about how many things, and the first of them.
type leftBehind struct {
	model.FailedEmail
	what, thing, site, day string
	count                  int
	// person is the access of the person whom a link for a password was for, who is somebody that who asks may not change
	// when it is not within their own.
	person string
}

// Undelivered returns the emails of the last two weeks that the app gave up on, as far as somebody may know what they
// were about. The ones that send a report have their own page.
func (s *Service) Undelivered(ctx context.Context, who access.Person) (model.FailedEmails, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.FailedEmails{}, err
	}
	defer tx.Rollback()
	return s.undelivered(ctx, tx, who)
}

func (s *Service) undelivered(ctx context.Context, q db.Queryer, who access.Person) (model.FailedEmails, error) {
	out := model.FailedEmails{Emails: []model.FailedEmail{}}
	if !who.May(model.MaySetUp) && !who.May(model.MayManagePeople) {
		return out, access.ErrNotAllowed
	}
	var parts []string
	var args []any
	since := db.Time(s.now().Add(-undeliveredFor))
	add := func(text string, more ...any) {
		parts = append(parts, text)
		args = append(append(args, since, who.CompanyID), more...)
	}
	if who.May(model.MaySetUp) {
		planned, plannedArgs := who.Covered(`o.site_id`, `v.checklist_id`)
		audit, auditArgs := who.Covered(`a.site_id`, `v.checklist_id`)
		add(`SELECT 'schedule', m.id, m.email, m.user_id, m.kind, count(*), c.name, i.name, o.day, m.last_error, m.updated_at, min(o.due_at), ''
			FROM schedule_mails m JOIN schedule_mail_items x ON x.mail_id = m.id JOIN occurrences o ON o.id = x.occurrence_id
			JOIN schedule_versions v ON v.id = o.version_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
			WHERE m.status = 'failed' AND m.updated_at > ? AND m.company_id = ? AND `+planned+` GROUP BY m.id`, plannedArgs...)
		add(`SELECT 'action', m.event_id, m.email, '', e.what, 1, n.text, i.name, '', m.last_error, m.updated_at, '', ''
			FROM action_mails m JOIN action_events e ON e.id = m.event_id JOIN actions n ON n.id = e.action_id JOIN audits a ON a.id = n.audit_id JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN sites i ON i.id = a.site_id
			WHERE m.status = 'failed' AND m.updated_at > ? AND e.company_id = ? AND `+audit, auditArgs...)
		add(`SELECT 'reminder', m.reminder_id, m.email, '', '', count(*), n.text, i.name, '', m.last_error, m.updated_at, min(n.id), ''
			FROM reminder_mails m JOIN reminders r ON r.id = m.reminder_id JOIN reminder_actions x ON x.reminder_id = m.reminder_id AND x.email = m.email
			JOIN actions n ON n.id = x.action_id JOIN audits a ON a.id = n.audit_id JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN sites i ON i.id = a.site_id
			WHERE m.status = 'failed' AND m.updated_at > ? AND r.company_id = ? AND `+audit+` GROUP BY m.reminder_id, m.email`, auditArgs...)
		add(`SELECT 'approval', m.id, m.email, m.user_id, m.kind, 1, c.name, i.name, '', m.last_error, m.updated_at, '', ''
			FROM approval_mails m JOIN audits a ON a.id = m.audit_id
			JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = a.site_id
			WHERE m.status = 'failed' AND m.updated_at > ? AND a.company_id = ? AND `+audit, auditArgs...)
	}
	if who.May(model.MayManagePeople) {
		seen, seenArgs := messages.Visible(who)
		add(`SELECT 'message', x.id, x.email, x.user_id, '', 1, m.title, '', '', x.last_error, x.updated_at, '', ''
			FROM message_mails x JOIN message_reminders r ON r.id = x.reminder_id JOIN messages m ON m.id = r.message_id
			WHERE x.status = 'failed' AND x.updated_at > ? AND m.company_id = ? AND `+seen, seenArgs...)
		add(`SELECT 'person', m.id, m.email, u.id, m.kind, 1, '', '', '', m.last_error, m.updated_at, '', ` + access.Column + `
			FROM person_mails m JOIN users u ON u.id = m.user_id
			WHERE m.status = 'failed' AND m.updated_at > ? AND u.company_id = ? AND u.disabled_at IS NULL
			  AND NOT EXISTS (SELECT 1 FROM person_mails WHERE user_id = m.user_id AND (created_at, id) > (m.created_at, m.id))`)
	}
	rows, err := q.QueryContext(ctx, `WITH failed (kind, id, email, user_id, what, count, thing, site, day, reason, at, first, person) AS (`+strings.Join(parts, ` UNION ALL `)+`)
		SELECT f.kind, f.id, f.email, coalesce(trim(p.first_name || ' ' || p.last_name), ''), f.what, f.count, f.thing, f.site, f.day, f.reason, f.at, f.person
		FROM failed f LEFT JOIN users p ON p.id = f.user_id ORDER BY f.at DESC, f.kind, f.id, f.email`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var all []leftBehind
	var people []access.Access
	for rows.Next() {
		var f leftBehind
		if err := rows.Scan(&f.Kind, &f.ID, &f.To, &f.Name, &f.what, &f.count, &f.thing, &f.site, &f.day, &f.Reason, &f.At, &f.person); err != nil {
			return out, err
		}
		if f.person != "" {
			has, err := access.Read(f.person)
			if err != nil {
				return out, err
			}
			people = append(people, has)
		}
		all = append(all, f)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	mine, err := access.AllWithin(ctx, q, who.Access, people)
	if err != nil {
		return out, err
	}
	for _, f := range all {
		if f.person != "" {
			within := mine[0]
			if mine = mine[1:]; !within {
				continue
			}
		}
		out.Total++
		if len(out.Emails) < maxUndelivered {
			out.Emails = append(out.Emails, f.inPlainWords())
		}
	}
	return out, nil
}

func (f leftBehind) inPlainWords() model.FailedEmail {
	out := f.FailedEmail
	out.Again = true
	about := cut(oneLine(f.thing), 90)
	if f.site != "" {
		about += ", " + oneLine(f.site)
	}
	if f.day != "" {
		about += ", " + dayInWords(f.day)
	}
	if f.count > 1 {
		about += " and " + strconv.Itoa(f.count-1) + " more"
	}
	out.About = about
	switch f.Kind {
	case model.EmailSchedule:
		out.What = map[schedule.MailKind]string{
			schedule.MailBefore: "Reminder of an audit that is due soon",
			schedule.MailHanded: "An audit was given to this person",
			schedule.MailLate:   "Reminder that an audit is late",
			schedule.MailDone:   "An audit is done",
		}[schedule.MailKind(f.what)]
	case model.EmailAction:
		out.What = "News about an action"
		switch model.ActionStep(f.what) {
		case model.ActionStepGiven, model.ActionStepFixer, model.ActionStepNewLink:
			out.What = "An action was given to this person"
		}
	case model.EmailReminder:
		out.What = "Reminder of open actions"
	case model.EmailApproval:
		out.What = map[string]string{
			"asked":     "Question to approve an audit",
			"reminder":  "Reminder to approve an audit",
			"approved":  "An audit was approved",
			"sent_back": "An audit was sent back",
		}[f.what]
	case model.EmailMessage:
		out.What = "Reminder of a message"
	case model.EmailPerson:
		out.What = "Welcome email"
		if f.what == string(model.LinkKindForgotten) {
			out.What, out.Again = "Link for a new password", false
		}
	}
	return out
}

// SendAgain tries emails again that the app gave up on, and returns the ones that are left. The same twice sends each once:
// one that waits already is not in the list any more.
func (s *Service) SendAgain(ctx context.Context, who access.Person, these []model.EmailKey) (out model.FailedEmails, err error) {
	wanted := map[model.EmailKey]bool{}
	for _, key := range these {
		wanted[key] = true
	}
	err = access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		failed, err := s.undelivered(ctx, tx, who)
		if err != nil {
			return err
		}
		for _, one := range failed.Emails {
			if !wanted[one.EmailKey] || !one.Again {
				continue
			}
			kind, now := undelivered[one.Kind], s.now()
			// The row goes first, because the job looks at it.
			if _, err := tx.ExecContext(ctx, `UPDATE `+kind.table+` SET status = 'waiting', attempts = 0, last_error = '', updated_at = ? WHERE `+kind.id+` = ? AND email = ?`,
				db.Time(now), one.ID, one.To); err != nil {
				return err
			}
			if again, err := jobs.Redo(ctx, tx, kind.job(one.EmailKey), now); err != nil {
				return err
			} else if !again {
				return errors.New("an email that failed has no job: " + one.ID)
			}
		}
		out, err = s.undelivered(ctx, tx, who)
		return err
	})
	return out, err
}
