package storages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/storage"
	"audit/internal/validation"
)

// testIn leaves room to tidy up within the 30 seconds that a person waits at most.
const testIn = 24 * time.Second

// fields is the order in which the form shows what can be wrong.
var fields = []string{"provider", "name", "endpoint", "region", "bucket", "folder", "keyId", "secret"}

func refuse(field, message string) error {
	return &audits.Refusal{First: message, Fields: map[string]string{field: message}}
}

// List returns the storages of a company, the folder on this computer first, and the last move between them.
func (s *Service) List(ctx context.Context, companyID string) (model.Storages, error) {
	out := model.Storages{}
	holds, err := s.holds(ctx, companyID)
	if err != nil {
		return out, err
	}
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT `+rowColumns+` FROM storages s WHERE (s.company_id IS NULL OR s.company_id = ?) AND s.retired_at IS NULL ORDER BY s.company_id IS NOT NULL, s.created_at, s.id`, companyID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	active := false
	for rows.Next() {
		r, err := scanRow(rows.Scan)
		if err != nil {
			return out, err
		}
		r.Secret = model.PasswordNone
		if r.ID != localID {
			r.Secret = model.PasswordSaved
			if _, err := s.vault.Open(r.secret, companyID, r.ID); err != nil {
				r.Secret = model.PasswordLost
			}
		}
		r.Name = called(r)
		r.Files, r.Bytes = holds[r.ID].files, holds[r.ID].bytes
		active = active || r.Active
		out.Storages = append(out.Storages, r.Storage)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Storages[0].Active = !active // the folder is the one when no other is
	out.Move, err = lastMove(ctx, s.db.Read, companyID)
	return out, err
}

type held struct {
	files int
	bytes int64
}

// holds says how much of a company is in each storage. All copies of a file are in the same one.
func (s *Service) holds(ctx context.Context, companyID string) (map[string]held, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT c.storage_id, count(DISTINCT c.file_id), sum(c.size) FROM file_copies c JOIN files f ON f.id = c.file_id
		 WHERE f.company_id = ? AND (f.archived_at IS NULL OR f.kept = 1) GROUP BY c.storage_id`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]held{}
	for rows.Next() {
		var id string
		var h held
		if err := rows.Scan(&id, &h.files, &h.bytes); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}

