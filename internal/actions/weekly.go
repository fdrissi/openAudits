package actions

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

const (
	// WeeklyJob reminds every fixer on Monday, for the companies that want that. There is one.
	WeeklyJob = "weekly-reminders"
	// weeklyHour is on the clock of the owner, and tooLate how long after it the reminder still goes, for when the app was off.
	weeklyHour = 8
	tooLate    = time.Hour
	// weeklyLook is short enough to be there at the full hour in every time zone.
	weeklyLook = 15 * time.Minute
)

// BeginWeekly queues the job. It is there already after the first start of the app.
func BeginWeekly(ctx context.Context, q db.Queryer, now time.Time) error {
	return jobs.Add(ctx, q, WeeklyJob, WeeklyJob, nil, now)
}

// Weekly does the job.
func (s *Service) Weekly(ctx context.Context, _ []byte) error {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT c.weekly_after, c.id, u.id, u.email FROM companies c JOIN users u ON u.id = (SELECT id FROM users WHERE company_id = c.id AND is_owner = 1 AND disabled_at IS NULL ORDER BY created_at, id LIMIT 1)
		 WHERE c.weekly_after IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type owner struct {
		Who
		after string
	}
	var owners []owner
	for rows.Next() {
		var o owner
		var companyID, id string
		if err := rows.Scan(&o.after, &companyID, &id, &o.Email); err != nil {
			return err
		}
		o.Person = access.App(companyID)
		o.ID = id
		owners = append(owners, o)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	now := s.now()
	var problems []error
	for _, o := range owners {
		problems = append(problems, s.weekly(ctx, o.Who, o.after, now))
	}
	if err := errors.Join(problems...); err != nil {
		return err
	}
	return jobs.Again{At: now.Truncate(weeklyLook).Add(weeklyLook)}
}

// weekly reminds the fixers of one company when it is time. Its reminder has an id of that company and Monday, so that
// there is one also when the app stops before the Monday is written down.
func (s *Service) weekly(ctx context.Context, who Who, after string, now time.Time) error {
	days, err := s.days(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return err
	}
	here := now.In(days.account)
	due := time.Date(here.Year(), here.Month(), here.Day(), weeklyHour, 0, 0, 0, days.account)
	if here.Weekday() != time.Monday || now.Before(due) || now.Sub(due) >= tooLate || db.Time(due) <= after {
		return nil
	}
	ids, err := s.OpenOnes(ctx, who, Filter{Tab: model.ActionTabAll})
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		if _, err := s.Remind(ctx, who, weeklyID(who.CompanyID, due), model.ReminderSend{Actions: ids, Seen: 1 << 40}); err != nil {
			return err
		}
	}
	_, err = s.db.Write.ExecContext(ctx, `UPDATE companies SET weekly_after = ? WHERE id = ? AND weekly_after = ?`, db.Time(now), who.CompanyID, after)
	return err
}

func weeklyID(companyID string, due time.Time) string {
	sum := sha256.Sum256([]byte(companyID + " " + db.Time(due)))
	id := uuid.UUID(sum[:16])
	at := binary.BigEndian.AppendUint64(nil, uint64(due.UnixMilli()))
	copy(id[:6], at[2:])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id.String()
}
