package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"audit/internal/auth"
	"audit/internal/db"
)

const (
	// LinkSession is how long a window that opened a link can go on without opening it again.
	LinkSession = 12 * time.Hour
	// afterClosing is how long a link still shows an action that is done.
	afterClosing = 30 * 24 * time.Hour
	// afterNewer is how long a link still works after a newer one was sent.
	afterNewer = 7 * 24 * time.Hour
)

// ErrNoLink is the one answer for a link that never was, that ended, and that was changed.
var ErrNoLink = auth.ErrNoLink

// works is the condition for a link that opens its action: the action counts, it is still with the address the link
// was sent to, that fixer has no login, and no end has come. It takes the time now and the time 30 days ago.
const works = `a.given_at IS NOT NULL AND a.archived_at IS NULL AND l.email = coalesce(u.email, a.fixer_email)
	AND (u.id IS NULL OR u.password_hash = '' AND u.disabled_at IS NULL) AND (l.ends_at IS NULL OR l.ends_at > ?) AND (a.closed_at IS NULL OR a.closed_at > ?)`

const linked = `action_links l JOIN actions a ON a.id = l.action_id LEFT JOIN users u ON u.id = a.fixer_user_id`

// NewLink makes a link to an action for the address it is sent to, and returns its token. Only the hash is kept.
func (s *Service) NewLink(ctx context.Context, tx *sql.Tx, actionID, email string) (string, error) {
	token := randomToken()
	_, err := tx.ExecContext(ctx, `INSERT INTO action_links (token_hash, action_id, email, created_at) VALUES (?, ?, ?, ?)`, hash(token), actionID, email, db.Time(s.now()))
	return token, err
}

// LinkSent ends the earlier links of the action seven days from now: the newer one has left.
func (s *Service) LinkSent(ctx context.Context, tx *sql.Tx, actionID, token string) error {
	end := db.Time(s.now().Add(afterNewer))
	_, err := tx.ExecContext(ctx, `UPDATE action_links SET ends_at = ?1 WHERE action_id = ?2 AND token_hash <> ?3 AND (ends_at IS NULL OR ends_at > ?1)`, end, actionID, hash(token))
	return err
}

// DropLink takes back a link that never left.
func (s *Service) DropLink(ctx context.Context, tx *sql.Tx, token string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM action_links WHERE token_hash = ?`, hash(token))
	return err
}

// OpenLink checks the token of a link once and returns a session for its action. address is where the request comes
// from: after ten wrong tokens it has to wait.
func (s *Service) OpenLink(ctx context.Context, token, address string) (session, actionID string, err error) {
	now := s.now()
	err = auth.TryLink(ctx, s.db, s.secret, now, address, func(tx *sql.Tx) (bool, error) {
		err := tx.QueryRowContext(ctx, `SELECT l.action_id FROM `+linked+` WHERE l.token_hash = ? AND `+works, hash(token), db.Time(now), db.Time(now.Add(-afterClosing))).Scan(&actionID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM action_link_sessions WHERE expires_at <= ?`, db.Time(now)); err != nil {
			return false, err
		}
		session = randomToken()
		_, err = tx.ExecContext(ctx, `INSERT INTO action_link_sessions (token_hash, link_hash, expires_at) VALUES (?, ?, ?)`, hash(session), hash(token), db.Time(now.Add(LinkSession)))
		return true, err
	})
	return session, actionID, err
}

// ByLink returns who is behind the session of a link, for this one action. It ends as soon as the link does.
func (s *Service) ByLink(ctx context.Context, session, actionID string) (Who, error) {
	who, now := Who{ActionID: actionID}, s.now()
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT a.company_id, l.email FROM `+linked+` JOIN action_link_sessions n ON n.link_hash = l.token_hash WHERE n.token_hash = ? AND n.expires_at > ? AND a.id = ? AND `+works,
		hash(session), db.Time(now), actionID, db.Time(now), db.Time(now.Add(-afterClosing))).Scan(&who.CompanyID, &who.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return who, ErrNoLink
	}
	return who, err
}

func randomToken() string {
	random := make([]byte, 32)
	rand.Read(random) // never fails
	return base64.RawURLEncoding.EncodeToString(random)
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
