package setup

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
)

func departments(ctx context.Context, q db.Queryer, who access.Person) ([]model.DepartmentRow, error) {
	sites, args := who.Covered(`s.id`, ``)
	shown, more := companies.Shown(who)
	args = append(append(args, who.CompanyID), more...)
	rows, err := q.QueryContext(ctx,
		`SELECT id, archived_at IS NOT NULL, (SELECT count(*) FROM sites s WHERE s.department_id = d.id AND s.archived_at IS NULL AND `+sites+`),
		   name, short_name, usual_start, usual_finish, extra_time_by, coalesce(logo_id, '')
		 FROM departments d WHERE company_id = ? AND `+shown+` ORDER BY name_key, id`, args...)
	list, err := scanAll(rows, err, func(rows *sql.Rows, d *model.DepartmentRow) error {
		return rows.Scan(&d.ID, &d.Archived, &d.Sites, &d.Name, &d.ShortName, &d.UsualStart, &d.UsualFinish, &d.ExtraTimeBy, &d.LogoID)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Yours = who.CoversDepartment(list[i].ID)
		rows, err := q.QueryContext(ctx, `SELECT id FROM fixers WHERE department_id = ? AND archived_at IS NULL ORDER BY id`, list[i].ID)
		if list[i].FixerIDs, err = scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) }); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// SaveDepartment adds a department or changes it.
func (s *Service) SaveDepartment(ctx context.Context, who access.Person, id string, d model.DepartmentDetails) (model.SetUp, error) {
	return s.change(ctx, who, forAll, "departments", id, func(tx *sql.Tx, who access.Person, _ bool) error {
		d.Name, d.ShortName, d.FixerIDs = oneLine(d.Name), oneLine(d.ShortName), unique(d.FixerIDs)
		r := &audits.Refusal{}
		checkName(r, "name", d.Name)
		taken, err := nameTaken(ctx, tx, "departments", who.CompanyID, id, d.Name)
		if err != nil {
			return err
		}
		if taken {
			r.Add("name", "Another department has this name.")
		}
		checkLength(r, "shortName", d.ShortName, maxShort)
		checkTime(r, "usualStart", d.UsualStart)
		checkTime(r, "usualFinish", d.UsualFinish)
		if d.ExtraTimeBy != model.ExtraTimeByAdmin && d.ExtraTimeBy != model.ExtraTimeByAuditor {
			r.Add("extraTimeBy", "Choose who approves more time.")
		}
		if err := checkLogo(ctx, tx, r, who.CompanyID, "logoId", d.LogoID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM fixers WHERE company_id = ? AND archived_at IS NULL`, who.CompanyID)
		known, err := scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
		if err != nil {
			return err
		}
		for _, fixer := range d.FixerIDs {
			if !slices.Contains(known, fixer) {
				r.Add("fixerIds", "Choose the fixers from the list.")
			}
		}
		if err := result(r); err != nil {
			return err
		}

		now := db.Time(s.now())
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO departments (id, company_id, name, name_key, short_name, usual_start, usual_finish, extra_time_by, logo_id, created_at, updated_at)
			 VALUES (?, ?, ?, fold(?), ?, ?, ?, ?, nullif(?, ''), ?, ?)
			 ON CONFLICT (id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key, short_name = excluded.short_name, usual_start = excluded.usual_start,
			   usual_finish = excluded.usual_finish, extra_time_by = excluded.extra_time_by, logo_id = excluded.logo_id, updated_at = excluded.updated_at`,
			id, who.CompanyID, d.Name, d.Name, d.ShortName, d.UsualStart, d.UsualFinish, d.ExtraTimeBy, d.LogoID, now, now); err != nil {
			return err
		}
		// A fixer who moves is not the default one any more: where they go there can be one already.
		for _, fixer := range known {
			move, args := `UPDATE fixers SET department_id = NULL, is_default = 0, updated_at = ? WHERE id = ? AND department_id = ?`, []any{now, fixer, id}
			if slices.Contains(d.FixerIDs, fixer) {
				move, args = `UPDATE fixers SET department_id = ?, is_default = 0, updated_at = ? WHERE id = ? AND department_id IS NOT ?`, []any{id, now, fixer, id}
			}
			if _, err := tx.ExecContext(ctx, move, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func checkTime(r *audits.Refusal, field, at string) {
	if _, err := time.Parse("15:04", at); at != "" && (err != nil || len(at) != 5) {
		r.Add(field, "Type a time such as 07:30.")
	}
}

// ArchiveDepartment archives a department or brings it back. Its sites stay in it.
func (s *Service) ArchiveDepartment(ctx context.Context, who access.Person, id string, archived bool) (model.SetUp, error) {
	return s.change(ctx, who, forAll, "departments", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		if isNew {
			return audits.ErrNotFound
		}
		if !archived {
			if err := checkBack(ctx, tx, "departments", "department", who.CompanyID, id); err != nil {
				return err
			}
		}
		return setArchived(ctx, tx, "departments", id, archived, s.now())
	})
}

// checkBack refuses to bring something back whose name has been given to something else.
func checkBack(ctx context.Context, tx *sql.Tx, table, word, companyID, id string) error {
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM `+table+` WHERE id = ?`, id).Scan(&name); err != nil {
		return err
	}
	taken, err := nameTaken(ctx, tx, table, companyID, id, name)
	if err != nil || !taken {
		return err
	}
	return refuse("name", "Another "+word+" is called "+name+" now. Give this one another name first.")
}
