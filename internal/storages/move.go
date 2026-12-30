package storages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"time"

	"github.com/google/uuid"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/storage"
)

// moveJob copies files from one storage to another.
const moveJob = "move-files"

const (
	// moveAtOnce is how many files are looked up together.
	moveAtOnce = 50
	// moveFor is how long the job works before it lets another one of its kind go first.
	moveFor = time.Minute
	// moveWait is how long the move waits for a storage that does not answer.
	moveWait = 30 * time.Second
	// inARow is after how many files that fail one after the other the move stops: it is not the files then.
	inARow = 5
	// showFailures is how many files that failed the page lists.
	showFailures = 50
)

type movePayload struct {
	CompanyID string `json:"companyId"`
	Run       string `json:"run"`
}

// movable are the files that are still to be moved. Files that failed wait until the owner starts the move again.
const movable = `FROM file_copies c JOIN files f ON f.id = c.file_id
	WHERE c.storage_id = ? AND f.company_id = ? AND (f.archived_at IS NULL OR f.kept = 1)
	AND NOT EXISTS (SELECT 1 FROM storage_move_failures x WHERE x.company_id = f.company_id AND x.file_id = f.id)`

type moveRow struct {
	from, to, run string
	status        model.MoveStatus
	reason        string
	moved         int
}

func readMove(ctx context.Context, q db.Queryer, companyID string) (*moveRow, error) {
	var m moveRow
	err := q.QueryRowContext(ctx, `SELECT from_id, to_id, run, status, reason, moved FROM storage_moves WHERE company_id = ?`, companyID).
		Scan(&m.from, &m.to, &m.run, &m.status, &m.reason, &m.moved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &m, err
}

func lastMove(ctx context.Context, q db.Queryer, companyID string) (*model.StorageMove, error) {
	m, err := readMove(ctx, q, companyID)
	if err != nil || m == nil {
		return nil, err
	}
	out := &model.StorageMove{FromID: m.from, ToID: m.to, Status: m.status, Reason: m.reason, Moved: m.moved, Failures: []model.MoveFailure{}}
	rows, err := q.QueryContext(ctx,
		`SELECT f.id, coalesce(f.audit_id, ''), f.name, x.reason, count(*) OVER () FROM storage_move_failures x JOIN files f ON f.id = x.file_id
		 WHERE x.company_id = ? AND (f.archived_at IS NULL OR f.kept = 1) ORDER BY f.id LIMIT ?`, companyID, showFailures)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var failure model.MoveFailure
		if err := rows.Scan(&failure.FileID, &failure.AuditID, &failure.Name, &failure.Reason, &out.Failed); err != nil {
			return nil, err
		}
		out.Failures = append(out.Failures, failure)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	left := 0
	if m.status != model.MoveStatusDone {
		if err := q.QueryRowContext(ctx, `SELECT count(DISTINCT c.file_id) `+movable, m.from, companyID).Scan(&left); err != nil {
			return nil, err
		}
	}
	out.Total = out.Moved + left + out.Failed
	return out, nil
}

// StartMove has the files of one storage copied to the active one, or carries on with that. A second time it changes
// nothing while the first is at work.
func (s *Service) StartMove(ctx context.Context, companyID, fromID string) (model.Storages, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		r, err := find(ctx, tx, companyID, fromID)
		if err != nil {
			return err
		}
		if r.retired {
			return audits.ErrNotFound
		}
		toID, err := Active(ctx, tx, companyID)
		if err != nil {
			return err
		}
		if toID == fromID {
			return refuse("fromId", "New photos go to this storage already. Choose the one to move photos from.")
		}
		last, err := readMove(ctx, tx, companyID)
		if err != nil {
			return err
		}
		same := last != nil && last.from == fromID && last.to == toID
		moved := 0
		switch {
		case same && last.status == model.MoveStatusRunning:
			return nil
		case last != nil && last.status == model.MoveStatusRunning:
			return refuse("fromId", "Photos of another storage are being moved. Wait until that is done, or stop it.")
		case same && last.status == model.MoveStatusStopped:
			moved = last.moved // it carries on after the files that failed, so that they cannot stop it again
		default:
			// The files that failed get another try.
			if _, err := tx.ExecContext(ctx, `DELETE FROM storage_move_failures WHERE company_id = ?`, companyID); err != nil {
				return err
			}
			var left bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 `+movable+`)`, fromID, companyID).Scan(&left); err != nil || (same && !left) {
				return err
			}
		}
		run, at := uuid.NewString(), s.now()
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO storage_moves (company_id, run, from_id, to_id, status, moved, started_at, updated_at) VALUES (?, ?, ?, ?, 'running', ?, ?, ?)`,
			companyID, run, fromID, toID, moved, db.Time(at), db.Time(at)); err != nil {
			return err
		}
		return jobs.Add(ctx, tx, moveJob, moveJob+":"+run, movePayload{companyID, run}, at)
	})
	if err != nil {
		return model.Storages{}, err
	}
	if s.queue != nil {
		s.queue.Wake()
	}
	return s.List(ctx, companyID)
}

