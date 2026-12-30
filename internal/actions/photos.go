package actions

import (
	"context"
	"database/sql"
	"errors"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// sentBy is the condition for the photos of the fix that this person sent.
func sentBy(who Who) (string, []any) {
	if who.byLink() {
		return `link_email = ?`, []any{who.Email}
	}
	return `created_by = ? AND link_email IS NULL`, []any{who.ID}
}

// SavePhoto keeps what is known about a photo of the fix, and returns what is stored after it. The bytes come on
// their own. Nobody else sees the photo until a step brings it.
func (s *Service) SavePhoto(ctx context.Context, who Who, id string, d model.FileDetails) (model.FileDetails, error) {
	if !audits.ValidID(id) {
		return d, audits.ErrNotFound
	}
	err := s.change(ctx, who, func(tx *sql.Tx, who Who) error {
		a, err := s.find(ctx, tx, who, d.ActionID)
		if err != nil {
			return err
		}
		if !a.May.Fix {
			return ErrNotAllowed
		}
		if d.Kind != model.FileKindPhoto || d.AuditID != "" || d.QuestionID != "" || len(d.Marks) > 0 {
			return refuse("kind", "Only photos can be added to a fix.")
		}
		var known bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM files WHERE id = ?)`, id).Scan(&known); err != nil {
			return err
		}
		if known {
			old, err := s.ownPhoto(ctx, tx, who, d.ActionID, id)
			if err != nil {
				return err
			}
			if old.SHA256 != d.SHA256 {
				return refuse("sha256", "This photo was sent before with another content.")
			}
			d = old.FileDetails
			return nil
		}
		if a.Status == closed {
			return refuse("step", is[closed]+", so nothing can be added to it.")
		}
		if err := audits.CheckFile(d); err != nil {
			return err
		}
		unused, err := s.unused(ctx, tx, who, d.ActionID)
		if err != nil {
			return err
		}
		if over := len(unused) - maxSent + 1; over > 0 {
			// The outbox of a phone can still have the step for its photos. The page of a link forgets its photos with
			// its window, so there the oldest make room.
			if !who.byLink() {
				return refuse("photos", "There are too many photos on their way to this action.")
			}
			if err := audits.DropFiles(ctx, tx, who.CompanyID, unused[:over], s.now()); err != nil {
				return err
			}
		}
		by, email := who.ID, any(nil)
		if who.byLink() {
			by, email = a.giverID, who.Email
		}
		now := db.Time(s.now())
		d.Marks = []model.Mark{}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO files (id, company_id, kind, action_id, question_id, name, type, size, sha256, width, height, marks, taken_at, created_by, link_email, rev, created_at, updated_at)
			 VALUES (?, ?, 'photo', ?, '', ?, '', ?, ?, ?, ?, '[]', ?, ?, ?, ?, ?, ?)`,
			id, who.CompanyID, d.ActionID, d.Name, d.Size, d.SHA256, d.Width, d.Height, d.TakenAt, by, email, d.Rev, now, now)
		return err
	})
	return d, err
}

// OwnPhoto finds a photo of the fix that this person sent to this action, so that its bytes can follow.
func (s *Service) OwnPhoto(ctx context.Context, who Who, actionID, id string) error {
	if _, err := s.find(ctx, s.db.Read, who, actionID); err != nil {
		return err
	}
	_, err := s.ownPhoto(ctx, s.db.Read, who, actionID, id)
	return err
}

