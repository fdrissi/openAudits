package checklists

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/validation"
)

// List returns every checklist that somebody has access to, by name, also the ones that were never published and the archived ones.
func (s *Service) List(ctx context.Context, who access.Person) ([]model.ChecklistRow, error) {
	return rows(ctx, s.db.Read, who, "")
}

// rows returns the checklists that somebody has access to, or only the one with this id.
func rows(ctx context.Context, q db.Queryer, who access.Person, id string) ([]model.ChecklistRow, error) {
	sites, args := who.Covered(`a.site_id`, ``)
	covered, more := who.Covered(``, `c.id`)
	args = append(append(args, who.CompanyID, id, id), more...)
	found, err := q.QueryContext(ctx,
		`SELECT c.id, c.name, c.current_version_id IS NOT NULL, coalesce(d.rev > d.published_rev, 0), c.archived_at IS NOT NULL, c.questions,
		   (SELECT count(DISTINCT a.site_id) FROM checklist_versions v JOIN audits a ON a.checklist_version_id = v.id WHERE v.checklist_id = c.id AND a.archived_at IS NULL AND `+sites+`),
		   coalesce(trim(u.first_name || ' ' || u.last_name), ''), c.updated_at
		 FROM checklists c LEFT JOIN checklist_drafts d ON d.checklist_id = c.id LEFT JOIN users u ON u.id = c.updated_by
		 WHERE c.company_id = ? AND (? = '' OR c.id = ?) AND `+covered+` ORDER BY c.name_key, c.id`, args...)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	list := []model.ChecklistRow{}
	for found.Next() {
		var row model.ChecklistRow
		if err := found.Scan(&row.ID, &row.Name, &row.Published, &row.Changed, &row.Archived, &row.Questions, &row.Sites, &row.ChangedBy, &row.ChangedAt); err != nil {
			return nil, err
		}
		list = append(list, row)
	}
	return list, found.Err()
}

// Rename is in force at once, without publishing. A finished report keeps the name that it was made with.
func (s *Service) Rename(ctx context.Context, who access.Person, id, name string) (model.ChecklistName, error) {
	out := model.ChecklistName{Name: oneLine(name)}
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		before, err := open(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before.Name == out.Name {
			return nil
		}
		if err := checkName(ctx, tx, who.CompanyID, id, out.Name); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE checklists SET name = ?1, name_key = fold(?1), updated_by = ?2, updated_at = ?3 WHERE id = ?4`, out.Name, who.ID, db.Time(s.now()), id)
		return err
	})
	return out, err
}

// Archive takes a checklist off the phones, or brings it back. Audits that are under way with it carry on.
func (s *Service) Archive(ctx context.Context, who access.Person, id string, in model.ArchiveChecklist) (model.ChecklistRow, error) {
	var out model.ChecklistRow
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		found, err := rows(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return audits.ErrNotFound
		}
		if out = found[0]; out.Archived == in.Archived {
			return nil
		}
		if name := oneLine(in.Name); name != "" && !in.Archived {
			out.Name = name
		}
		if !in.Archived {
			if err := checkName(ctx, tx, who.CompanyID, id, out.Name); err != nil {
				return err
			}
		}
		out.Archived = in.Archived
		if _, err := tx.ExecContext(ctx, `UPDATE checklists SET archived_at = iif(?1, ?2, NULL), name = ?3, name_key = fold(?3) WHERE id = ?4`, in.Archived, db.Time(s.now()), out.Name, id); err != nil {
			return err
		}
		return schedule.Soon(ctx, tx, s.now())
	})
	return out, err
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func checkName(ctx context.Context, tx *sql.Tx, companyID, id, name string) error {
	if name == "" {
		return refuse("name", "Give the checklist a name.")
	}
	if utf8.RuneCountInString(name) > validation.MaxName {
		return refuse("name", "Use up to 200 characters.")
	}
	taken, err := nameTaken(ctx, tx, companyID, id, name)
	if err == nil && taken {
		err = refuse("name", "Another checklist has this name. Use a different one.")
	}
	return err
}

func nameTaken(ctx context.Context, q db.Queryer, companyID, id, name string) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM checklists WHERE company_id = ? AND name_key = fold(?) AND id <> ? AND archived_at IS NULL)`, companyID, name, id).Scan(&taken)
	return taken, err
}

// freeName puts a number behind a name that is taken.
func freeName(ctx context.Context, q db.Queryer, companyID, name string) (string, error) {
	for n, number := 2, ""; ; n, number = n+1, fmt.Sprintf(" (%d)", n) {
		whole := []rune(name)
		free := strings.TrimSpace(string(whole[:min(len(whole), validation.MaxName-len(number))])) + number
		taken, err := nameTaken(ctx, q, companyID, "", free)
		if err != nil || !taken {
			return free, err
		}
	}
}
