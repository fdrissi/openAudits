package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

const (
	// WatchJob looks every minute whether somebody has to get an email about the time. There is one.
	WatchJob = "schedule-watch"
	// MailJob sends one email about planned audits. Its payload is a MailPayload.
	MailJob = "schedule-mail"
	// tooLate is how long after its moment an email still goes, for when the app was off.
	tooLate = time.Hour
	// perMail is how many audits one email names. It says how many more there are.
	perMail = 20
)

type MailPayload struct {
	CompanyID string `json:"companyId"`
	MailID    string `json:"mailId"`
	Email     string `json:"email"`
}

type MailKind string

const (
	// MailBefore goes to the people of the audits some time before they are due.
	MailBefore MailKind = "before"
	// MailHanded goes to who was given one.
	MailHanded MailKind = "handed"
	// MailLate and MailDone go to the one address that a schedule names.
	MailLate MailKind = "late"
	MailDone MailKind = "done"
)

// Watch does the job. The marks and the emails are written together, so that no email is lost or sent twice when the
// app stops, and two at once give the same.
func (s *Service) Watch(ctx context.Context, _ []byte) error {
	now := s.now()
	if err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		return errors.Join(tellBefore(ctx, tx, now), tellLate(ctx, tx, now))
	}); err != nil {
		return err
	}
	// Everything is due on a full minute.
	return jobs.Again{At: now.Truncate(time.Minute).Add(time.Minute)}
}

// told is an email that one address gets about some of the planned audits.
type told struct {
	companyID, email, userID string
	audits                   []string
}

// tellBefore queues one email for each person with all their audits whose time for it has come. One that was planned only
// after that time gets none.
func tellBefore(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT o.id, o.company_id, u.email, u.id
		 FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
		 JOIN users u ON u.id IN (SELECT o.assigned_to WHERE o.assigned_to IS NOT NULL UNION ALL SELECT user_id FROM schedule_people WHERE version_id = o.version_id AND o.assigned_to IS NULL)
		 WHERE o.warned_at IS NULL AND o.warn_at BETWEEN ? AND ? AND o.warn_at >= o.state_at AND o.state = 'planned' AND o.due_at > ?
		   AND c.archived_at IS NULL AND i.archived_at IS NULL AND u.disabled_at IS NULL AND u.email <> '' AND `+access.Has(model.MayDoAudits, `u`)+`
		 ORDER BY u.id, o.id`, db.Time(now.Add(-tooLate)), db.Time(now), db.Time(now))
	return tell(ctx, tx, MailBefore, `warned_at`, now, rows, err)
}

// tellLate queues one email for each address that wants to know what is late, about all that has just become so.
func tellLate(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT o.id, o.company_id, v.notify, ''
		 FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
		 WHERE o.state IN ('planned', 'started') AND o.due_at >= ? AND o.due_at < ? AND o.late_told_at IS NULL AND v.notify <> ''
		   AND (o.state = 'started' OR o.state_at <= o.due_at AND c.archived_at IS NULL AND i.archived_at IS NULL)
		 ORDER BY fold(v.notify), o.id`, db.Time(now.Add(-tooLate)), db.Time(now))
	return tell(ctx, tx, MailLate, `late_told_at`, now, rows, err)
}

// tellDone queues the email that one was done, once.
func (s *Service) tellDone(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT o.id, o.company_id, v.notify, '' FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id
		 WHERE o.id = ? AND o.state = 'done' AND o.done_told_at IS NULL AND v.notify <> ''`, id)
	return tell(ctx, tx, MailDone, `done_told_at`, s.now(), rows, err)
}

// tellHanded queues the email to who was just given one. Whoever was given it before does not need theirs any more.
func (s *Service) tellHanded(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE schedule_mails SET status = 'dropped' WHERE kind = 'handed' AND status = 'waiting' AND id IN (SELECT mail_id FROM schedule_mail_items WHERE occurrence_id = ?)`, id); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT o.id, o.company_id, u.email, u.id FROM occurrences o JOIN users u ON u.id = o.assigned_to WHERE o.id = ? AND u.email <> ''`, id)
	return tell(ctx, tx, MailHanded, ``, s.now(), rows, err)
}

// tell queues one email for each address in rows of an audit, its company, an address and a person, which come by
// address. It marks the audits in a column, so that this is done once.
func tell(ctx context.Context, tx *sql.Tx, kind MailKind, mark string, now time.Time, rows *sql.Rows, err error) error {
	var all []told
	found, err := scanAll(rows, err, func(rows *sql.Rows, t *told) error {
		var id string
		err := rows.Scan(&id, &t.companyID, &t.email, &t.userID)
		t.audits = []string{id}
		return err
	})
	if err != nil {
		return err
	}
	for _, one := range found {
		if n := len(all); n > 0 && all[n-1].companyID == one.companyID && all[n-1].userID == one.userID && strings.EqualFold(all[n-1].email, one.email) {
			all[n-1].audits = append(all[n-1].audits, one.audits...)
			continue
		}
		all = append(all, one)
	}
	at := db.Time(now)
	for _, t := range all {
		list, err := json.Marshal(t.audits)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7()).String()
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_mails (id, company_id, kind, email, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, nullif(?, ''), ?, ?)`,
			id, t.companyID, kind, t.email, t.userID, at, at); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_mail_items (mail_id, occurrence_id) SELECT ?, value FROM json_each(?)`, id, string(list)); err != nil {
			return err
		}
		if mark != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET `+mark+` = ? WHERE id IN (SELECT value FROM json_each(?))`, at, string(list)); err != nil {
				return err
			}
		}
		if err := jobs.Add(ctx, tx, MailJob, MailJob+":"+id, MailPayload{t.companyID, id, t.email}, now); err != nil {
			return err
		}
	}
	return nil
}