func (s *Service) ownPhoto(ctx context.Context, q db.Queryer, who Who, actionID, id string) (model.AuditFile, error) {
	sent, args := sentBy(who)
	var found bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM files WHERE id = ? AND action_id = ? AND company_id = ? AND `+sent+`)`,
		append([]any{id, actionID, who.CompanyID}, args...)...).Scan(&found); err != nil {
		return model.AuditFile{}, err
	}
	if !found {
		return model.AuditFile{}, audits.ErrNotFound
	}
	return audits.File(ctx, q, who.CompanyID, id)
}

// RemovePhoto takes away a photo that no step brought yet.
func (s *Service) RemovePhoto(ctx context.Context, who Who, actionID, id string) error {
	return s.change(ctx, who, func(tx *sql.Tx, who Who) error {
		if _, err := s.find(ctx, tx, who, actionID); err != nil {
			return err
		}
		if _, err := s.ownPhoto(ctx, tx, who, actionID, id); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT event_id IS NOT NULL FROM files WHERE id = ?`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return refuse("photos", "This photo is part of the history already, so it stays.")
		}
		return audits.DropFiles(ctx, tx, who.CompanyID, []string{id}, s.now())
	})
}

// unused returns the photos that this person sent and no step brought yet, the oldest first.
func (s *Service) unused(ctx context.Context, tx *sql.Tx, who Who, actionID string) ([]string, error) {
	sent, args := sentBy(who)
	rows, err := tx.QueryContext(ctx, `SELECT id FROM files WHERE action_id = ? AND company_id = ? AND event_id IS NULL AND archived_at IS NULL AND `+sent+` ORDER BY created_at, rowid`,
		append([]any{actionID, who.CompanyID}, args...)...)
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

// dropUnused takes away the photos that came for a step that was never taken.
func (s *Service) dropUnused(ctx context.Context, tx *sql.Tx, actionID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, company_id FROM files WHERE action_id = ? AND event_id IS NULL AND archived_at IS NULL`, actionID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	var companyID string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &companyID); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return audits.DropFiles(ctx, tx, companyID, ids, s.now())
}

// SeesFile says whether a person who signed in sees a file: one of an audit or an action that they see, or an example
// picture, which everybody of the company sees who has its id.
func (s *Service) SeesFile(ctx context.Context, who Who, id string) error {
	var actionID, auditID, questionID string
	err := s.db.Read.QueryRowContext(ctx, `SELECT coalesce(action_id, ''), coalesce(audit_id, ''), question_id FROM files WHERE id = ? AND company_id = ?`, id, who.CompanyID).
		Scan(&actionID, &auditID, &questionID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return audits.ErrNotFound
	case err != nil:
		return err
	case actionID != "":
		return s.SeesPhoto(ctx, who, actionID, id)
	case auditID == "":
		return nil
	}
	sees, err := audits.Sees(ctx, s.db.Read, who.Person, auditID)
	if err != nil || sees {
		return err
	}
	seen, args := who.seen()
	var actions bool
	if err := s.db.Read.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM files f JOIN actions a ON a.audit_id = f.audit_id AND a.question_id = f.question_id WHERE f.id = ? AND f.kind = 'photo' AND `+seen+`)`,
		append([]any{id}, args...)...).Scan(&actions); err != nil {
		return err
	}
	if !actions {
		return audits.ErrNotFound
	}
	return nil
}

// SeesPhoto says whether this person sees a photo with an action: one of its question, or one of its fix. Somebody
// with a link sees no other photos at all.
func (s *Service) SeesPhoto(ctx context.Context, who Who, actionID, id string) error {
	a, err := s.find(ctx, s.db.Read, who, actionID)
	if err != nil {
		return err
	}
	var found bool
	if err := s.db.Read.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM files WHERE id = ? AND company_id = ? AND kind = 'photo' AND archived_at IS NULL
		   AND (action_id = ? AND event_id IS NOT NULL OR audit_id = ? AND question_id = ?))`, id, who.CompanyID, a.ID, a.auditID, a.questionID).Scan(&found); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.ownPhoto(ctx, s.db.Read, who, actionID, id)
	return err
}

// ActionOf returns the action that a photo of a fix belongs to, or nothing for any other file.
func (s *Service) ActionOf(ctx context.Context, companyID, fileID string) (string, error) {
	var id string
	err := s.db.Read.QueryRowContext(ctx, `SELECT coalesce(action_id, '') FROM files WHERE id = ? AND company_id = ?`, fileID, companyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}
