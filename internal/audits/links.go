package audits

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"audit/internal/access"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	// LinkSession is how long a window that opened a link can go on without opening it again.
	LinkSession = 12 * time.Hour
	linkLife    = 30 * 24 * time.Hour
)

// ErrNoLink is the one answer for a link that never was, that ended, and whose person may not approve any more.
var ErrNoLink = auth.ErrNoLink

// NewLink makes a link with which one person decides about one audit, the way it was finished this time, and returns
// its token. Only the hash is kept.
func NewLink(ctx context.Context, tx *sql.Tx, auditID string, round int, userID string, now time.Time) (string, error) {
	token := randomToken()
	_, err := tx.ExecContext(ctx, `INSERT INTO approval_links (token_hash, audit_id, round, user_id, created_at, ends_at) VALUES (?, ?, ?, ?, ?, ?)`,
		hash(token), auditID, round, userID, db.Time(now), db.Time(now.Add(linkLife)))
	return token, err
}

// DropLink takes back a link that never left.
func DropLink(ctx context.Context, tx *sql.Tx, token string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM approval_links WHERE token_hash = ?`, hash(token))
	return err
}

// linked is what a link is for.
type linked struct {
	who     access.Person
	auditID string
	round   int
}

// findLink returns what a link is for, or ErrNoLink. Its person has to be somebody who may still decide about the audit.
// which is a condition for the link l.
func (s *Service) findLink(ctx context.Context, q db.Queryer, which string, args ...any) (linked, error) {
	var l linked
	err := q.QueryRowContext(ctx, `SELECT u.id, u.company_id, l.audit_id, l.round FROM approval_links l JOIN users u ON u.id = l.user_id WHERE u.disabled_at IS NULL AND l.ends_at > ? AND `+which,
		append([]any{db.Time(s.now())}, args...)...).Scan(&l.who.ID, &l.who.CompanyID, &l.auditID, &l.round)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNoLink
	}
	if err != nil {
		return l, err
	}
	if l.who, err = access.Now(ctx, q, l.who); err != nil {
		return l, err
	}
	m, err := matterOf(ctx, q, l.who.CompanyID, l.auditID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return l, err
	}
	if _, may := m.decides(l.who); err != nil || !may {
		return l, ErrNoLink
	}
	return l, nil
}

// OpenLink returns a session for the audit of a link. When somebody decided already there is none, and the answer says
// who, what and when.
func (s *Service) OpenLink(ctx context.Context, tx *sql.Tx, token string) (session string, out model.ApproveOpened, err error) {
	l, err := s.findLink(ctx, tx, `l.token_hash = ?`, hash(token))
	if err != nil {
		return "", out, err
	}
	out.AuditID = l.auditID
	decided, _, err := approvalOf(ctx, tx, l.auditID, l.round)
	if err != nil {
		return "", out, err
	}
	if decided.Decision != "" {
		out.Decided, err = overLink(ctx, tx, l.auditID, decided)
		return "", out, err
	}
	now := s.now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM approval_link_sessions WHERE expires_at <= ?`, db.Time(now)); err != nil {
		return "", out, err
	}
	session = randomToken()
	_, err = tx.ExecContext(ctx, `INSERT INTO approval_link_sessions (token_hash, link_hash, expires_at) VALUES (?, ?, ?)`, hash(session), hash(token), db.Time(now.Add(LinkSession)))
	return session, out, err
}

// overLink is a decision without what only people of the company may read.
func overLink(ctx context.Context, q db.Queryer, auditID string, a *model.Approval) (*model.Approval, error) {
	out := model.Approval{Round: a.Round, Decision: a.Decision, ByName: a.ByName, At: a.At}
	err := q.QueryRowContext(ctx, `SELECT s.time_zone FROM audits a JOIN sites s ON s.id = a.site_id WHERE a.id = ?`, auditID).Scan(&out.TimeZone)
	return &out, err
}

// DecidedOverLink returns what somebody with a link hears about an audit that is decided.
func (s *Service) DecidedOverLink(ctx context.Context, id string, round int) (*DecidedError, error) {
	a, err := s.Decided(ctx, id, round)
	if err != nil {
		return nil, err
	}
	out, err := overLink(ctx, s.db.Read, id, &a)
	if err != nil {
		return nil, err
	}
	return &DecidedError{*out}, nil
}

// ByLink returns who is behind the session of a link to this one audit, and which time of finishing it is about. open
// says that nobody has decided about it yet.
func (s *Service) ByLink(ctx context.Context, session, auditID string) (who access.Person, round int, open bool, err error) {
	l, err := s.findLink(ctx, s.db.Read, `l.audit_id = ? AND l.token_hash = (SELECT link_hash FROM approval_link_sessions WHERE token_hash = ? AND expires_at > ?)`,
		auditID, hash(session), db.Time(s.now()))
	if err != nil {
		return l.who, 0, false, err
	}
	open, err = has(ctx, s.db.Read, `SELECT 1 FROM audits WHERE id = ? AND status = 'waiting' AND rounds = ?`, auditID, l.round)
	return l.who, l.round, open, err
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
