package setup

import (
	"context"
	"database/sql"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

func weekly(ctx context.Context, q db.Queryer, companyID string) (out model.Weekly, err error) {
	err = q.QueryRowContext(ctx, `SELECT weekly_after IS NOT NULL, coalesce((SELECT time_zone FROM users WHERE company_id = c.id AND is_owner = 1 ORDER BY created_at, id LIMIT 1), '') FROM companies c WHERE id = ?`, companyID).
		Scan(&out.On, &out.TimeZone)
	if _, wrong := time.LoadLocation(out.TimeZone); wrong != nil || out.TimeZone == "" {
		out.TimeZone = "UTC"
	}
	return out, err
}

// SwitchWeekly says whether fixers get an email every Monday. The first one is on the next Monday at 08:00.
func (s *Service) SwitchWeekly(ctx context.Context, who access.Person, on bool) (model.SetUp, error) {
	var out model.SetUp
	err := access.Tx(ctx, s.db, who, forAll, func(tx *sql.Tx, who access.Person) error {
		if _, err := tx.ExecContext(ctx, `UPDATE companies SET weekly_after = iif(?, coalesce(weekly_after, ?), NULL) WHERE id = ?`, on, db.Time(s.now()), who.CompanyID); err != nil {
			return err
		}
		var err error
		out, err = all(ctx, tx, who)
		return err
	})
	return out, err
}
