package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

const (
	// WelcomeLife and ForgottenLife are how long a link to choose a password works.
	WelcomeLife   = 7 * 24 * time.Hour
	ForgottenLife = time.Hour

	askWindow      = time.Hour
	asksPerEmail   = 3
	asksPerAddress = 20
)

// ErrNoLink is the one answer for a link that never was, that was used, that is old, and that a newer one ended.
var ErrNoLink = errors.New("this link does not work any more")

// MailJob is the kind of job that sends one email with a link to choose a password. Its payload is a MailPayload.
const MailJob = "person-mail"

// MailPayload names a row of person_mails, and nobody.
type MailPayload struct {
	ID string `json:"id"`
}

// SendLink has an email with a link sent. userID is empty when it is not known whether anybody has this email: only the
// job looks. The same id again changes nothing.
func SendLink(ctx context.Context, tx *sql.Tx, id string, kind model.LinkKind, userID, email string, now time.Time) error {
	result, err := tx.ExecContext(ctx,
		`INSERT INTO person_mails (id, kind, email, user_id, created_at, updated_at) VALUES (?1, ?2, ?3, nullif(?4, ''), ?5, ?5) ON CONFLICT (id) DO NOTHING`, id, kind, email, userID, db.Time(now))
	if err != nil {
		return err
	}
	if added, err := result.RowsAffected(); err != nil || added == 0 {
		return err
	}
	return jobs.Add(ctx, tx, MailJob, MailJob+":"+id, MailPayload{ID: id}, now)
}

// Help says whether an email arrives anywhere.
func (s *Service) Help(ctx context.Context) (out model.PasswordHelp, err error) {
	err = s.db.Read.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM connections WHERE kind = 'mail')`).Scan(&out.MailServer)
	return out, err
}

// AskPassword takes the wish for a new password of whoever has this email. It does the same whether anybody has it or
// not. After three in an hour for one email no more is sent, and nobody is told. After twenty from one address nothing is
// taken from there.
func (s *Service) AskPassword(ctx context.Context, email, address string) error {
	email = CleanEmail(email)
	emailHash, addressHash, now := s.fingerprint("ask email", email), s.fingerprint("ask address", address), s.now()
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_asks WHERE at <= ?`, db.Time(now.Add(-askWindow))); err != nil {
			return err
		}
		// What somebody typed is not kept longer than it takes when it belongs to nobody.
		if _, err := tx.ExecContext(ctx, `DELETE FROM person_mails WHERE user_id IS NULL AND status <> 'waiting'`); err != nil {
			return err
		}
		var before, from int
		var first string
		if err := tx.QueryRowContext(ctx,
			`SELECT (SELECT count(*) FROM password_asks WHERE email_hash = ?), count(*), coalesce(min(at), '') FROM password_asks WHERE address_hash = ?`, emailHash, addressHash).
			Scan(&before, &from, &first); err != nil {
			return err
		}
		if from >= asksPerAddress {
			began, err := db.ParseTime(first)
			if err != nil {
				return err
			}
			return LockedError{Wait: began.Add(askWindow).Sub(now)}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO password_asks (email_hash, address_hash, at) VALUES (?, ?, ?)`, emailHash, addressHash, db.Time(now)); err != nil {
			return err
		}
		if before >= asksPerEmail {
			return nil
		}
		return SendLink(ctx, tx, uuid.Must(uuid.NewV7()).String(), model.LinkKindForgotten, "", email, now)
	})
}

// NewLink makes a link for a person who still has this email, and returns its token. Only the hash is kept.
func NewLink(ctx context.Context, tx *sql.Tx, userID, email string, kind model.LinkKind, now time.Time) (string, error) {
	random, life := randomBytes(32), ForgottenLife
	if kind == model.LinkKindWelcome {
		life = WelcomeLife
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE expires_at <= ?`, db.Time(now)); err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx,
		`INSERT INTO password_links (token_hash, user_id, kind, created_at, expires_at) SELECT ?, id, ?, ?, ? FROM users WHERE id = ? AND email = ? AND disabled_at IS NULL`,
		hashToken(random), kind, db.Time(now), db.Time(now.Add(life)), userID, email)
	if err != nil {
		return "", err
	}
	made, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if made == 0 {
		return "", ErrNoLink
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}

// LinkSent ends the earlier links of a person: the newer one has left.
func LinkSent(ctx context.Context, tx *sql.Tx, userID, token string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE user_id = ? AND token_hash IS NOT ?`, userID, tokenHash(token))
	return err
}

// DropLink takes back a link that never left.
func DropLink(ctx context.Context, tx *sql.Tx, token string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE token_hash = ?`, tokenHash(token))
	return err
}

// linked is what a link and the password for it need to know.
type linked struct {
	model.PasswordLink
	userID, firstName, lastName string
}

func openLink(ctx context.Context, q db.Queryer, token string, now time.Time) (linked, error) {
	var l linked
	err := q.QueryRowContext(ctx,
		`SELECT l.kind, u.email, c.name, u.id, u.first_name, u.last_name FROM password_links l JOIN users u ON u.id = l.user_id JOIN companies c ON c.id = u.company_id
		 WHERE l.token_hash = ? AND l.expires_at > ? AND u.disabled_at IS NULL`, tokenHash(token), db.Time(now)).
		Scan(&l.Kind, &l.Email, &l.Company, &l.userID, &l.firstName, &l.lastName)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNoLink
	}
	l.Name = strings.TrimSpace(l.firstName + " " + l.lastName)
	return l, err
}

// OpenLink says whose link it is. It does not use it up.
func (s *Service) OpenLink(ctx context.Context, token string) (model.PasswordLink, error) {
	l, err := openLink(ctx, s.db.Read, token, s.now())
	return l.PasswordLink, err
}

// UseLink gives the person of a link the password that they chose and says how they sign in. With that the link has ended.
func (s *Service) UseLink(ctx context.Context, token, password string) (model.PasswordLink, error) {
	l, err := openLink(ctx, s.db.Read, token, s.now())
	if err != nil {
		return l.PasswordLink, err
	}
	if err := CheckNewPassword(password, l.firstName, l.lastName, l.Email, l.Company); err != nil {
		return l.PasswordLink, WeakError{err}
	}
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return l.PasswordLink, err
	}
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		// Of two uses at the same time the second one finds nothing here.
		if l, err = openLink(ctx, tx, token, s.now()); err != nil {
			return err
		}
		if err := SetPassword(ctx, tx, l.userID, hash, false, "", s.now()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE email_hash = ?`, s.fingerprint("email", l.Email))
		return err
	})
	return l.PasswordLink, err
}
