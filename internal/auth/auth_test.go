package auth_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/testkit"
)

// A password that is changed, or a person who is disabled, after the password was found right and before the session is
// written: the session would outlive the change.
func TestSignInWhileThePersonChanges(t *testing.T) {
	const email = "tom@northside.example"
	for name, change := range map[string]func(tx *sql.Tx, id string, now time.Time) error{
		"another password": func(tx *sql.Tx, id string, now time.Time) error {
			return auth.SetPassword(t.Context(), tx, id, "the hash of another one", false, "", now)
		},
		"disabled": func(tx *sql.Tx, id string, now time.Time) error {
			if _, err := tx.ExecContext(t.Context(), `UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(now), id); err != nil {
				return err
			}
			return auth.EndAccess(t.Context(), tx, id, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, database, now := t.Context(), testkit.Sample(t), testkit.Start
			var id string
			if err := database.Read.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&id); err != nil {
				t.Fatal(err)
			}
			// Signing in looks at the clock when it counts the try, and again when the password was right.
			looks := 0
			service := auth.New(database, testkit.Secret, func() time.Time {
				if looks++; looks == 2 {
					if err := database.Tx(ctx, func(tx *sql.Tx) error { return change(tx, id, now) }); err != nil {
						t.Error(err)
					}
				}
				return now
			})
			token, user, err := service.SignIn(ctx, email, testkit.Password, "192.0.2.1")
			if !errors.Is(err, auth.ErrWrong) || token != "" || user.ID != "" {
				t.Errorf("signed in as %q, %v", user.ID, err)
			}
			var sessions, tries int
			if err := database.Read.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM sessions), (SELECT count(*) FROM sign_in_attempts)`).Scan(&sessions, &tries); err != nil {
				t.Fatal(err)
			}
			if looks != 2 || sessions != 0 || tries != 1 {
				t.Errorf("after %d looks at the clock there are %d sessions and %d tries", looks, sessions, tries)
			}
		})
	}
}
