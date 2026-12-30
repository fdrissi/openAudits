package messages

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

// MailJob is the kind of the job that sends one person the email of a reminder. Its payload is a MailPayload.
const MailJob = "message-mail"

type MailPayload struct {
	CompanyID string `json:"companyId"`
	MailID    string `json:"mailId"`
	Email     string `json:"email"`
}

// waiting says whether somebody still has to do something about a message that shows at present.
func (m message) waiting(p getter) bool {
	if p.Left || p.shows == "" {
		return false
	}
	if m.MustConfirm {
		return p.ConfirmedAt == nil
	}
	return p.ReadAt == nil
}

// waitingFor are the people who have not confirmed a message today, or not read it when nobody has to confirm it.
func (s *Service) waitingFor(ctx context.Context, q db.Queryer, m message) ([]getter, error) {
	var out []getter
	// In two time zones it can be two days of a daily one.
	asked := map[string]bool{}
	for _, day := range []string{m.countedOn(firstClock, s.now()), m.countedOn(lastClock, s.now()), m.countedOn(time.UTC, s.now())} {
		if asked[day] {
			continue
		}
		asked[day] = true
		people, err := s.getters(ctx, q, m, day)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			if p.shows == day && m.waiting(p) {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// reminder says who a reminder would go to now. There is one a day, on the clocks of whoever wrote the message.
func (s *Service) reminder(ctx context.Context, q db.Queryer, m message) (model.MessageReminder, error) {
	out := model.MessageReminder{People: []model.NameChoice{}}
	people, err := s.waitingFor(ctx, q, m)
	if err != nil {
		return out, err
	}
	for _, p := range people {
		out.People = append(out.People, p.NameChoice)
	}
	var last string
	err = q.QueryRowContext(ctx, `SELECT at FROM message_reminders WHERE message_id = ? ORDER BY at DESC LIMIT 1`, m.id).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	at, err := db.ParseTime(last)
	zone := zoneOf(m.authorZone)
	out.LastAt, out.Today = &last, at.In(zone).Format(time.DateOnly) == s.now().In(zone).Format(time.DateOnly)
	return out, err
}

// Remind sends an email to those of these people who still have not confirmed a message. The same id twice is one reminder.
func (s *Service) Remind(ctx context.Context, who access.Person, id, reminderID string, in model.RemindOf) (model.MessageDetail, error) {
	var out model.MessageDetail
	err := access.Tx(ctx, s.db, who, writing, func(tx *sql.Tx, who access.Person) error {
		m, err := one(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !audits.ValidID(reminderID) {
			return audits.ErrNotFound
		}
		var by, about string
		err = tx.QueryRowContext(ctx, `SELECT user_id, message_id FROM message_reminders WHERE id = ?`, reminderID).Scan(&by, &about)
		if err == nil && (by != who.ID || about != id) {
			return audits.ErrNotFound
		}
		if errors.Is(err, sql.ErrNoRows) {
			err = s.writeReminder(ctx, tx, who, m, reminderID, in.People)
		}
		if err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, who, m, "")
		return err
	})
	return out, err
}

func (s *Service) writeReminder(ctx context.Context, tx *sql.Tx, who access.Person, m message, id string, only []string) error {
	refuse := func(why string) error {
		r := &audits.Refusal{}
		r.Add("people", why)
		return r
	}
	switch {
	case m.publishedAt == "":
		return ErrDraft
	case m.stoppedAt != "":
		return refuse("This message is stopped, so nobody has to be reminded of it.")
	}
	before, err := s.reminder(ctx, tx, m)
	if err != nil {
		return err
	}
	if before.Today {
		return refuse("There was a reminder of this message today already. The next one can go tomorrow.")
	}
	people, err := s.waitingFor(ctx, tx, m)
	if err != nil {
		return err
	}
	people = slices.DeleteFunc(people, func(p getter) bool { return !slices.Contains(only, p.ID) })
	if len(people) == 0 {
		return refuse("Nobody is left to remind.")
	}
	now := s.now()
	at := db.Time(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO message_reminders (id, message_id, user_id, at) VALUES (?, ?, ?, ?)`, id, m.id, who.ID, at); err != nil {
		return err
	}
	for _, p := range people {
		mail := MailPayload{who.CompanyID, uuid.Must(uuid.NewV7()).String(), p.email}
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_mails (id, reminder_id, user_id, day, email, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, mail.MailID, id, p.ID, p.shows, p.email, at); err != nil {
			return err
		}
		if err := jobs.Add(ctx, tx, MailJob, MailJob+":"+mail.MailID, mail, now); err != nil {
			return err
		}
	}
	return nil
}

// Reminder is what the email to one person says.
type Reminder struct {
	Company, Title string
	MustConfirm    bool
	At             time.Time
}

// Told returns what an email of a reminder says, or nil when nobody has to be told any more: they confirmed the message, do
// not get it, or have another email now, or it does not show today.
func (s *Service) Told(ctx context.Context, p MailPayload) (*Reminder, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id, userID, day, at, company string
	if err := tx.QueryRowContext(ctx,
		`SELECT r.message_id, x.user_id, x.day, r.at, c.name FROM message_mails x JOIN message_reminders r ON r.id = x.reminder_id JOIN messages m ON m.id = r.message_id JOIN companies c ON c.id = m.company_id
		 WHERE x.id = ? AND m.company_id = ?`, p.MailID, p.CompanyID).Scan(&id, &userID, &day, &at, &company); err != nil {
		return nil, err
	}
	m, err := one(ctx, tx, access.App(p.CompanyID), id)
	if err != nil {
		return nil, err
	}
	if m.stoppedAt != "" {
		return nil, nil
	}
	people, err := s.getters(ctx, tx, m, day)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(people, func(p getter) bool { return p.ID == userID })
	if i < 0 || people[i].email != p.Email || people[i].shows != day || !m.waiting(people[i]) {
		return nil, nil
	}
	out := &Reminder{Company: company, Title: m.Title, MustConfirm: m.MustConfirm}
	out.At, err = db.ParseTime(at)
	return out, err
}
