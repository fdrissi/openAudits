package setup

import (
	"context"
	"database/sql"
	"slices"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
)

// maxDays is the longest time that a priority can give.
const maxDays = 365

var colours = []model.PriorityColour{model.PriorityColourRed, model.PriorityColourAmber, model.PriorityColourBlue, model.PriorityColourGreen, model.PriorityColourGrey}

// priorities returns those of every checklist first, and then the ones of each checklist that somebody has access to.
func priorities(ctx context.Context, q db.Queryer, who access.Person) ([]model.PriorityRow, error) {
	covered, args := who.Covered(``, `p.checklist_id`)
	rows, err := q.QueryContext(ctx,
		`SELECT p.id, p.archived_at IS NOT NULL, coalesce(p.checklist_id, ''), p.name, coalesce(p.department_id, ''), p.due_in_days, p.colour, p.is_default
		 FROM priorities p LEFT JOIN checklists c ON c.id = p.checklist_id
		 WHERE p.company_id = ? AND (p.checklist_id IS NULL OR `+covered+`) ORDER BY c.id IS NOT NULL, c.name_key, c.id, p.due_in_days, p.place, p.id`, append([]any{who.CompanyID}, args...)...)
	return scanAll(rows, err, func(rows *sql.Rows, p *model.PriorityRow) error {
		return rows.Scan(&p.ID, &p.Archived, &p.ChecklistID, &p.Name, &p.DepartmentID, &p.DueInDays, &p.Colour, &p.IsDefault)
	})
}

func checklistChoices(ctx context.Context, q db.Queryer, who access.Person) ([]model.ChecklistChoice, error) {
	covered, args := who.Covered(``, `id`)
	rows, err := q.QueryContext(ctx, `SELECT id, name, archived_at IS NOT NULL FROM checklists WHERE company_id = ? AND `+covered+` ORDER BY name_key, id`, append([]any{who.CompanyID}, args...)...)
	return scanAll(rows, err, func(rows *sql.Rows, c *model.ChecklistChoice) error { return rows.Scan(&c.ID, &c.Name, &c.Archived) })
}

// SavePriority adds a priority or changes one. A new default takes over from the one before. The actions that have
// the priority already keep what it was when they got it.
func (s *Service) SavePriority(ctx context.Context, who access.Person, id string, p model.PriorityDetails) (model.SetUp, error) {
	return s.change(ctx, who, one, "priorities", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		var before model.PriorityDetails
		archived := false
		if !isNew {
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(checklist_id, ''), coalesce(department_id, ''), archived_at IS NOT NULL FROM priorities WHERE id = ?`, id).
				Scan(&before.ChecklistID, &before.DepartmentID, &archived); err != nil {
				return err
			}
			if err := changesPriority(who, before.ChecklistID); err != nil {
				return err
			}
		}
		p.Name = oneLine(p.Name)
		r := &audits.Refusal{}
		for _, choice := range []struct{ field, table, id, before, message string }{
			{"checklistId", "checklists", p.ChecklistID, before.ChecklistID, "Choose a checklist from the list."},
			{"departmentId", "departments", p.DepartmentID, before.DepartmentID, "Choose a department from the list."},
		} {
			if choice.id == "" {
				continue
			}
			ok, err := usable(ctx, tx, choice.table, who.CompanyID, choice.id, choice.before)
			if err != nil {
				return err
			}
			if !ok {
				r.Add(choice.field, choice.message)
			}
		}
		switch changesPriority(who, p.ChecklistID) {
		case audits.ErrNotFound:
			r.Add("checklistId", "Choose a checklist from the list.")
		case access.ErrNotAllowed:
			r.Add("checklistId", "Choose one checklist. Only somebody with access to everything can change the priorities for all of them.")
		}
		if p.DepartmentID != before.DepartmentID {
			shown, args := companies.Shown(who)
			ok, err := has(ctx, tx, `SELECT 1 FROM departments d WHERE d.id = ? AND `+shown, append([]any{p.DepartmentID}, args...)...)
			if err != nil {
				return err
			}
			if !ok && p.DepartmentID != "" {
				r.Add("departmentId", "Choose a department from the list.")
			}
		}
		checkName(r, "name", p.Name)
		if !archived {
			taken, err := priorityTaken(ctx, tx, who.CompanyID, id, p.ChecklistID, p.Name)
			if err != nil {
				return err
			}
			if taken {
				r.Add("name", "This checklist already has this priority.")
			}
			if p.ChecklistID != "" || p.DepartmentID != "" {
				if err := checkOneLeft(ctx, tx, r, who.CompanyID, id); err != nil {
					return err
				}
			}
		}
		if p.DueInDays < 0 || p.DueInDays > maxDays {
			r.Add("dueInDays", "Type a whole number from 0 to 365.")
		}
		if !slices.Contains(colours, p.Colour) {
			r.Add("colour", "Choose a colour.")
		}
		if err := result(r); err != nil {
			return err
		}

		now := db.Time(s.now())
		p.IsDefault = p.IsDefault && !archived
		if p.IsDefault {
			if _, err := tx.ExecContext(ctx, `UPDATE priorities SET is_default = 0, updated_at = ? WHERE company_id = ? AND coalesce(checklist_id, '') = ? AND is_default = 1 AND id <> ?`,
				now, who.CompanyID, p.ChecklistID, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO priorities (id, company_id, checklist_id, name, name_key, department_id, due_in_days, colour, is_default, place, created_at, updated_at)
			 SELECT ?, ?2, nullif(?, ''), ?, fold(?), nullif(?, ''), ?, ?, ?, coalesce(max(place), 0) + 1, ?, ? FROM priorities WHERE company_id = ?2
			 ON CONFLICT (id) DO UPDATE SET checklist_id = excluded.checklist_id, name = excluded.name, name_key = excluded.name_key, department_id = excluded.department_id,
			   due_in_days = excluded.due_in_days, colour = excluded.colour, is_default = excluded.is_default, updated_at = excluded.updated_at`,
			id, who.CompanyID, p.ChecklistID, p.Name, p.Name, p.DepartmentID, p.DueInDays, p.Colour, p.IsDefault, now, now)
		return err
	})
}

