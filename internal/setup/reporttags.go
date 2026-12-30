package setup

import (
	"context"
	"database/sql"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// maxCode is for a new tag. One that a question had before there were codes can be longer.
const maxCode = 8

// reportTags returns those of every checklist first, and then the ones of each checklist that somebody has access to.
func reportTags(ctx context.Context, q db.Queryer, who access.Person) ([]model.ReportTagRow, error) {
	covered, args := who.Covered(``, `t.checklist_id`)
	rows, err := q.QueryContext(ctx,
		`SELECT t.id, t.archived_at IS NOT NULL, coalesce(t.checklist_id, ''), t.code, t.description FROM report_tags t LEFT JOIN checklists c ON c.id = t.checklist_id
		 WHERE t.company_id = ? AND (t.checklist_id IS NULL OR `+covered+`) ORDER BY c.id IS NOT NULL, c.name_key, c.id, t.code_key, t.id`, append([]any{who.CompanyID}, args...)...)
	return scanAll(rows, err, func(rows *sql.Rows, t *model.ReportTagRow) error {
		return rows.Scan(&t.ID, &t.Archived, &t.ChecklistID, &t.Code, &t.Description)
	})
}

// SaveReportTag adds a tag for questions, or changes its description. The questions hold the code and the checklist
// decides which ones can have it, so neither of them changes any more.
func (s *Service) SaveReportTag(ctx context.Context, who access.Person, id string, t model.ReportTagDetails) (model.SetUp, error) {
	return s.change(ctx, who, one, "report_tags", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		t.Code, t.Description = oneLine(t.Code), oneLine(t.Description)
		r := &audits.Refusal{}
		if isNew {
			if err := checkChecklist(ctx, tx, r, who, t.ChecklistID, "", "tags"); err != nil {
				return err
			}
			if t.Code == "" {
				r.Add("code", "Type a code.")
			}
			checkLength(r, "code", t.Code, maxCode)
			if used, err := codeUsed(ctx, tx, who.CompanyID, id, t.ChecklistID, t.Code); err != nil {
				return err
			} else if used {
				r.Add("code", "This code is already used.")
			}
		} else {
			var before model.ReportTagDetails
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(checklist_id, ''), code FROM report_tags WHERE id = ?`, id).Scan(&before.ChecklistID, &before.Code); err != nil {
				return err
			}
			if err := changesPriority(who, before.ChecklistID); err != nil {
				return err
			}
			if t.ChecklistID != before.ChecklistID {
				r.Add("checklistId", "The checklist of a tag cannot change. Add another tag.")
			}
			if t.Code != before.Code {
				r.Add("code", "A code cannot change. Add another tag.")
			}
		}
		if t.Description == "" {
			r.Add("description", "Type a description.")
		}
		checkLength(r, "description", t.Description, maxName)
		if err := result(r); err != nil {
			return err
		}
		now := db.Time(s.now())
		_, err := tx.ExecContext(ctx,
			`INSERT INTO report_tags (id, company_id, checklist_id, code, code_key, description, created_at, updated_at) VALUES (?, ?, nullif(?, ''), ?, fold(?), ?, ?, ?)
			 ON CONFLICT (id) DO UPDATE SET description = excluded.description, updated_at = excluded.updated_at`,
			id, who.CompanyID, t.ChecklistID, t.Code, t.Code, t.Description, now, now)
		return err
	})
}

// ArchiveReportTag archives a tag or brings it back. The questions that have it keep it.
func (s *Service) ArchiveReportTag(ctx context.Context, who access.Person, id string, archived bool) (model.SetUp, error) {
	return s.change(ctx, who, one, "report_tags", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		if isNew {
			return audits.ErrNotFound
		}
		var checklistID, code string
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(checklist_id, ''), code FROM report_tags WHERE id = ?`, id).Scan(&checklistID, &code); err != nil {
			return err
		}
		if err := changesPriority(who, checklistID); err != nil {
			return err
		}
		if !archived {
			if used, err := codeUsed(ctx, tx, who.CompanyID, id, checklistID, code); err != nil {
				return err
			} else if used {
				return refuse("code", "Another tag has the code "+code+" now. Archive that one first.")
			}
		}
		return setArchived(ctx, tx, "report_tags", id, archived, s.now())
	})
}

// codeUsed says whether another tag in use has this code for a checklist, or for every one. A tag for every checklist
// must differ from those of all of them.
func codeUsed(ctx context.Context, q db.Queryer, companyID, id, checklistID, code string) (bool, error) {
	return has(ctx, q, `SELECT 1 FROM report_tags WHERE company_id = ? AND code_key = fold(?) AND id <> ? AND archived_at IS NULL AND (checklist_id IS NULL OR ?4 IN ('', checklist_id))`, companyID, code, id, checklistID)
}
