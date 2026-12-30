package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"audit/internal/db"
)

const (
	linkWindow = 15 * time.Minute
	linkTries  = 10
)

// TryLink is the function TryLink for a request that comes in now.
func (s *Service) TryLink(ctx context.Context, address string, open func(tx *sql.Tx) (bool, error)) error {
	return TryLink(ctx, s.db, s.secret, s.now(), address, open)
}

// TryLink opens a link out of an email that works without signing in. open says whether it is one that works. address is
// where the request comes from: after ten wrong ones, of any kind, it has to wait.
func TryLink(ctx context.Context, database *db.DB, secret []byte, now time.Time, address string, open func(tx *sql.Tx) (bool, error)) error {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("fix-link address\n" + address))
	from := mac.Sum(nil)
	var refused error
	err := database.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM link_tries WHERE at <= ?`, db.Time(now.Add(-linkWindow))); err != nil {
			return err
		}
		var tries int
		var first string
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(min(at), '') FROM link_tries WHERE address_hash = ?`, from).Scan(&tries, &first); err != nil {
			return err
		}
		if tries >= linkTries {
			began, err := db.ParseTime(first)
			if err != nil {
				return err
			}
			refused = LockedError{Wait: began.Add(linkWindow).Sub(now)}
			return nil
		}
		works, err := open(tx)
		if err != nil || works {
			return err
		}
		refused = ErrNoLink
		_, err = tx.ExecContext(ctx, `INSERT INTO link_tries (address_hash, at) VALUES (?, ?)`, from, db.Time(now))
		return err
	})
	return errors.Join(err, refused)
}