// changesPriority says why somebody may not change the priorities of a checklist, or of all of them when it is empty.
func changesPriority(who access.Person, checklistID string) error {
	switch {
	case checklistID == "" && !who.May(model.MayEverywhere):
		return access.ErrNotAllowed
	case checklistID != "" && !who.Covers(access.Thing{Checklist: checklistID}):
		return audits.ErrNotFound
	}
	return nil
}

func priorityTaken(ctx context.Context, q db.Queryer, companyID, id, checklistID, name string) (bool, error) {
	return has(ctx, q, `SELECT 1 FROM priorities WHERE company_id = ? AND coalesce(checklist_id, '') = ? AND name_key = fold(?) AND id <> ? AND archived_at IS NULL`, companyID, checklistID, name, id)
}

// checkOneLeft refuses to take away the last priority for every checklist and every department, because a new action
// must always have one to choose.
func checkOneLeft(ctx context.Context, q db.Queryer, r *audits.Refusal, companyID, id string) error {
	const all = `SELECT 1 FROM priorities WHERE company_id = ? AND checklist_id IS NULL AND department_id IS NULL AND archived_at IS NULL AND id `
	wasOne, err := has(ctx, q, all+`= ?`, companyID, id)
	if err != nil || !wasOne {
		return err
	}
	others, err := has(ctx, q, all+`<> ?`, companyID, id)
	if err == nil && !others {
		r.Add("checklistId", "This is the last priority for every checklist and department. Add another one first.")
	}
	return err
}

// ArchivePriority archives a priority or brings it back. The actions that have it keep it, and a phone that chose it
// while it was offline can still send it.
func (s *Service) ArchivePriority(ctx context.Context, who access.Person, id string, archived bool) (model.SetUp, error) {
	return s.change(ctx, who, one, "priorities", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		if isNew {
			return audits.ErrNotFound
		}
		var checklistID, name string
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(checklist_id, ''), name FROM priorities WHERE id = ?`, id).Scan(&checklistID, &name); err != nil {
			return err
		}
		if err := changesPriority(who, checklistID); err != nil {
			return err
		}
		r := &audits.Refusal{}
		if archived {
			if err := checkOneLeft(ctx, tx, r, who.CompanyID, id); err != nil {
				return err
			}
		} else {
			taken, err := priorityTaken(ctx, tx, who.CompanyID, id, checklistID, name)
			if err != nil {
				return err
			}
			if taken {
				r.Add("name", "Another priority is called "+name+" now. Give this one another name first.")
			}
		}
		if err := result(r); err != nil {
			return err
		}
		if err := setArchived(ctx, tx, "priorities", id, archived, s.now()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE priorities SET is_default = 0 WHERE id = ? AND archived_at IS NOT NULL`, id)
		return err
	})
}