// Mail is what one email says.
type Mail struct {
	Kind    MailKind
	Company string
	At      time.Time
	Audits  []MailAudit
	// More is how many there are besides these.
	More int
	// SignsIn says that who gets it has a login, and SetsUp that they set up where all of these audits are.
	SignsIn, SetsUp bool
}

type MailAudit struct {
	model.Occurrence
	// These are on the clocks of the site. It was finished on the phone, and arrived here after that.
	Opens, Due, Finished, Arrived time.Time
	// Elsewhere says that those clocks differ from the ones of who gets the email.
	Elsewhere bool
	// GivenBy is who gave it to somebody.
	GivenBy string
	// SetsUp says that who gets the email sets up there. AuditID is empty when they may not read the report.
	SetsUp bool
	// Late says that it was not done in time, and ToldLate that an email about that went out.
	Late, ToldLate bool
}

// Told returns what of an email is still true: without audits when there is nothing left to tell.
func (s *Service) Told(ctx context.Context, p MailPayload) (Mail, error) {
	var out Mail
	var userID, has, zone, at string
	to := access.Person{CompanyID: p.CompanyID}
	var gone bool
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT m.kind, c.name, m.created_at, coalesce(m.user_id, ''), u.id IS NOT NULL, coalesce(u.id, ''), iif(u.id IS NULL, '{}', `+access.Column+`), u.disabled_at IS NOT NULL OR u.id IS NULL AND m.user_id IS NOT NULL,
		   coalesce(u.time_zone, (SELECT time_zone FROM users WHERE company_id = m.company_id AND is_owner = 1 ORDER BY created_at, id LIMIT 1), '')
		 FROM schedule_mails m JOIN companies c ON c.id = m.company_id
		 LEFT JOIN users u ON u.email = lower(m.email) AND u.company_id = m.company_id AND u.id = coalesce(m.user_id, u.id)
		 WHERE m.id = ? AND m.company_id = ?`, p.MailID, p.CompanyID).Scan(&out.Kind, &out.Company, &at, &userID, &out.SignsIn, &to.ID, &has, &gone, &zone)
	if err != nil {
		return out, err
	}
	if out.At, err = db.ParseTime(at); err != nil || gone {
		return out, err
	}
	if to.Access, err = access.Read(has); err != nil {
		return out, err
	}
	now := db.Time(s.now())
	var where string
	var args []any
	const usable = `c.archived_at IS NULL AND i.archived_at IS NULL`
	switch out.Kind {
	case MailBefore:
		where, args = `o.state = 'planned' AND o.due_at > ? AND `+usable+` AND `+theirs, []any{now, userID, userID}
	case MailHanded:
		where, args = `o.state = 'planned' AND (o.due_at >= ? OR NOT v.locks) AND `+usable+` AND o.assigned_to = ?`, []any{now, userID}
	case MailLate:
		where, args = `(o.state = 'started' OR o.state = 'planned' AND `+usable+`) AND o.due_at < ?`, []any{now}
	default:
		where = `o.state = 'done' AND a.id IS NOT NULL`
	}
	covered, places := sets(to)
	sees, reader := openTo(to)
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT `+columns+`, i.time_zone, `+covered+`, a.id IS NOT NULL AND `+sees+`, coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = o.assigned_by), ''), coalesce(a.first_finished_at, ''), coalesce(min(a.updated_at, o.state_at), ''), 
		   EXISTS (SELECT 1 FROM schedule_mails l JOIN schedule_mail_items n ON n.mail_id = l.id WHERE n.occurrence_id = o.id AND l.kind = 'late' AND l.status = 'sent')`+tables+`
		 JOIN schedule_mail_items x ON x.occurrence_id = o.id WHERE x.mail_id = ? AND `+where+` ORDER BY o.due_at, i.name_key, o.id`, slices.Concat(places, reader, []any{p.MailID}, args)...)
	out.SetsUp = true
	out.Audits, err = scanAll(rows, err, func(rows *sql.Rows, a *MailAudit) error {
		var there, finished, arrived string
		var readable bool
		if err := into(rows, &a.Occurrence, &there, &a.SetsUp, &readable, &a.GivenBy, &finished, &arrived, &a.ToldLate); err != nil {
			return err
		}
		out.SetsUp = out.SetsUp && a.SetsUp
		if !readable {
			a.AuditID = ""
		}
		site := zoneOf(there)
		read := func(at string, into *time.Time) error {
			t, err := db.ParseTime(at)
			*into = t.In(site)
			return err
		}
		if err := errors.Join(read(a.OpensAt, &a.Opens), read(a.DueAt, &a.Due)); err != nil {
			return err
		}
		_, here := a.Due.In(zoneOf(zone)).Zone()
		_, atSite := a.Due.Zone()
		a.Elsewhere = here != atSite
		if out.Kind != MailDone {
			return nil
		}
		err := errors.Join(read(finished, &a.Finished), read(arrived, &a.Arrived))
		a.Late = a.Finished.After(a.Due)
		return err
	})
	if len(out.Audits) > perMail {
		out.More = len(out.Audits) - perMail
		out.Audits = slices.Clip(out.Audits[:perMail])
	}
	return out, err
}