// earlier returns the storage that these values would change, or nothing when they are a new one. Where the files
// of a storage are never changes.
func earlier(ctx context.Context, q db.Queryer, companyID, id string, in model.SaveStorage) (*row, error) {
	if !audits.ValidID(id) {
		return nil, audits.ErrNotFound
	}
	var owner string
	err := q.QueryRowContext(ctx, `SELECT coalesce(company_id, '') FROM storages WHERE id = ?`, id).Scan(&owner)
	if err == nil {
		r, err := find(ctx, q, companyID, id)
		switch {
		case err != nil:
			return nil, err
		case r.retired:
			return nil, audits.ErrNotFound
		case r.Provider != in.Provider || r.StoragePlace != in.StoragePlace:
			return nil, refuse("endpoint", "Files are kept at this place, so it cannot change. Add another storage instead.")
		}
		return &r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var taken bool
	err = q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM storages WHERE company_id = ? AND retired_at IS NULL
		 AND settings ->> 'endpoint' = ? AND settings ->> 'bucket' = ? AND settings ->> 'folder' = ?)`, companyID, in.Endpoint, in.Bucket, in.Folder).Scan(&taken)
	if err == nil && taken {
		err = refuse("bucket", "This bucket is in the list already. Edit it there to give it another key.")
	}
	return nil, err
}

// tried checks what was typed and tries it out with a small file. It returns the values as they were tried, with
// the secret key.
func (s *Service) tried(ctx context.Context, companyID, id string, in model.SaveStorage) (model.SaveStorage, error) {
	in = validation.CleanStorage(in)
	old, err := earlier(ctx, s.db.Read, companyID, id, in)
	var refusal *audits.Refusal
	if err != nil && !errors.As(err, &refusal) {
		return in, err
	}
	// The saved secret is used only with its own key ID.
	saved := ""
	if old != nil && old.KeyID == in.KeyID {
		saved, _ = s.vault.Open(old.secret, companyID, id) // one that is lost has to be typed again
	}
	problems := validation.StorageProblems(in, saved != "")
	for _, field := range fields {
		if problems[field] != "" {
			return in, &audits.Refusal{First: problems[field], Fields: problems}
		}
	}
	if err != nil {
		return in, err
	}
	if in.Secret == "" {
		in.Secret = saved
	}
	if in.Name == "" {
		in.Name = validation.StorageNames[in.Provider] + ", " + in.Bucket
	}
	return in, s.try(ctx, in.Provider, s.bucket(in.StoragePlace, in.KeyID, in.Secret))
}

// blames is the field of the form that is most likely wrong.
var blames = map[storage.Kind]string{
	storage.WrongKey: "secret", storage.NoBucket: "bucket", storage.WrongRegion: "region", storage.NoAnswer: "endpoint", storage.BadCertificate: "endpoint",
	storage.Denied: "keyId", storage.Lost: "secret",
}

// try writes, reads and deletes a small file, and refuses with the step that failed.
func (s *Service) try(ctx context.Context, provider model.StorageProvider, at storage.Storage) error {
	ctx, cancel := context.WithTimeout(ctx, testIn)
	defer cancel()
	err := storage.Check(ctx, at)
	var problem *storage.Problem
	if errors.As(err, &problem) {
		s.log.Warn("a storage was tested and does not work", "problem", problem)
		reason := problem.Reason()
		if problem.Kind == storage.WrongKey && provider == model.StorageProviderBackblaze {
			reason += " The master app key of Backblaze does not work, so make another app key."
		}
		out := &audits.Refusal{First: string(problem.Step) + " did not work. " + reason, Fields: map[string]string{}}
		if field := blames[problem.Kind]; field != "" {
			out.Fields[field] = reason
		}
		return out
	}
	return err
}

// Test tries out what was typed, and saves nothing.
func (s *Service) Test(ctx context.Context, companyID, id string, in model.SaveStorage) error {
	_, err := s.tried(ctx, companyID, id, in)
	return err
}

// Save tries out what was typed and keeps it only when that works. New files go to a new storage from then on. One
// that exists can get another name and key, and stays in use or not as it was.
func (s *Service) Save(ctx context.Context, companyID, id string, in model.SaveStorage) (model.Storages, error) {
	in, err := s.tried(ctx, companyID, id, in)
	if err != nil {
		return model.Storages{}, err
	}
	kept, err := json.Marshal(settings{in.StoragePlace, in.KeyID})
	if err != nil {
		return model.Storages{}, err
	}
	secret := s.vault.Seal(in.Secret, companyID, id)
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		// Once more, because the test took a while.
		old, err := earlier(ctx, tx, companyID, id, in)
		if err != nil {
			return err
		}
		if old != nil {
			_, err := tx.ExecContext(ctx, `UPDATE storages SET name = ?, settings = ?, secret = ? WHERE id = ?`, in.Name, string(kept), secret, id)
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO storages (id, company_id, provider, name, settings, secret, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, companyID, in.Provider, in.Name, string(kept), secret, db.Time(s.now())); err != nil {
			return err
		}
		return s.activate(ctx, tx, companyID, id)
	})
	if err != nil {
		return model.Storages{}, err
	}
	return s.List(ctx, companyID)
}

// Use has new files go to a storage that is in the list, after a test. The files that are there stay where they are.
func (s *Service) Use(ctx context.Context, companyID, id string) (model.Storages, error) {
	old, err := find(ctx, s.db.Read, companyID, id)
	if err != nil {
		return model.Storages{}, err
	}
	at, err := s.open(ctx, s.db.Read, companyID, id)
	var problem *storage.Problem
	if errors.As(err, &problem) {
		err = refuse("secret", problem.Reason())
	}
	if err == nil {
		err = s.try(ctx, old.Provider, at)
	}
	if err != nil {
		return model.Storages{}, err
	}
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		r, err := find(ctx, tx, companyID, id)
		if err != nil {
			return err
		}
		if r.retired {
			return audits.ErrNotFound
		}
		return s.activate(ctx, tx, companyID, id)
	})
	if err != nil {
		return model.Storages{}, err
	}
	return s.List(ctx, companyID)
}

// activate has new files go to a storage. A move to the one before it ends, because files only move to where the
// new ones go.
func (s *Service) activate(ctx context.Context, tx *sql.Tx, companyID, id string) error {
	before, err := Active(ctx, tx, companyID)
	if err != nil || before == id {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE storages SET active = 0 WHERE company_id = ? AND active = 1`, companyID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE storages SET active = 1 WHERE id = ? AND company_id = ?`, id, companyID); err != nil {
		return err
	}
	return s.stop(ctx, tx, companyID, "It stopped because new photos go to another storage now.")
}

// Remove takes a storage without files out of the list, with its secret key. What the provider has stays there.
func (s *Service) Remove(ctx context.Context, companyID, id string) (model.Storages, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		r, err := find(ctx, tx, companyID, id)
		if err != nil || r.retired {
			return err
		}
		if r.ID == localID {
			return refuse("id", "The storage on this computer cannot be removed.")
		}
		if r.Active {
			return refuse("id", "New photos go to this storage. Use another one before you remove it.")
		}
		var files, copies, late, moving bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM file_copies c JOIN files f ON f.id = c.file_id WHERE c.storage_id = ?1 AND (f.archived_at IS NULL OR f.kept = 1)),
			        EXISTS (SELECT 1 FROM file_copies WHERE storage_id = ?1),
			        EXISTS (SELECT 1 FROM jobs WHERE kind = ?2 AND done_at IS NULL AND payload ->> 'storageId' = ?1),
			        EXISTS (SELECT 1 FROM storage_moves WHERE company_id = ?3 AND status = 'running' AND ?1 IN (from_id, to_id))`, id, dropJob, companyID).
			Scan(&files, &copies, &late, &moving); err != nil {
			return err
		}
		switch {
		case files:
			return refuse("id", "This storage still has files. Move them first.")
		case moving:
			return refuse("id", "Photos are being moved from this storage. Wait until that is done, or stop it.")
		case copies, late:
			return refuse("id", "Removed photos are still being deleted from this storage. Try again later.")
		}
		_, err = tx.ExecContext(ctx, `UPDATE storages SET retired_at = ?, secret = NULL, settings = '{}' WHERE id = ?`, db.Time(s.now()), id)
		return err
	})
	if err != nil {
		return model.Storages{}, err
	}
	return s.List(ctx, companyID)
}
