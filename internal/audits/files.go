package audits

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/scoring"
)

// What a file can be. The phone holds the same limits.
const (
	MaxPhotoSize      = 25 << 20
	MaxAttachmentSize = 20 << 20
	maxFiles          = 10 // of each kind, for one question
	maxMarks          = 200
	maxMarkPoints     = 20_000 // for all marks together
	maxMarkText       = 200
	maxSide           = 100_000
)

// DropJob is the kind of job that deletes the stored copies of files that were taken away. Its payload is a
// DropPayload.
const DropJob = "drop-files"

type DropPayload struct {
	CompanyID string   `json:"companyId"`
	FileIDs   []string `json:"fileIds"`
}

// SaveFile keeps what is known about a file, and returns what is stored after it. The bytes come on their own.
func (s *Service) SaveFile(ctx context.Context, who access.Person, id string, d model.FileDetails) (model.FileDetails, error) {
	if !ValidID(id) {
		return d, ErrNotFound
	}
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		var owner string
		var old model.FileDetails
		var marks string
		var archived, isStored bool
		err := tx.QueryRowContext(ctx,
			`SELECT company_id, coalesce(audit_id, ''), `+fileColumns+`, archived_at IS NOT NULL, stored_at IS NOT NULL FROM files WHERE id = ?`, id).
			Scan(append([]any{&owner, &old.AuditID}, append(fileFields(&old, &marks), &archived, &isStored)...)...)
		isNew := errors.Is(err, sql.ErrNoRows)
		if err != nil && !isNew {
			return err
		}
		if !isNew && (owner != who.CompanyID || archived || old.AuditID != d.AuditID || old.QuestionID != d.QuestionID || old.Kind != d.Kind) {
			return ErrNotFound
		}
		stored, err := find(ctx, tx, who, d.AuditID)
		if err != nil {
			return err
		}
		if !isNew && old.Rev >= d.Rev {
			d = old
			return json.Unmarshal([]byte(marks), &d.Marks)
		}
		if stored.closed() {
			return ErrFinished
		}
		if err := allowed(ctx, tx, who, d.AuditID, s.now()); err != nil {
			return err
		}
		if isStored {
			// Its content is there, and that never changes. The size of the picture is known better here.
			if d.SHA256 != old.SHA256 {
				return refuse("sha256", "This file was sent before with another content.")
			}
			d.Name, d.Size, d.Width, d.Height, d.TakenAt = old.Name, old.Size, old.Width, old.Height, old.TakenAt
		}
		content, err := ContentOf(ctx, tx, stored.versionID)
		if err != nil {
			return err
		}
		if q, _ := question(content, d.QuestionID); q == nil {
			return refuse("questionId", "The checklist does not have this question.")
		}
		if err := CheckFile(d); err != nil {
			return err
		}
		if isNew {
			var others int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE audit_id = ? AND question_id = ? AND kind = ? AND archived_at IS NULL`,
				d.AuditID, d.QuestionID, d.Kind).Scan(&others); err != nil {
				return err
			}
			if others >= maxFiles {
				return refuse("questionId", fmt.Sprintf("This question has %d of these already. That is the most it can have.", maxFiles))
			}
		}
		if d.Marks == nil {
			d.Marks = []model.Mark{}
		}
		body, err := json.Marshal(d.Marks)
		if err != nil {
			return err
		}
		now := db.Time(s.now())
		_, err = tx.ExecContext(ctx,
			`INSERT INTO files (id, company_id, kind, audit_id, question_id, name, type, size, sha256, width, height, marks, taken_at, created_by, rev, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT DO UPDATE SET name = excluded.name, size = excluded.size, sha256 = excluded.sha256, width = excluded.width,
			   height = excluded.height, marks = excluded.marks, taken_at = excluded.taken_at, rev = excluded.rev, updated_at = excluded.updated_at`,
			id, who.CompanyID, d.Kind, d.AuditID, d.QuestionID, d.Name, d.Size, d.SHA256, d.Width, d.Height, string(body), d.TakenAt, who.ID, d.Rev, now, now)
		return err
	})
	return d, err
}

// CheckFile checks everything about a file but where it belongs.
func CheckFile(d model.FileDetails) error {
	most, tooBig := MaxPhotoSize, "This photo is too large. Use one of up to 25 MB."
	if d.Kind == model.FileKindAttachment {
		most, tooBig = MaxAttachmentSize, "This file is too large. Use one of up to 20 MB."
	}
	hash, err := hex.DecodeString(d.SHA256)
	_, badTime := db.ParseTime(d.TakenAt)
	switch {
	case d.Kind != model.FileKindPhoto && d.Kind != model.FileKindAttachment:
		return refuse("kind", "Files of this kind cannot be added.")
	case scoring.Blank(d.Name) || utf8.RuneCountInString(d.Name) > 255 || strings.ContainsFunc(d.Name, func(r rune) bool { return r < ' ' || r == '/' || r == '\\' }):
		return refuse("name", "The name of this file cannot be used. Give it another name.")
	case d.Size < 1:
		return refuse("size", "This file is empty.")
	case d.Size > most:
		return refuse("size", tooBig)
	case err != nil || len(hash) != 32 || d.SHA256 != strings.ToLower(d.SHA256):
		return refuse("sha256", "The check number of this file cannot be read.")
	case d.Width < 0 || d.Width > maxSide || d.Height < 0 || d.Height > maxSide:
		return refuse("width", "The size of this photo cannot be read.")
	case !validMarks(d):
		return refuse("marks", "What is drawn on this photo cannot be read.")
	case badTime != nil:
		return refuse("takenAt", "The time of this file cannot be read.")
	case d.Rev < 1:
		return refuse("rev", "The change has no number.")
	}
	return nil
}

func validMarks(d model.FileDetails) bool {
	if d.Kind != model.FileKindPhoto && len(d.Marks) > 0 || len(d.Marks) > maxMarks {
		return false
	}
	points := 0
	for _, m := range d.Marks {
		points += len(m.Points)
		switch m.Kind {
		case model.MarkKindPen:
			if len(m.Points) < 2 || m.Text != "" {
				return false
			}
		case model.MarkKindArrow:
			if len(m.Points) != 2 || m.Text != "" {
				return false
			}
		case model.MarkKindText:
			if len(m.Points) != 1 || scoring.Blank(m.Text) || utf8.RuneCountInString(m.Text) > maxMarkText {
				return false
			}
		default:
			return false
		}
		if !slices.Contains([]model.MarkColour{model.MarkColourRed, model.MarkColourYellow, model.MarkColourWhite, model.MarkColourBlack}, m.Colour) {
			return false
		}
		if slices.ContainsFunc(m.Points, func(p []float64) bool {
			return len(p) != 2 || math.Abs(p[0]) > maxSide || math.Abs(p[1]) > maxSide
		}) {
			return false
		}
	}
	return points <= maxMarkPoints
}

// RemoveFile takes a file of an audit in progress away. Its row stays, archived, and a job deletes the copies.
func (s *Service) RemoveFile(ctx context.Context, who access.Person, id string) error {
	return access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		var auditID string
		var archived bool
		err := tx.QueryRowContext(ctx, `SELECT audit_id, archived_at IS NOT NULL FROM files WHERE id = ? AND company_id = ? AND audit_id IS NOT NULL`, id, who.CompanyID).Scan(&auditID, &archived)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		stored, err := find(ctx, tx, who, auditID)
		switch {
		case err != nil || archived:
			return err
		case stored.closed():
			return ErrFinished
		}
		if err := allowed(ctx, tx, who, auditID, s.now()); err != nil {
			return err
		}
		return DropFiles(ctx, tx, who.CompanyID, []string{id}, s.now())
	})
}

// DropFiles archives files and asks for their copies to be deleted.
func DropFiles(ctx context.Context, tx *sql.Tx, companyID string, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET archived_at = ?, updated_at = ? WHERE id = ?`, db.Time(now), db.Time(now), id); err != nil {
			return err
		}
	}
	return jobs.Add(ctx, tx, DropJob, DropJob+":"+ids[0], DropPayload{companyID, ids}, now)
}

