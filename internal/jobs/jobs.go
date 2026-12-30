// Package jobs runs the work that nobody should wait for, such as making a PDF. The jobs are kept in the
// database, so they survive a restart, and one that fails is tried again later.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"

	"audit/internal/db"
)

// Handler does one job. A job can run twice, so it must do no harm the second time.
type Handler func(ctx context.Context, payload []byte) error

// Again is what a handler returns to be called once more at a time of its own choice, without that being a failure.
type Again struct{ At time.Time }

func (a Again) Error() string { return "again at " + db.Time(a.At) }

// longest is how long one job may take, unless its kind says otherwise.
const longest = 2 * time.Minute

// waits is how long a job waits after each failure. The last one repeats.
var waits = []time.Duration{2 * time.Second, 10 * time.Second, time.Minute, 5 * time.Minute, time.Hour}

type Queue struct {
	db       *db.DB
	log      *slog.Logger
	now      func() time.Time
	handlers map[string]Handler
	longest  map[string]time.Duration
	wake     map[string]chan struct{}
}

func New(database *db.DB, log *slog.Logger, now func() time.Time) *Queue {
	return &Queue{db: database, log: log, now: now, handlers: map[string]Handler{}, longest: map[string]time.Duration{}, wake: map[string]chan struct{}{}}
}

// Handle names what does the jobs of one kind. Call it before Run.
func (q *Queue) Handle(kind string, h Handler) {
	q.HandleFor(kind, longest, h)
}

// HandleFor is Handle for jobs that may take longer, or have to be quicker.
func (q *Queue) HandleFor(kind string, longest time.Duration, h Handler) {
	q.handlers[kind] = h
	q.longest[kind] = longest
	q.wake[kind] = make(chan struct{}, 1)
}

// Add queues a job. The same key again changes nothing while that job waits, and runs it again once it is done.
func Add(ctx context.Context, tx db.Queryer, kind, key string, payload any, now time.Time) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET payload = excluded.payload, run_at = excluded.run_at, attempts = 0, last_error = '', done_at = NULL
		 WHERE done_at IS NOT NULL`,
		uuid.Must(uuid.NewV7()).String(), kind, key, string(body), db.Time(now), db.Time(now))
	return err
}

// Cancel takes back a job that waits, and says whether there was one.
func Cancel(ctx context.Context, tx db.Queryer, key string) (bool, error) {
	result, err := tx.ExecContext(ctx, `DELETE FROM jobs WHERE key = ? AND done_at IS NULL`, key)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// Redo runs a job again that is done, as it was asked for, and says whether there was one.
func Redo(ctx context.Context, tx db.Queryer, key string, now time.Time) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET run_at = ?, attempts = 0, last_error = '', done_at = NULL WHERE key = ? AND done_at IS NOT NULL`, db.Time(now), key)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// Hurry makes a job that waits due at a time that may be earlier.
func Hurry(ctx context.Context, tx db.Queryer, key string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE jobs SET run_at = ? WHERE key = ? AND done_at IS NULL`, db.Time(at), key)
	return err
}

// State says how often a waiting job has failed and when it runs next. waiting is false when it is done or
// was never asked for.
func State(ctx context.Context, q db.Queryer, key string) (waiting bool, failures int, next time.Time, err error) {
	var runAt string
	err = q.QueryRowContext(ctx, `SELECT attempts, run_at FROM jobs WHERE key = ? AND done_at IS NULL`, key).Scan(&failures, &runAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, 0, time.Time{}, nil
	}
	if err != nil {
		return false, 0, time.Time{}, err
	}
	next, err = db.ParseTime(runAt)
	return true, failures, next, err
}

// Wake makes the queue look for work now instead of at its next round.
func (q *Queue) Wake() {
	for _, wake := range q.wake {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// Run does jobs until ctx ends, one at a time of each kind, and returns when the last one has stopped.
func (q *Queue) Run(ctx context.Context) {
	var loops sync.WaitGroup
	for kind := range q.handlers {
		loops.Go(func() { q.loop(ctx, kind) })
	}
	loops.Wait()
}

func (q *Queue) loop(ctx context.Context, kind string) {
	for ctx.Err() == nil {
		wait, err := q.runDue(ctx, kind)
		if err != nil && ctx.Err() == nil {
			q.log.Error("jobs", "kind", kind, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-q.wake[kind]:
		case <-time.After(wait):
		}
	}
}

// RunDue does every job that is due now, and returns when none is left.
func (q *Queue) RunDue(ctx context.Context) error {
	for kind := range q.handlers {
		if _, err := q.runDue(ctx, kind); err != nil {
			return err
		}
	}
	return nil
}

// runDue does the due jobs of one kind and says how long to wait before looking again.
func (q *Queue) runDue(ctx context.Context, kind string) (time.Duration, error) {
	const round = time.Minute
	for {
		var id, payload, runAt string
		var attempts int
		err := q.db.Read.QueryRowContext(ctx,
			`SELECT id, payload, attempts, run_at FROM jobs WHERE kind = ? AND done_at IS NULL ORDER BY run_at, id LIMIT 1`, kind).
			Scan(&id, &payload, &attempts, &runAt)
		if errors.Is(err, sql.ErrNoRows) {
			return round, nil
		}
		if err != nil {
			return round, err
		}
		next, err := db.ParseTime(runAt)
		if err != nil {
			return round, err
		}
		if wait := next.Sub(q.now()); wait > 0 {
			return min(wait, round), nil
		}

		failure := q.run(ctx, kind, []byte(payload))
		if ctx.Err() != nil {
			return round, ctx.Err() // the app is stopping: the job runs again after the next start
		}
		var again Again
		if failure == nil {
			_, err = q.db.Write.ExecContext(ctx, `UPDATE jobs SET done_at = ?, last_error = '' WHERE id = ?`, db.Time(q.now()), id)
		} else if errors.As(failure, &again) {
			// Somebody may have hurried it while it ran. Then it is due already.
			_, err = q.db.Write.ExecContext(ctx, `UPDATE jobs SET attempts = 0, last_error = '', run_at = iif(run_at = ?, ?, run_at) WHERE id = ?`, runAt, db.Time(again.At), id)
		} else {
			q.log.Error("job failed", "kind", kind, "id", id, "attempt", attempts+1, "error", failure)
			next := q.now().Add(waits[min(attempts, len(waits)-1)])
			_, err = q.db.Write.ExecContext(ctx, `UPDATE jobs SET attempts = attempts + 1, last_error = ?, run_at = ? WHERE id = ?`,
				failure.Error(), db.Time(next), id)
		}
		if err != nil {
			return round, err
		}
	}
}

func (q *Queue) run(ctx context.Context, kind string, payload []byte) (err error) {
	ctx, cancel := context.WithTimeout(ctx, q.longest[kind])
	defer cancel()
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("crash: %v\n%s", crash, debug.Stack())
		}
	}()
	return q.handlers[kind](ctx, payload)
}