// StopMove stops the move. What was moved stays moved, and it can carry on later.
func (s *Service) StopMove(ctx context.Context, companyID string) (model.Storages, error) {
	if err := s.db.Tx(ctx, func(tx *sql.Tx) error { return s.stop(ctx, tx, companyID, "") }); err != nil {
		return model.Storages{}, err
	}
	return s.List(ctx, companyID)
}

func (s *Service) stop(ctx context.Context, q db.Queryer, companyID, reason string) error {
	_, err := q.ExecContext(ctx, `UPDATE storage_moves SET status = 'stopped', reason = ?, updated_at = ? WHERE company_id = ? AND status = 'running'`,
		reason, db.Time(s.now()), companyID)
	return err
}

// move is the job. It takes the files that are still in the old storage, so it carries on where it was after a
// restart, and a file that is moved is never moved twice.
func (s *Service) move(ctx context.Context, payload []byte) error {
	var p movePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	until, failed := time.Now().Add(moveFor), 0
	for {
		m, err := readMove(ctx, s.db.Read, p.CompanyID)
		if err != nil {
			return err
		}
		if m == nil || m.run != p.Run || m.status != model.MoveStatusRunning {
			return nil
		}
		files, err := s.next(ctx, m.from, p.CompanyID)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return s.end(ctx, p, model.MoveStatusDone, "")
		}
		for _, id := range files {
			if time.Now().After(until) {
				return jobs.Again{At: s.now()}
			}
			err := s.moveFile(ctx, p, m, id)
			var broken *trouble
			switch {
			case err == nil:
				failed = 0
			case errors.Is(err, errStopped):
				return nil
			case !errors.As(err, &broken):
				return err
			case broken.waits:
				if err := s.say(ctx, p, broken.reason); err != nil {
					return err
				}
				return jobs.Again{At: s.now().Add(moveWait)}
			default:
				s.log.Warn("a file could not be moved to another storage", "file", id, "error", err)
				if broken.stops {
					return s.end(ctx, p, model.MoveStatusStopped, broken.reason)
				}
				if err := s.note(ctx, p, id, broken.reason); err != nil {
					return err
				}
				if failed++; failed == inARow {
					return s.end(ctx, p, model.MoveStatusStopped, broken.reason)
				}
			}
		}
	}
}

