// Package mail sends reports, what happens to actions and what the schedule has to tell. Without a mail server every email is a file on disk, and none leaves this computer.
package mail

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/schedule"
	"audit/internal/validation"
	"audit/internal/vault"
)

// Job is the kind of job that mails a report.
const Job = "mail"

// longest is how long one report may take, with an email to each of 50 people on a slow line.
const longest = time.Hour

// largestPDF is the most that is attached. Many mail servers refuse an email that is larger than this in all.
const largestPDF = 20_000_000

// waits is how long to wait after each try that failed: six tries over about a day.
var waits = []time.Duration{time.Minute, 10 * time.Minute, time.Hour, 5 * time.Hour, 18 * time.Hour}

// ErrNotFinished is for a report of an audit that still changes.
var ErrNotFinished = errors.New("the audit is not finished")

// PDFs is where the PDF of a report comes from, with every photo in it.
type PDFs interface {
	Whole(ctx context.Context, companyID, auditID string) (*os.File, string, error)
}

type Service struct {
	db       *db.DB
	audits   *audits.Service
	actions  *actions.Service
	planned  *schedule.Service
	messages *messages.Service
	pdfs     PDFs
	log      *slog.Logger
	now      func() time.Time
	queue    *jobs.Queue
	vault    vault.Vault
	origin   string
	helo     string
	dir      string
	roots    *x509.CertPool
}

type Options struct {
	DB      *db.DB
	Audits  *audits.Service
	Actions *actions.Service
	Planned *schedule.Service
	// Messages are those that people get in the app. Only the reminders of them are emails.
	Messages *messages.Service
	PDFs     PDFs
	Queue    *jobs.Queue
	Log      *slog.Logger
	Now      func() time.Time
	// Secret is APP_SECRET. Saved passwords are encrypted with a key that comes from it.
	Secret string
	// Origin is the address people open the app at, for the link in an email.
	Origin string
	// Dir is where emails are kept while there is no mail server.
	Dir string
	// Roots says who may sign the certificate of a mail server. Nil means those this computer trusts.
	Roots *x509.CertPool
}

// New also puts the sending in the queue's hands.
func New(o Options) (*Service, error) {
	v, err := vault.New(o.Secret)
	if err != nil {
		return nil, err
	}
	origin, err := url.Parse(o.Origin)
	if err != nil {
		return nil, err
	}
	s := &Service{
		db: o.DB, audits: o.Audits, actions: o.Actions, planned: o.Planned, messages: o.Messages, pdfs: o.PDFs, queue: o.Queue, log: o.Log, now: o.Now, vault: v,
		origin: o.Origin, helo: origin.Hostname(), dir: o.Dir, roots: o.Roots,
	}
	// The address of the app says who is calling, and not the name of this computer.
	if ip := net.ParseIP(s.helo); ip != nil && ip.To4() != nil {
		s.helo = "[" + s.helo + "]"
	} else if ip != nil {
		s.helo = "[IPv6:" + s.helo + "]"
	}
	o.Queue.HandleFor(Job, longest, s.job)
	o.Queue.HandleFor(actions.MailJob, longestOne, s.actionJob)
	o.Queue.HandleFor(actions.ReminderJob, longestOne, s.reminderJob)
	o.Queue.HandleFor(schedule.MailJob, longestOne, s.scheduleJob)
	o.Queue.HandleFor(messages.MailJob, longestOne, s.messageJob)
	o.Queue.HandleFor(auth.MailJob, longestOne, s.personJob)
	o.Queue.HandleFor(audits.ApprovalMailJob, longestOne, s.approvalJob)
	o.Queue.HandleFor(audits.RemindJob, longestOne, s.remindJob)
	o.Audits.OnFinish(s.tellFailed)
	o.Audits.OnRelease(s.release)
	o.Audits.OnArchive(s.pause)
	return s, nil
}

func jobKey(sendID string) string { return "mail:" + sendID }

type payload struct {
	SendID string `json:"sendId"`
}

