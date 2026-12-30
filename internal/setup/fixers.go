package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

// noFixer is for a fixer of a department that somebody has no access to, or of all of them.
const noFixer = "You can only change the fixers of a department that you have access to."

func fixers(ctx context.Context, q db.Queryer, who access.Person) ([]model.FixerRow, error) {
	open := map[string]int{}
	covered, args := who.Covered(`a.site_id`, `(SELECT checklist_id FROM checklist_versions WHERE id = a.checklist_version_id)`)
	rows, err := q.QueryContext(ctx,
		`SELECT coalesce(d.fixer_user_id, d.fixer_email), count(*) FROM actions d JOIN audits a ON a.id = d.audit_id
		 WHERE d.company_id = ? AND d.status <> 'closed' AND d.given_at IS NOT NULL AND d.archived_at IS NULL AND `+covered+` GROUP BY 1`, append([]any{who.CompanyID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var fixer string
		var count int
		if err := rows.Scan(&fixer, &count); err != nil {
			return nil, err
		}
		open[fixer] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx,
		`SELECT f.id, f.archived_at IS NOT NULL, coalesce(trim(u.first_name || ' ' || u.last_name), f.name) AS shown, coalesce(u.email, f.email),
		   coalesce(f.user_id, ''), f.name, f.email, f.cc, coalesce(f.department_id, ''), f.approval_required, f.is_default
		 FROM fixers f LEFT JOIN users u ON u.id = f.user_id WHERE f.company_id = ? ORDER BY fold(shown), f.id`, who.CompanyID)
	return scanAll(rows, err, func(rows *sql.Rows, f *model.FixerRow) error {
		var cc string
		if err := rows.Scan(&f.ID, &f.Archived, &f.ShownName, &f.ShownEmail, &f.UserID, &f.Name, &f.Email, &cc, &f.DepartmentID, &f.ApprovalRequired, &f.IsDefault); err != nil {
			return err
		}
		f.OpenActions = open[f.UserID] + open[f.Email]
		return json.Unmarshal([]byte(cc), &f.Cc)
	})
}

// SaveFixer adds a fixer or changes one. A new default takes over from the one before.
func (s *Service) SaveFixer(ctx context.Context, who access.Person, id string, f model.FixerDetails) (model.SetUp, error) {
	return s.change(ctx, who, one, "fixers", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		var beforeDepartment string
		archived := false
		if !isNew {
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(department_id, ''), archived_at IS NOT NULL FROM fixers WHERE id = ?`, id).Scan(&beforeDepartment, &archived); err != nil {
				return err
			}
			if !who.CoversDepartment(beforeDepartment) {
				return refuse("departmentId", noFixer)
			}
		}
		r := &audits.Refusal{}
		email := ""
		if f.UserID != "" {
			f.Name, f.Email = "", ""
			err := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ? AND company_id = ?`, f.UserID, who.CompanyID).Scan(&email)
			if errors.Is(err, sql.ErrNoRows) {
				r.Add("userId", "Choose a person from the list.")
			} else if err != nil {
				return err
			}
		} else {
			f.Name, f.Email = oneLine(f.Name), auth.CleanEmail(f.Email)
			email = f.Email
			checkName(r, "name", f.Name)
			if !validation.ValidAddress(f.Email) {
				r.Add("email", "Type an email address.")
			}
			var person string
			err := tx.QueryRowContext(ctx, `SELECT trim(first_name || ' ' || last_name) FROM users WHERE company_id = ? AND email = ?`, who.CompanyID, f.Email).Scan(&person)
			if err == nil {
				r.Add("email", "This is the email of "+person+". Choose them under Person.")
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if !archived {
			if err := checkFixerFree(ctx, tx, r, who.CompanyID, id, f, ""); err != nil {
				return err
			}
		}
		f.Cc = unique(f.Cc)
		with := []model.Recipient{{Email: email}}
		for _, address := range f.Cc {
			with = append(with, model.Recipient{Email: address})
		}
		if len(r.Fields) == 0 {
			if problem := validation.RecipientProblem(with); problem != "" {
				r.Add("cc", problem)
			}
		}
		if f.DepartmentID != "" {
			ok, err := usable(ctx, tx, "departments", who.CompanyID, f.DepartmentID, beforeDepartment)
			if err != nil {
				return err
			}
			if !ok {
				r.Add("departmentId", "Choose a department from the list.")
			}
		}
		if !who.CoversDepartment(f.DepartmentID) {
			r.Add("departmentId", noFixer)
		}
		if err := result(r); err != nil {
			return err
		}
		cc, err := json.Marshal(f.Cc)
		if err != nil {
			return err
		}
		now := db.Time(s.now())
		f.IsDefault = f.IsDefault && !archived
		if f.IsDefault {
			if _, err := tx.ExecContext(ctx, `UPDATE fixers SET is_default = 0, updated_at = ? WHERE company_id = ? AND coalesce(department_id, '') = ? AND is_default = 1 AND id <> ?`,
				now, who.CompanyID, f.DepartmentID, id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO fixers (id, company_id, user_id, name, name_key, email, cc, department_id, approval_required, is_default, created_at, updated_at)
			 VALUES (?, ?, nullif(?, ''), ?, fold(?), ?, ?, nullif(?, ''), ?, ?, ?, ?)
			 ON CONFLICT (id) DO UPDATE SET user_id = excluded.user_id, name = excluded.name, name_key = excluded.name_key, email = excluded.email, cc = excluded.cc,
			   department_id = excluded.department_id, approval_required = excluded.approval_required, is_default = excluded.is_default, updated_at = excluded.updated_at`,
			id, who.CompanyID, f.UserID, f.Name, f.Name, f.Email, string(cc), f.DepartmentID, f.ApprovalRequired, f.IsDefault, now, now)
		return err
	})
}

// checkFixerFree looks for another fixer who is the same person, or has the same name or email. more is what to do
// about it, when changing the field is not enough.
func checkFixerFree(ctx context.Context, tx *sql.Tx, r *audits.Refusal, companyID, id string, f model.FixerDetails, more string) error {
	for _, same := range []struct{ field, column, value, message string }{
		{"userId", "user_id", f.UserID, "This person is a fixer already."},
		{"email", "email", f.Email, "Another fixer has this email."},
	} {
		if same.value == "" {
			continue
		}
		taken, err := has(ctx, tx, `SELECT 1 FROM fixers WHERE company_id = ? AND `+same.column+` = ? AND id <> ? AND archived_at IS NULL`, companyID, same.value, id)
		if err != nil {
			return err
		}
		if taken {
			r.Add(same.field, same.message+more)
		}
	}
	if f.UserID != "" {
		return nil
	}
	taken, err := nameTaken(ctx, tx, "fixers", companyID, id, f.Name)
	if taken {
		r.Add("name", "Another fixer has this name."+more)
	}
	return err
}

// ArchiveFixer archives a fixer or brings one back. The actions stay with them, but no new one is given to them by
// itself.
func (s *Service) ArchiveFixer(ctx context.Context, who access.Person, id string, archived bool) (model.SetUp, error) {
	return s.change(ctx, who, one, "fixers", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		if isNew {
			return audits.ErrNotFound
		}
		var f model.FixerDetails
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(user_id, ''), name, email, coalesce(department_id, '') FROM fixers WHERE id = ?`, id).
			Scan(&f.UserID, &f.Name, &f.Email, &f.DepartmentID); err != nil {
			return err
		}
		if !who.CoversDepartment(f.DepartmentID) {
			return refuse("departmentId", noFixer)
		}
		if !archived {
			r, more := &audits.Refusal{}, " Change this one first."
			if f.UserID != "" {
				more = ""
			}
			if err := checkFixerFree(ctx, tx, r, who.CompanyID, id, f, more); err != nil {
				return err
			}
			if err := result(r); err != nil {
				return err
			}
		}
		if err := setArchived(ctx, tx, "fixers", id, archived, s.now()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE fixers SET is_default = 0 WHERE id = ? AND archived_at IS NOT NULL`, id)
		return err
	})
}

// personIsFixer makes a person of the company a fixer, or ends that. An outside contact with the same email becomes this
// person, with the actions there are, so that nobody is there twice.
func (s *Service) personIsFixer(ctx context.Context, tx *sql.Tx, who access.Person, userID, email string, want bool) error {
	const fixer = `SELECT id, coalesce(department_id, ''), archived_at IS NOT NULL, is_default FROM fixers WHERE company_id = ? AND `
	type row struct {
		id, department      string
		archived, isDefault bool
	}
	find := func(which, value string) (out row, err error) {
		err = tx.QueryRowContext(ctx, fixer+which, who.CompanyID, value).Scan(&out.id, &out.department, &out.archived, &out.isDefault)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return out, err
	}
	own, err := find(`user_id = ? ORDER BY archived_at IS NOT NULL, updated_at DESC LIMIT 1`, userID)
	if err != nil {
		return err
	}
	contact, err := find(`email = ? AND user_id IS NULL AND archived_at IS NULL`, email)
	if err != nil {
		return err
	}
	now := db.Time(s.now())
	switch {
	case !want && contact.id != "":
		return refuse("fixer", "An outside contact has this email and can be given actions. Turn this on, so that the contact becomes this person.")
	case !want:
		if own.id == "" || own.archived {
			return nil
		}
		if own.isDefault && !(who.May(model.MaySetUp) && who.CoversDepartment(own.department)) {
			return refuse("fixer", "New actions go to this person by default. Somebody who sets up fixers has to choose another default first.")
		}
		_, err := tx.ExecContext(ctx, `UPDATE fixers SET archived_at = ?, is_default = 0, updated_at = ? WHERE id = ?`, now, now, own.id)
		return err
	case contact.id != "":
		if err := takesContact(ctx, tx, who, email, contact.department); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE actions SET fixer_user_id = ?, fixer_email = NULL WHERE company_id = ? AND fixer_email = ?`, userID, who.CompanyID, email); err != nil {
			return err
		}
		if own.id != "" && !own.archived {
			// They were a fixer with another email until now, so the contact has nothing of its own any more.
			if _, err := tx.ExecContext(ctx, `UPDATE sites SET usual_fixer_id = ?, updated_at = ? WHERE usual_fixer_id = ?`, own.id, now, contact.id); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE fixers SET archived_at = ?, is_default = 0, updated_at = ? WHERE id = ?`, now, now, contact.id)
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE fixers SET user_id = ?, name = '', name_key = '', email = '', updated_at = ? WHERE id = ?`, userID, now, contact.id)
		return err
	case own.id == "":
		_, err := tx.ExecContext(ctx, `INSERT INTO fixers (id, company_id, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, uuid.Must(uuid.NewV7()).String(), who.CompanyID, userID, now, now)
		return err
	case own.archived:
		return setArchived(ctx, tx, "fixers", own.id, false, s.now())
	}
	return nil
}

// takesContact says whether somebody may make an outside contact into a person. Whoever gives out the password of that
// person can read what the contact has.
func takesContact(ctx context.Context, tx *sql.Tx, who access.Person, email, departmentID string) error {
	const no = "An outside contact has this email. Ask somebody who has access to all of their actions to add this person."
	if !who.May(model.MaySetUp) || !who.CoversDepartment(departmentID) {
		return refuse("email", no)
	}
	seen, args := who.Filter(model.MaySeeAllActions, `a.site_id`, `(SELECT checklist_id FROM checklist_versions WHERE id = a.checklist_version_id)`)
	more, err := has(ctx, tx, `SELECT 1 FROM actions d JOIN audits a ON a.id = d.audit_id WHERE d.company_id = ? AND d.fixer_email = ? AND NOT `+seen, append([]any{who.CompanyID, email}, args...)...)
	if more {
		return refuse("email", no)
	}
	return err
}
