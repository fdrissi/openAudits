package messages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"audit/internal/db"
	"audit/internal/jobs"
)

// SettleJob is the kind of the job that looks now and then who runs the sites of a message, because every audit can
// change who usually does.
const SettleJob = "message-people"

const settleEvery = 10 * time.Minute

// Begin puts the job in the queue, where it stays.
func Begin(ctx context.Context, q db.Queryer, now time.Time) error {
	return jobs.Add(ctx, q, SettleJob, SettleJob, nil, now)
}

// SettleAll does the job. It holds up others who write only when there is something to change.
func (s *Service) SettleAll(ctx context.Context, _ []byte) error {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT DISTINCT company_id FROM messages WHERE published_at IS NOT NULL AND stopped_at IS NULL`)
	companies, err := scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range companies {
		changes, err := unsettled(ctx, s.db.Read, id, s.now())
		if err == nil && len(changes) > 0 {
			err = s.db.Tx(ctx, func(tx *sql.Tx) error { return Settle(ctx, tx, id, s.now()) })
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("company %s: %w", id, err))
		}
	}
	if len(failed) > 0 {
		return errors.Join(failed...)
	}
	return jobs.Again{At: s.now().Add(settleEvery)}
}

// readGets makes sense of who a message was written down for, and whether they still get it.
func readGets(column string) (map[string]bool, error) {
	gets := map[string]bool{}
	return gets, json.Unmarshal([]byte(column), &gets)
}