// Save takes a report to be mailed. The same id again changes nothing: it is one email. While the audit has to be
// approved it is only written down, and release has it sent.
func (s *Service) Save(ctx context.Context, who access.Person, auditID, id string, in model.SaveSend) (model.Send, error) {
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		return s.save(ctx, tx, who, auditID, id, in)
	})
	if err != nil {
		return model.Send{}, err
	}
	list, err := s.list(ctx, `s.id = ?`, id)
	if err != nil {
		return model.Send{}, err
	}
	return list[0], nil
}

func (s *Service) save(ctx context.Context, tx *sql.Tx, who access.Person, auditID, id string, in model.SaveSend) error {
	seen, err := audits.Sees(ctx, tx, who, auditID)
	if err != nil {
		return err
	}
	if !seen {
		return audits.ErrNotFound
	}
	report, err := audits.ReportOf(ctx, tx, who.CompanyID, auditID)
	if err != nil {
		return err
	}
	if report.Status == model.AuditStatusInProgress {
		return ErrNotFinished
	}
	if !audits.ValidID(id) {
		return audits.ErrNotFound
	}
	in.Subject, in.Message = strings.TrimSpace(oneLine(in.Subject)), lines(in.Message)
	if err := check(in); err != nil {
		return err
	}
	var company, audit string
	err = tx.QueryRowContext(ctx, `SELECT company_id, audit_id FROM sends WHERE id = ?`, id).Scan(&company, &audit)
	if err == nil && (company != who.CompanyID || audit != auditID) {
		return audits.ErrNotFound
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if report.Archived != nil {
		return audits.ErrArchived
	}
	var checklistID string
	err = tx.QueryRowContext(ctx,
		`SELECT v.checklist_id FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?`, auditID).Scan(&checklistID)
	if err != nil {
		return err
	}
	how, err := deliveryOf(ctx, tx, who.CompanyID, checklistID)
	if err != nil {
		return err
	}
	if report.Status != model.AuditStatusFinished {
		return s.write(ctx, tx, who.CompanyID, who.ID, auditID, id, in, how, true)
	}
	in.Subject, in.Message = filled(report, in.Subject, in.Message)
	return s.add(ctx, tx, who.CompanyID, who.ID, auditID, id, in, how)
}

// filled puts the values of a report in the place of the words in square brackets.
func filled(report model.AuditReport, subject, message string) (string, string) {
	with := validation.Filling{
		Checklist: report.ChecklistName, Site: report.Site.Name, Date: report.Date, Score: report.Outcome.Score, Person: report.Auditor.Name,
	}
	return oneLine(validation.Fill(subject, with)), validation.Fill(message, with)
}

// release has the emails sent that waited until an audit was approved. Somebody who was chosen again after the audit
// was sent back gets only the newest one.
func (s *Service) release(ctx context.Context, tx *sql.Tx, _ string, report model.AuditReport) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM send_recipients AS r WHERE send_id IN (SELECT id FROM sends WHERE audit_id = ?1 AND held = 1) AND EXISTS (
		   SELECT 1 FROM sends s JOIN send_recipients n ON n.send_id = s.id JOIN sends o ON o.id = r.send_id
		   WHERE s.audit_id = ?1 AND s.held = 1 AND lower(n.email) = lower(r.email) AND (s.created_at, s.id) > (o.created_at, o.id))`, report.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sends WHERE audit_id = ? AND held = 1 AND id NOT IN (SELECT send_id FROM send_recipients)`, report.ID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, subject, message FROM sends WHERE audit_id = ? AND held = 1 ORDER BY created_at, id`, report.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []outgoing
	for rows.Next() {
		var send outgoing
		if err := rows.Scan(&send.id, &send.subject, &send.message); err != nil {
			return err
		}
		all = append(all, send)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	now := s.now()
	for _, send := range all {
		subject, message := filled(report, send.subject, send.message)
		if _, err := tx.ExecContext(ctx, `UPDATE sends SET held = 0, subject = ?, message = ?, created_at = ? WHERE id = ?`, subject, message, db.Time(now), send.id); err != nil {
			return err
		}
		if err := jobs.Add(ctx, tx, Job, jobKey(send.id), payload{SendID: send.id}, now); err != nil {
			return err
		}
	}
	return nil
}

// pause holds the emails with a report that goes to the archive, and has them sent when it is back. Those of one that has to
// be approved are held anyway.
func (s *Service) pause(ctx context.Context, tx *sql.Tx, _, auditID string, status model.AuditStatus, archived bool) error {
	if status != model.AuditStatusFinished {
		return nil
	}
	var list string
	if err := tx.QueryRowContext(ctx, `SELECT json_group_array(id) FROM sends WHERE audit_id = ? AND status = 'waiting' AND held = ?`, auditID, !archived).Scan(&list); err != nil {
		return err
	}
	var ids []string
	if err := json.Unmarshal([]byte(list), &ids); err != nil {
		return err
	}
	for _, id := range ids {
		if archived {
			if _, err := jobs.Cancel(ctx, tx, jobKey(id)); err != nil {
				return err
			}
		} else if err := jobs.Add(ctx, tx, Job, jobKey(id), payload{SendID: id}, s.now()); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE sends SET held = ? WHERE audit_id = ?`, archived, auditID)
	return err
}