// next returns some of the files that are still to be moved.
func (s *Service) next(ctx context.Context, fromID, companyID string) ([]string, error) {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT DISTINCT c.file_id `+movable+` ORDER BY c.file_id LIMIT ?`, fromID, companyID, moveAtOnce)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

var (
	// errStopped means that the move ended while a file was on its way.
	errStopped = errors.New("the move has ended")
	// errGone means that a file was taken away while it was on its way.
	errGone = errors.New("the file is not there any more")
)

// trouble is why a file could not be moved.
type trouble struct {
	error
	reason string
	// waits is for a storage that does not answer, stops for one that takes nothing until the owner does something.
	waits, stops bool
}

func (t *trouble) Unwrap() error { return t.error }

// troubleWith says what an error of the storage with this name means for the move.
func troubleWith(name string, err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return &trouble{error: err, reason: "The file is not in " + name + " any more."}
	}
	var problem *storage.Problem
	var disk *fs.PathError
	if errors.As(err, &disk) {
		return &trouble{error: err, reason: name + ": the folder of the files cannot be read or written. Check the disk of the server.", stops: true}
	}
	if !errors.As(err, &problem) {
		return err
	}
	out := &trouble{error: err, reason: name + ": " + problem.Reason()}
	switch problem.Kind {
	case storage.NoAnswer:
		out.waits = true
	case storage.WrongKey, storage.NoBucket, storage.WrongRegion, storage.BadCertificate, storage.WrongClock, storage.Lost:
		out.stops = true
	case storage.Denied:
		out.stops = problem.Step == storage.Writing
	case storage.Changed:
		out.reason = "What came back from " + name + " is not what was stored there."
	}
	return out
}

// moveFile copies one file with all its sizes, and then has the database point to the new copies. The old ones stay.
func (s *Service) moveFile(ctx context.Context, p movePayload, m *moveRow, id string) error {
	source, err := find(ctx, s.db.Read, p.CompanyID, m.from)
	if err != nil {
		return err
	}
	target, err := find(ctx, s.db.Read, p.CompanyID, m.to)
	if err != nil {
		return err
	}
	from, err := s.open(ctx, s.db.Read, p.CompanyID, m.from)
	if err != nil {
		return troubleWith(called(source), err)
	}
	old, err := s.copies(ctx, m.from, id)
	if err != nil {
		return err
	}
	var copies []Incoming
	for _, c := range old {
		file, err := s.fetch(ctx, from, c)
		if err != nil {
			return troubleWith(called(source), err)
		}
		defer file.Close()
		to := c
		to.Key = Key(id, c.Name, extension(c.Key))
		copies = append(copies, Incoming{to, file})
	}
	err = s.Put(ctx, p.CompanyID, m.to, copies, true, func(tx *sql.Tx) error {
		if now, err := readMove(ctx, tx, p.CompanyID); err != nil || now.run != p.Run || now.status != model.MoveStatusRunning {
			return errors.Join(err, errStopped)
		}
		for i, c := range copies {
			// Only a copy that is still the one that was read, of a file that is still there.
			result, err := tx.ExecContext(ctx,
				`UPDATE file_copies SET storage_id = ?, key = ? WHERE file_id = ? AND copy = ? AND storage_id = ? AND key = ?
				 AND EXISTS (SELECT 1 FROM files WHERE id = file_id AND (archived_at IS NULL OR kept = 1))`, m.to, c.Key, id, c.Name, m.from, old[i].Key)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n == 0 {
				return errors.Join(err, errGone)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE files SET storage_id = ? WHERE id = ?`, m.to, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE storage_moves SET moved = moved + 1, reason = '', updated_at = ? WHERE company_id = ?`, db.Time(s.now()), p.CompanyID)
		return err
	})
	if errors.Is(err, errGone) {
		return nil
	}
	return troubleWith(called(target), err)
}

func called(r row) string {
	if r.ID == localID {
		return "This computer"
	}
	return r.Name
}

func (s *Service) copies(ctx context.Context, storageID, fileID string) ([]Copy, error) {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT copy, key, type, size, sha256 FROM file_copies WHERE storage_id = ? AND file_id = ?`, storageID, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Copy
	for rows.Next() {
		var c Copy
		if err := rows.Scan(&c.Name, &c.Key, &c.Type, &c.Size, &c.SHA256); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func extension(key string) string { return key[strings.LastIndexByte(key, '.')+1:] }

// say, note and end change the move only while it is still the one that this job is for.
func (s *Service) say(ctx context.Context, p movePayload, reason string) error {
	return s.end(ctx, p, model.MoveStatusRunning, reason)
}

func (s *Service) end(ctx context.Context, p movePayload, status model.MoveStatus, reason string) error {
	_, err := s.db.Write.ExecContext(ctx, `UPDATE storage_moves SET status = ?, reason = ?, updated_at = ? WHERE company_id = ? AND run = ? AND status = 'running'`,
		status, reason, db.Time(s.now()), p.CompanyID, p.Run)
	return err
}

func (s *Service) note(ctx context.Context, p movePayload, fileID, reason string) error {
	_, err := s.db.Write.ExecContext(ctx,
		`INSERT OR REPLACE INTO storage_move_failures (company_id, file_id, reason) SELECT company_id, ?, ? FROM storage_moves WHERE company_id = ? AND run = ?`,
		fileID, reason, p.CompanyID, p.Run)
	return err
}
