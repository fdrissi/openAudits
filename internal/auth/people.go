package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"audit/internal/db"
	"audit/internal/model"
)

// ErrNoOwner means nobody owns the app yet.
var ErrNoOwner = errors.New("there is no owner yet")

var emailShape = regexp.MustCompile(`^\S+@\S+\.\S+$`)

// CheckEmail says what is wrong with an email, in words for the person who typed it.
func CheckEmail(email string) error {
	if !emailShape.MatchString(CleanEmail(email)) {
		return errors.New("enter an email address, such as name@company.com")
	}
	return nil
}

// AddUser adds the owner of a company, or somebody with its first role for auditors. An empty passwordHash gives them no way to sign in.
func AddUser(ctx context.Context, q db.Queryer, companyID string, person model.Me, passwordHash string, now time.Time) error {
	id := person.ID
	if id == "" {
		id = uuid.Must(uuid.NewV7()).String()
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO users (id, company_id, email, password_hash, first_name, last_name, job_title, short_name, time_zone, is_owner, role_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, iif(?, NULL, (SELECT id FROM roles WHERE company_id = ? AND type = 'auditor' AND archived_at IS NULL ORDER BY id LIMIT 1)), ?, ?)`,
		id, companyID, CleanEmail(person.Email), passwordHash, person.FirstName, person.LastName, person.JobTitle,
		person.ShortName, person.TimeZone, person.IsOwner, person.IsOwner, companyID, db.Time(now), db.Time(now))
	return err
}

// SaveSettings keeps what a person set for themselves, and returns the person after it.
func (s *Service) SaveSettings(ctx context.Context, userID string, in model.Settings) (model.Me, error) {
	signature, err := json.Marshal(in.Signature)
	if err != nil {
		return model.Me{}, err
	}
	var user User
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		var first, last, short string
		if err := tx.QueryRowContext(ctx, `SELECT first_name, last_name, short_name FROM users WHERE id = ?`, userID).Scan(&first, &last, &short); err != nil {
			return err
		}
		if short == "" || short == Initials(first, last) { // and not one that somebody typed for them
			short = Initials(in.FirstName, in.LastName)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET first_name = ?, last_name = ?, short_name = ?, time_zone = ?, photo_quality = ?, signature = ?, rev = rev + 1, updated_at = ? WHERE id = ?`,
			in.FirstName, in.LastName, short, in.TimeZone, in.PhotoQuality, string(signature), db.Time(s.now()), userID); err != nil {
			return err
		}
		return scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = ?`, userID), &user)
	})
	return user.Me, err
}

// Initials are the first letters of a name.
func Initials(names ...string) string {
	var out strings.Builder
	for _, name := range names {
		if first, _ := utf8.DecodeRuneInString(strings.TrimSpace(name)); first != utf8.RuneError {
			out.WriteRune(unicode.ToUpper(first))
		}
	}
	return out.String()
}

// Owner returns the id and email of the owner.
func Owner(ctx context.Context, q db.Queryer) (id, email string, err error) {
	err = q.QueryRowContext(ctx, `SELECT id, email FROM users WHERE is_owner = 1 ORDER BY created_at LIMIT 1`).Scan(&id, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoOwner
	}
	return id, email, err
}

// ResetPassword sets a new password, signs the person out everywhere and forgets every wrong try.
func ResetPassword(ctx context.Context, database *db.DB, userID, password string, now time.Time) error {
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return err
	}
	return database.Tx(ctx, func(tx *sql.Tx) error {
		if err := SetPassword(ctx, tx, userID, hash, false, "", now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sign_in_attempts`)
		return err
	})
}
