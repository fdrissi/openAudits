// Package auth signs people in and keeps their sessions.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	// SessionLife counts from the last use, so a phone that was offline for weeks stays signed in.
	SessionLife = 90 * 24 * time.Hour
	// A session is written again at most this often, not on every request.
	touchEvery = time.Hour

	attemptWindow   = 15 * time.Minute
	triesPerEmail   = 5
	triesPerAddress = 20
)

var (
	// ErrWrong is the same for an unknown email and a wrong password.
	ErrWrong = errors.New("email and password do not match")
	// ErrEnded is for the right password of somebody who is disabled. SignIn says with it who that is.
	ErrEnded       = errors.New("the access of this person has ended")
	ErrNotSignedIn = errors.New("not signed in")
)

// LockedError says how long to wait after too many wrong tries.
type LockedError struct{ Wait time.Duration }

func (e LockedError) Error() string { return "too many wrong tries" }

// User is the person behind a request. Who says what they may do, and its CompanyID limits every query for business data.
type User struct {
	model.Me
	Who access.Person
}

type Service struct {
	db     *db.DB
	secret []byte
	now    func() time.Time
}

func New(database *db.DB, secret string, now func() time.Time) *Service {
	return &Service{db: database, secret: []byte(secret), now: now}
}

// CleanEmail returns an email the way it is stored and compared.
func CleanEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// SignIn checks the password and starts a session. The token goes to the browser and is not kept here.
func (s *Service) SignIn(ctx context.Context, email, password, address string) (token string, user User, err error) {
	email = CleanEmail(email)
	emailHash, addressHash := s.fingerprint("email", email), s.fingerprint("address", address)
	if err := s.countTry(ctx, emailHash, addressHash); err != nil {
		return "", User{}, err
	}

	var hash string
	var disabled bool
	row := s.db.Read.QueryRowContext(ctx,
		`SELECT `+userColumns+`, u.password_hash, u.disabled_at IS NOT NULL FROM users u WHERE u.email = ?`, email)
	err = scanUser(row, &user, &hash, &disabled)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", User{}, err
	}
	known := err == nil && hash != ""
	if !known {
		hash = noPassword
	}
	right, err := CheckPassword(ctx, password, hash)
	if err != nil {
		return "", User{}, err
	}
	if !right || !known {
		return "", User{}, ErrWrong
	}
	if disabled {
		return "", user, ErrEnded
	}

	random := randomBytes(32)
	now := s.now()
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE email_hash = ?`, emailHash); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, db.Time(now)); err != nil {
			return err
		}
		// The password can have been changed since it was checked, or the person disabled. That ended their sessions.
		result, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) SELECT ?, id, ?, ?, ? FROM users WHERE id = ? AND password_hash = ? AND disabled_at IS NULL`,
			hashToken(random), db.Time(now), db.Time(now), db.Time(now.Add(SessionLife)), user.ID, hash)
		if err != nil {
			return err
		}
		made, err := result.RowsAffected()
		if err == nil && made == 0 {
			err = ErrWrong
		}
		return err
	})
	if err != nil {
		return "", User{}, err
	}
	return base64.RawURLEncoding.EncodeToString(random), user, nil
}

// countTry records a try before the password is checked, so that many at once cannot slip past the limit.
// A right password takes the record away again.
func (s *Service) countTry(ctx context.Context, emailHash, addressHash []byte) error {
	now := s.now()
	since := db.Time(now.Add(-attemptWindow))
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE at <= ?`, since); err != nil {
			return err
		}
		var wait time.Duration
		for _, limit := range []struct {
			column string
			hash   []byte
			tries  int
		}{{"email_hash", emailHash, triesPerEmail}, {"address_hash", addressHash, triesPerAddress}} {
			// The try that has to pass out of the window before another is allowed.
			var at string
			err := tx.QueryRowContext(ctx,
				`SELECT at FROM sign_in_attempts WHERE `+limit.column+` = ? ORDER BY at DESC LIMIT 1 OFFSET ?`,
				limit.hash, limit.tries-1).Scan(&at)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			first, err := db.ParseTime(at)
			if err != nil {
				return err
			}
			wait = max(wait, first.Add(attemptWindow).Sub(now))
		}
		if wait > 0 {
			return LockedError{Wait: wait}
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sign_in_attempts (email_hash, address_hash, at) VALUES (?, ?, ?)`, emailHash, addressHash, db.Time(now))
		return err
	})
}

// Session returns the person a token belongs to. renewed is true when its 90 days started again, so that the
// cookie can be renewed with it.
func (s *Service) Session(ctx context.Context, token string) (user User, renewed bool, err error) {
	random, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return User{}, false, ErrNotSignedIn
	}
	hash, now := hashToken(random), s.now()
	var seen string
	row := s.db.Read.QueryRowContext(ctx,
		`SELECT `+userColumns+`, s.last_seen_at FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ? AND u.disabled_at IS NULL`, hash, db.Time(now))
	err = scanUser(row, &user, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, ErrNotSignedIn
	}
	if err != nil {
		return User{}, false, err
	}
	last, err := db.ParseTime(seen)
	if err != nil {
		return User{}, false, err
	}
	if now.Sub(last) < touchEvery {
		return user, false, nil
	}
	_, err = s.db.Write.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
		db.Time(now), db.Time(now.Add(SessionLife)), hash)
	return user, true, err
}

// SignOut ends a session. Ending one that is already gone is not an error.
func (s *Service) SignOut(ctx context.Context, token string) error {
	random, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil
	}
	_, err = s.db.Write.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(random))
	return err
}

const userColumns = `u.id, u.company_id, u.email, u.first_name, u.last_name, u.job_title, u.short_name, u.time_zone, u.is_owner, u.photo_quality, u.start_put_away, u.new_password, u.signature, ` + access.Column

func scanUser(row *sql.Row, u *User, more ...any) error {
	var signature, has string
	err := row.Scan(append([]any{&u.ID, &u.Who.CompanyID, &u.Email, &u.FirstName, &u.LastName, &u.JobTitle, &u.ShortName, &u.TimeZone, &u.IsOwner,
		&u.PhotoQuality, &u.StartPutAway, &u.NewPassword, &signature, &has}, more...)...)
	if err != nil {
		return err
	}
	if u.Who.Access, err = access.Read(has); err != nil {
		return err
	}
	u.Who.ID, u.May = u.ID, u.Who.List()
	return json.Unmarshal([]byte(signature), &u.Signature)
}

// fingerprint lets us count tries without keeping the emails and addresses people typed.
func (s *Service) fingerprint(kind, value string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "sign-in %s\n%s", kind, value)
	return mac.Sum(nil)
}

func hashToken(random []byte) []byte {
	sum := sha256.Sum256(random)
	return sum[:]
}

// tokenHash is what is kept of a token as a browser has it, or nothing for one that is not a token.
func tokenHash(token string) []byte {
	random, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || token == "" {
		return nil
	}
	return hashToken(random)
}