const fileColumns = `kind, question_id, name, size, sha256, width, height, marks, taken_at, rev`

func fileFields(d *model.FileDetails, marks *string) []any {
	return []any{&d.Kind, &d.QuestionID, &d.Name, &d.Size, &d.SHA256, &d.Width, &d.Height, marks, &d.TakenAt, &d.Rev}
}

// storedFile is a file with whether its content has arrived.
type storedFile struct {
	model.AuditFile
	stored bool
}

func filesOf(ctx context.Context, q db.Queryer, auditID string) ([]storedFile, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, type, stored_at IS NOT NULL, `+fileColumns+` FROM files WHERE audit_id = ? AND archived_at IS NULL ORDER BY taken_at, id`, auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []storedFile
	for rows.Next() {
		var f storedFile
		var marks string
		if err := rows.Scan(append([]any{&f.ID, &f.Type, &f.stored}, fileFields(&f.FileDetails, &marks)...)...); err != nil {
			return nil, err
		}
		f.AuditID = auditID
		if err := json.Unmarshal([]byte(marks), &f.Marks); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// File returns one file of this company.
func File(ctx context.Context, q db.Queryer, companyID, id string) (model.AuditFile, error) {
	f := model.AuditFile{ID: id}
	var marks string
	err := q.QueryRowContext(ctx, `SELECT type, coalesce(audit_id, ''), coalesce(action_id, ''), `+fileColumns+` FROM files WHERE id = ? AND company_id = ? AND archived_at IS NULL`, id, companyID).
		Scan(append([]any{&f.Type, &f.AuditID, &f.ActionID}, fileFields(&f.FileDetails, &marks)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal([]byte(marks), &f.Marks)
}