// Held returns how many people get the report of an audit once it is approved.
func (s *Service) Held(ctx context.Context, companyID, auditID string) (int, error) {
	var n int
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT count(DISTINCT lower(r.email)) FROM sends s JOIN send_recipients r ON r.send_id = s.id WHERE s.audit_id = ? AND s.company_id = ? AND s.held = 1 AND s.status = 'waiting'`, auditID, companyID).Scan(&n)
	return n, err
}

// add puts an email in the list of what was sent, and has it sent.
func (s *Service) add(ctx context.Context, tx *sql.Tx, companyID, userID, auditID, id string, in model.SaveSend, how model.Delivery) error {
	if err := s.write(ctx, tx, companyID, userID, auditID, id, in, how, false); err != nil {
		return err
	}
	return jobs.Add(ctx, tx, Job, jobKey(id), payload{SendID: id}, s.now())
}

func (s *Service) write(ctx context.Context, tx *sql.Tx, companyID, userID, auditID, id string, in model.SaveSend, how model.Delivery, held bool) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO sends (id, company_id, audit_id, created_by, subject, message, attach_pdf, highlights, combined, held, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, companyID, auditID, userID, in.Subject, in.Message, how.AttachPDF, how.Highlights, how.Combined, held, db.Time(s.now()))
	if err != nil {
		return err
	}
	for i, r := range in.Recipients {
		_, err := tx.ExecContext(ctx, `INSERT INTO send_recipients (send_id, email, kind, place) VALUES (?, ?, ?, ?)`, id, r.Email, r.Kind, i)
		if err != nil {
			return err
		}
	}
	return nil
}

func check(in model.SaveSend) error {
	fields := validation.SendProblems(in)
	for _, r := range in.Recipients {
		if !validKind(r.Kind) {
			fields["recipients"] = "Choose who gets it."
		}
	}
	for _, field := range []string{"recipients", "subject", "message"} {
		if fields[field] != "" {
			return &audits.Refusal{First: fields[field], Fields: fields}
		}
	}
	return nil
}

func validKind(kind model.RecipientKind) bool {
	return kind == model.RecipientTo || kind == model.RecipientCc || kind == model.RecipientBcc
}

// List returns the last sends of an audit, newest first.
func (s *Service) List(ctx context.Context, who access.Person, auditID string) (model.SendList, error) {
	seen, err := audits.Sees(ctx, s.db.Read, who, auditID)
	if err != nil {
		return model.SendList{}, err
	}
	if !seen {
		return model.SendList{}, audits.ErrNotFound
	}
	sends, err := s.list(ctx, `s.audit_id = ?`, auditID)
	return model.SendList{Sends: sends}, err
}

func (s *Service) list(ctx context.Context, which, id string) ([]model.Send, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`WITH s AS (SELECT * FROM sends s WHERE `+which+` ORDER BY created_at DESC, id DESC LIMIT 50)
		 SELECT s.id, s.audit_id, trim(u.first_name || ' ' || u.last_name), s.subject, s.message, s.status, s.held, s.last_error, s.created_at, s.sent_at,
		        CASE WHEN s.status = 'waiting' AND s.last_error <> '' THEN j.run_at END, r.kind, r.email, r.status, r.last_error, r.handed_at IS NOT NULL
		 FROM s JOIN users u ON u.id = s.created_by JOIN send_recipients r ON r.send_id = s.id LEFT JOIN jobs j ON j.key = 'mail:' || s.id
		 ORDER BY s.created_at DESC, s.id DESC, r.place`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sends := []model.Send{}
	for rows.Next() {
		var send model.Send
		var r model.SendRecipient
		var handed bool
		err := rows.Scan(&send.ID, &send.AuditID, &send.By, &send.Subject, &send.Message, &send.Status, &send.Held, &send.Reason, &send.CreatedAt, &send.SentAt,
			&send.NextAt, &r.Kind, &r.Email, &r.Status, &r.Reason, &handed)
		if err != nil {
			return nil, err
		}
		if handed && r.Reason != "" {
			r.Reason += " It may have arrived all the same."
		}
		if len(sends) == 0 || sends[len(sends)-1].ID != send.ID {
			sends = append(sends, send)
		}
		last := &sends[len(sends)-1]
		last.Recipients = append(last.Recipients, r)
	}
	return sends, rows.Err()
}

// outgoing is a send that has not reached everybody yet.
type outgoing struct {
	id, companyID, auditID          string
	subject, message                string
	attachPDF, highlights, combined bool
	held                            bool
	attempts                        int
	created                         time.Time
	to, cc                          []string
	waiting                         []waiting
}

type waiting struct {
	email string
	kind  model.RecipientKind
	// maybe means that an earlier try handed it over and got no answer.
	maybe bool
}

func (s *Service) job(ctx context.Context, raw []byte) error {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	send, err := s.load(ctx, p.SendID)
	if err != nil {
		return err
	}
	// What came of a try is written down also when the app is stopping.
	saving := context.WithoutCancel(ctx)
	if len(send.waiting) == 0 {
		return s.settle(saving, send)
	}
	if send.held {
		return nil // its report went to the archive at this moment
	}
	if send.attempts > len(waits) {
		return s.giveUp(saving, send) // the app was stopped in the last try
	}
	report, err := s.audits.Report(ctx, access.App(send.companyID), send.auditID)
	if err != nil {
		return err
	}
	mail := email{subject: send.subject, at: send.created, body: body{message: send.message}}
	if send.highlights {
		mail.body.highlights = highlightsOf(report)
	}
	if send.attachPDF {
		file, name, err := s.pdfs.Whole(ctx, send.companyID, send.auditID)
		switch {
		case errors.Is(err, pdf.ErrGaps):
			return s.gaps(ctx, send)
		case errors.Is(err, pdf.ErrFailed), errors.Is(err, pdf.ErrNoChrome):
			s.log.Error("mail", "send", send.id, "error", err)
			problem := &Problem{Reason: "The PDF of this report could not be made, so nothing was sent.", Final: true}
			return errors.Join(s.note(saving, send, send.waiting, everyone(send.waiting, problem), model.SendFailed), s.settle(saving, send))
		case err != nil:
			return err
		}
		defer file.Close()
		about, err := file.Stat()
		if err != nil {
			return err
		}
		mail.pdf, mail.pdfName = file, name
		if about.Size() > largestPDF {
			mail.pdf, mail.body.linkText = nil, "The PDF is too large for an email. The report is here, after signing in:"
		}
	} else {
		mail.body.linkText = "The report is here, after signing in:"
	}
	if mail.pdf == nil {
		mail.body.link = s.origin + "/audits/" + send.auditID + "/report"
	}
	if err := s.try(ctx, send, mail); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.after(ctx, send.id)
}

// gaps counts as a try of which nobody got anything: an email cannot be taken back, so none goes without all photos.
func (s *Service) gaps(ctx context.Context, send outgoing) error {
	saving := context.WithoutCancel(ctx)
	if err := s.count(saving, send.id); err != nil {
		return err
	}
	problem := &Problem{Reason: "A photo could not be read from the photo storage, so nothing was sent yet."}
	if send.attempts+1 > len(waits) {
		problem.Reason = "A photo could not be read from the photo storage, so nothing was sent."
	}
	s.log.Warn("mail", "send", send.id, "error", pdf.ErrGaps)
	if err := s.note(saving, send, send.waiting, everyone(send.waiting, problem), ""); err != nil {
		return err
	}
	return s.after(saving, send.id)
}

// count writes down that a try begins.
func (s *Service) count(ctx context.Context, id string) error {
	_, err := s.db.Write.ExecContext(ctx, `UPDATE sends SET attempts = attempts + 1, last_error = '' WHERE id = ?`, id)
	return err
}

// try goes once through everybody who does not have the email yet.
func (s *Service) try(ctx context.Context, send outgoing, mail email) error {
	saving := context.WithoutCancel(ctx)
	if err := s.count(saving, send.id); err != nil {
		return err
	}
	to, err := s.server(ctx, send.companyID)
	if errors.Is(err, vault.ErrLost) {
		problem := &Problem{Reason: "The saved password of the mail server cannot be read. Enter the password again under Connections."}
		s.log.Error("mail", "send", send.id, "error", err)
		return s.note(saving, send, send.waiting, everyone(send.waiting, problem), "")
	}
	if err != nil {
		return err
	}
	var open *line
	if to != nil {
		mail.from = to.MailServer
		var problem *Problem
		if open, problem = s.dial(ctx, *to); problem != nil {
			return s.note(saving, send, send.waiting, everyone(send.waiting, problem), "")
		}
		defer open.close()
	} else if mail.from, err = s.nobody(ctx, send.companyID); err != nil {
		return err
	}

	groups := [][]waiting{send.waiting}
	if !send.combined {
		groups = nil
		for _, w := range send.waiting {
			groups = append(groups, []waiting{w})
		}
	}
	for i, group := range groups {
		if ctx.Err() != nil {
			return nil // the app is stopping: the rest goes after the next start
		}
		one := mail
		one.to, one.cc, one.id = send.to, send.cc, messageID(send.id, "", mail.from.FromAddress)
		if !send.combined {
			one.to, one.cc, one.id = []string{group[0].email}, nil, messageID(send.id, group[0].email, mail.from.FromAddress)
			if group[0].kind == model.RecipientBcc {
				one.to = nil
			}
		}
		if one.pdf != nil {
			if _, err := one.pdf.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
		content, err := one.write()
		if err != nil {
			return err
		}
		if open == nil {
			var problems map[string]*Problem
			if err := keep(s.dir, one.id, content); err != nil {
				s.log.Error("mail", "send", send.id, "error", err)
				problems = everyone(group, &Problem{Reason: "The email could not be saved as a file on the server."})
			}
			if err := s.note(saving, send, group, problems, model.SendSaved); err != nil {
				return err
			}
			continue
		}
		if err := s.handing(saving, send.id, group); err != nil {
			return err
		}
		problems, usable := open.send(mail.from.FromAddress, emails(group), content, append(sayings(one.body.text()), sayings(one.subject)...))
		if err := s.note(saving, send, group, problems, model.SendSent); err != nil {
			return err
		}
		if !usable {
			broken := &Problem{Reason: "The connection to the mail server broke."}
			for _, rest := range groups[i+1:] {
				if err := s.note(saving, send, rest, everyone(rest, broken), ""); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return nil
}

// after decides what comes next: nothing, another try later, or giving up.
func (s *Service) after(ctx context.Context, id string) error {
	send, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case len(send.waiting) == 0:
		return s.settle(ctx, send)
	case send.attempts > len(waits):
		return s.giveUp(ctx, send)
	}
	return jobs.Again{At: s.now().Add(waits[send.attempts-1])}
}

func (s *Service) load(ctx context.Context, id string) (outgoing, error) {
	send := outgoing{id: id}
	var created string
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT company_id, audit_id, subject, message, attach_pdf, highlights, combined, held, attempts, created_at FROM sends WHERE id = ?`, id).
		Scan(&send.companyID, &send.auditID, &send.subject, &send.message, &send.attachPDF, &send.highlights, &send.combined, &send.held, &send.attempts, &created)
	if err != nil {
		return send, err
	}
	if send.created, err = db.ParseTime(created); err != nil {
		return send, err
	}
	rows, err := s.db.Read.QueryContext(ctx, `SELECT email, kind, status, handed_at IS NOT NULL FROM send_recipients WHERE send_id = ? ORDER BY place`, id)
	if err != nil {
		return send, err
	}
	defer rows.Close()
	for rows.Next() {
		var w waiting
		var status model.SendStatus
		if err := rows.Scan(&w.email, &w.kind, &status, &w.maybe); err != nil {
			return send, err
		}
		switch w.kind {
		case model.RecipientTo:
			send.to = append(send.to, w.email)
		case model.RecipientCc:
			send.cc = append(send.cc, w.email)
		}
		if status == model.SendWaiting {
			send.waiting = append(send.waiting, w)
		}
	}
	return send, rows.Err()
}

