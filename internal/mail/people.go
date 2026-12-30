package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
)

// links are the links that work without signing in, one for each thing in of. They are made only when the email
// leaves, so that no job ever holds one.
type links struct {
	path string
	of   []string
	add  func(tx *sql.Tx, of string) (token string, err error)
	sent func(tx *sql.Tx, of, token string) error
	drop func(tx *sql.Tx, token string) error
}

// personJob sends one person the email with a link to choose a password. Only here it shows whether anybody has the
// email that somebody typed on the sign-in page.
func (s *Service) personJob(ctx context.Context, raw []byte) error {
	var p auth.MailPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var kind model.LinkKind
	var address, userID, created string
	if err := s.db.Read.QueryRowContext(ctx, `SELECT kind, email, coalesce(user_id, ''), created_at FROM person_mails WHERE id = ?`, p.ID).Scan(&kind, &address, &userID, &created); err != nil {
		return err
	}
	return s.sendWaiting(ctx, tried{"person_mails", "id", p.ID, address}, func() (sending, error) {
		at, err := db.ParseTime(created)
		if err != nil {
			return nil, err
		}
		if kind == model.LinkKindForgotten && s.now().Sub(at) >= auth.ForgottenLife {
			return nil, nil
		}
		var companyID, company string
		// Whoever has another email now, was disabled, or has a newer email on its way does not get this one.
		err = s.db.Read.QueryRowContext(ctx,
			`SELECT u.id, c.id, c.name FROM users u JOIN companies c ON c.id = u.company_id WHERE u.email = ?1 AND ?2 IN ('', u.id) AND u.disabled_at IS NULL
			   AND NOT EXISTS (SELECT 1 FROM person_mails m WHERE m.email = ?1 AND m.rowid > (SELECT rowid FROM person_mails WHERE id = ?3))`, address, userID, p.ID).
			Scan(&userID, &companyID, &company)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if _, err := s.db.Write.ExecContext(ctx, `UPDATE person_mails SET user_id = ? WHERE id = ?`, userID, p.ID); err != nil {
			return nil, err
		}
		own := links{
			path: "/password", of: []string{userID},
			add: func(tx *sql.Tx, userID string) (string, error) {
				return auth.NewLink(context.WithoutCancel(ctx), tx, userID, address, kind, s.now())
			},
			sent: func(tx *sql.Tx, userID, token string) error {
				return auth.LinkSent(context.WithoutCancel(ctx), tx, userID, token)
			},
			drop: func(tx *sql.Tx, token string) error { return auth.DropLink(context.WithoutCancel(ctx), tx, token) },
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, companyID, p.ID, address, attempt, own, func(links map[string]string) email {
				mail := aboutPassword(kind, oneLine(company), address)
				mail.at, mail.body.link = at, links[userID]
				return mail
			})
		}, nil
	})
}

// aboutPassword writes the email with a link to choose a password.
func aboutPassword(kind model.LinkKind, company, address string) email {
	if kind == model.LinkKindWelcome {
		return email{subject: "Choose your password for the audit app of " + cut(company, 80), body: body{
			message:  "Hello,\nYou can now use the audit app of " + company + ". You sign in with this email address and a password that you choose yourself.",
			linkText: "Choose your password here. The link works once, for 7 days, and is only for you:",
		}}
	}
	return email{subject: "A new password for the audit app of " + cut(company, 80), body: body{
		message:  "Hello,\nSomebody asked for a new password for " + address + " in the audit app of " + company + ".",
		linkText: "Choose a new password here. The link works once, for 1 hour, and is only for you:",
		after:    "If that was not you, you can ignore this email. Your password stays as it is.",
	}}
}