// handing writes down that these are being tried, before the mail server gets anything.
func (s *Service) handing(ctx context.Context, sendID string, group []waiting) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, w := range group {
			_, err := tx.ExecContext(ctx, `UPDATE send_recipients SET handed_at = coalesce(handed_at, ?) WHERE send_id = ? AND email = ?`,
				db.Time(s.now()), sendID, w.email)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// note writes down what came of a try, at once. Those without a problem got it, as status says. For one that is
// now a file, it stays known that an earlier try may have arrived.
func (s *Service) note(ctx context.Context, send outgoing, group []waiting, problems map[string]*Problem, status model.SendStatus) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, w := range group {
			problem := problems[w.email]
			if problem == nil {
				maybe := w.maybe && status == model.SendSaved
				_, err := tx.ExecContext(ctx,
					`UPDATE send_recipients SET status = ?, last_error = CASE WHEN ? THEN last_error ELSE '' END, handed_at = CASE WHEN ? THEN handed_at END
					 WHERE send_id = ? AND email = ?`,
					status, maybe, maybe, send.id, w.email)
				if err == nil {
					_, err = tx.ExecContext(ctx, `UPDATE sends SET sent_at = ? WHERE id = ?`, db.Time(s.now()), send.id)
				}
				if err != nil {
					return err
				}
				continue
			}
			next := model.SendWaiting
			if problem.Final {
				next = model.SendFailed
			}
			_, err := tx.ExecContext(ctx,
				`UPDATE send_recipients SET status = ?, last_error = ?, handed_at = CASE WHEN ? THEN handed_at END WHERE send_id = ? AND email = ?`,
				next, problem.Reason, w.maybe || problem.Maybe, send.id, w.email)
			if err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE sends SET last_error = ? WHERE id = ?`, problem.Reason, send.id)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// settle gives a send that nobody waits for any more its last status.
func (s *Service) settle(ctx context.Context, send outgoing) error {
	_, err := s.db.Write.ExecContext(ctx,
		`UPDATE sends SET status = (SELECT CASE WHEN total(status = 'failed') > 0 THEN 'failed' WHEN total(status = 'saved') > 0 THEN 'saved' ELSE 'sent' END
		                            FROM send_recipients WHERE send_id = sends.id) WHERE id = ?`, send.id)
	if err == nil {
		s.log.Info("mail done", "send", send.id, "attempts", send.attempts)
	}
	return err
}

func (s *Service) giveUp(ctx context.Context, send outgoing) error {
	_, err := s.db.Write.ExecContext(ctx,
		`UPDATE send_recipients SET status = 'failed', last_error = CASE WHEN last_error = '' THEN 'The app was stopped while it was sending.' ELSE last_error END
		 WHERE send_id = ? AND status = 'waiting'`, send.id)
	if err != nil {
		return err
	}
	return s.settle(ctx, send)
}

func everyone(group []waiting, problem *Problem) map[string]*Problem {
	problems := map[string]*Problem{}
	for _, w := range group {
		problems[w.email] = problem
	}
	return problems
}

func emails(group []waiting) []string {
	list := make([]string, len(group))
	for i, w := range group {
		list[i] = w.email
	}
	return list
}

// sayings lists the lines of an email that are long enough to be known again in the answer of a mail server.
func sayings(text string) []string {
	var list []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); utf8.RuneCountInString(l) >= 4 {
			list = append(list, l)
		}
	}
	return list
}
