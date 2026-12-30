package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

const (
	// maxFields is how many extra fields one checklist can ask for, together with those for every checklist.
	maxFields  = 20
	maxChoices = 100
)

var fieldTypes = []model.FieldType{model.FieldTypeText, model.FieldTypeNumber, model.FieldTypeEmail, model.FieldTypeList}

const tooManyFields = "This checklist already has 20 extra fields. Archive one first."

// extraFields returns those of every checklist first, and then the ones of each checklist that somebody has access to.
func extraFields(ctx context.Context, q db.Queryer, who access.Person) ([]model.ExtraFieldRow, error) {
	covered, args := who.Covered(``, `f.checklist_id`)
	shown, more := companies.Shown(who)
	rows, err := q.QueryContext(ctx,
		`SELECT f.id, f.version, f.archived_at IS NOT NULL, coalesce(f.checklist_id, ''), coalesce(f.department_id, ''), f.name, w.label, w.type, w.choices, f.in_list, f.required
		 FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id AND w.version = f.version LEFT JOIN checklists c ON c.id = f.checklist_id LEFT JOIN departments d ON d.id = f.department_id
		 WHERE f.company_id = ? AND (f.checklist_id IS NULL OR `+covered+`) AND (f.department_id IS NULL OR `+shown+`)
		 ORDER BY c.id IS NOT NULL, c.name_key, c.id, f.place, f.id`, slices.Concat([]any{who.CompanyID}, args, more)...)
	return scanAll(rows, err, func(rows *sql.Rows, f *model.ExtraFieldRow) error {
		var choices string
		if err := rows.Scan(&f.ID, &f.Version, &f.Archived, &f.ChecklistID, &f.DepartmentID, &f.Name, &f.Label, &f.Type, &choices, &f.InList, &f.Required); err != nil {
			return err
		}
		return json.Unmarshal([]byte(choices), &f.Choices)
	})
}

// SaveField adds an extra field or changes one. The audits that have it keep the label and the value that they have.
func (s *Service) SaveField(ctx context.Context, who access.Person, id string, f model.ExtraFieldDetails) (model.SetUp, error) {
	return s.change(ctx, who, one, "extra_fields", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		var before model.ExtraFieldDetails
		version, archived, choices := 0, false, "[]"
		if !isNew {
			if err := tx.QueryRowContext(ctx,
				`SELECT coalesce(f.checklist_id, ''), coalesce(f.department_id, ''), f.archived_at IS NOT NULL, f.version, w.label, w.type, w.choices
				 FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id AND w.version = f.version WHERE f.id = ?`, id).
				Scan(&before.ChecklistID, &before.DepartmentID, &archived, &version, &before.Label, &before.Type, &choices); err != nil {
				return err
			}
			if err := changesField(who, before.ChecklistID, before.DepartmentID); err != nil {
				return err
			}
		}
		f.Name, f.Label = oneLine(f.Name), oneLine(f.Label)
		r := &audits.Refusal{}
		if err := checkChecklist(ctx, tx, r, who, f.ChecklistID, before.ChecklistID, "extra fields"); err != nil {
			return err
		}
		if f.DepartmentID == "" && !who.May(model.MayEverywhere) {
			r.Add("departmentId", "Choose one department. Only somebody with access to everything can change the extra fields for all of them.")
		} else if f.DepartmentID != "" {
			ok, err := usable(ctx, tx, "departments", who.CompanyID, f.DepartmentID, before.DepartmentID)
			if err != nil {
				return err
			}
			if !ok || !who.CoversDepartment(f.DepartmentID) {
				r.Add("departmentId", "Choose a department from the list.")
			}
		}
		if f.Name == "" {
			r.Add("name", "Type a field name.")
		}
		checkLength(r, "name", f.Name, maxName)
		if f.Label == "" {
			r.Add("label", "Type a label.")
		}
		checkLength(r, "label", f.Label, maxName)
		if !slices.Contains(fieldTypes, f.Type) {
			r.Add("type", "Pick a type.")
		}
		f.Choices = checkChoices(r, f.Type, f.Choices)
		if !archived {
			if err := fieldFits(ctx, tx, r, who.CompanyID, id, f.ChecklistID, f.Name, "This field name is already used."); err != nil {
				return err
			}
		}
		if err := result(r); err != nil {
			return err
		}

		body, err := json.Marshal(f.Choices)
		if err != nil {
			return err
		}
		if f.Label != before.Label || f.Type != before.Type || string(body) != choices {
			version++
		}
		now := db.Time(s.now())
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO extra_fields (id, company_id, checklist_id, department_id, name, name_key, version, in_list, required, place, created_at, updated_at)
			 SELECT ?, ?2, nullif(?, ''), nullif(?, ''), ?, fold(?), ?, ?, ?, coalesce(max(place), 0) + 1, ?, ? FROM extra_fields WHERE company_id = ?2
			 ON CONFLICT (id) DO UPDATE SET checklist_id = excluded.checklist_id, department_id = excluded.department_id, name = excluded.name, name_key = excluded.name_key,
			   version = excluded.version, in_list = excluded.in_list, required = excluded.required, updated_at = excluded.updated_at`,
			id, who.CompanyID, f.ChecklistID, f.DepartmentID, f.Name, f.Name, version, f.InList, f.Required, now, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO extra_field_versions (field_id, version, label, type, choices) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, id, version, f.Label, f.Type, string(body))
		return err
	})
}

// ArchiveField archives an extra field, so that no audit asks for it any more, or brings it back.
func (s *Service) ArchiveField(ctx context.Context, who access.Person, id string, archived bool) (model.SetUp, error) {
	return s.change(ctx, who, one, "extra_fields", id, func(tx *sql.Tx, who access.Person, isNew bool) error {
		if isNew {
			return audits.ErrNotFound
		}
		var checklistID, departmentID, name string
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(checklist_id, ''), coalesce(department_id, ''), name FROM extra_fields WHERE id = ?`, id).Scan(&checklistID, &departmentID, &name); err != nil {
			return err
		}
		if err := changesField(who, checklistID, departmentID); err != nil {
			return err
		}
		if !archived {
			r := &audits.Refusal{}
			if err := fieldFits(ctx, tx, r, who.CompanyID, id, checklistID, name, "Another field is called "+name+" now. Give this one another name first."); err != nil {
				return err
			}
			if err := result(r); err != nil {
				return err
			}
		}
		return setArchived(ctx, tx, "extra_fields", id, archived, s.now())
	})
}

// changesField says why somebody may not change a field of this checklist and department. Empty is every one.
func changesField(who access.Person, checklistID, departmentID string) error {
	if checklistID != "" && !who.Covers(access.Thing{Checklist: checklistID}) || departmentID != "" && !who.CoversDepartment(departmentID) {
		return audits.ErrNotFound
	}
	if (checklistID == "" || departmentID == "") && !who.May(model.MayEverywhere) {
		return access.ErrNotAllowed
	}
	return nil
}

// checkChecklist says what is wrong with the checklist that somebody chose for something of the rules. Empty is every one.
func checkChecklist(ctx context.Context, q db.Queryer, r *audits.Refusal, who access.Person, id, before, things string) error {
	if id == "" {
		if !who.May(model.MayEverywhere) {
			r.Add("checklistId", "Choose one checklist. Only somebody with access to everything can change the "+things+" for all of them.")
		}
		return nil
	}
	ok, err := usable(ctx, q, "checklists", who.CompanyID, id, before)
	if err == nil && (!ok || !who.Covers(access.Thing{Checklist: id})) {
		r.Add("checklistId", "Choose a checklist from the list.")
	}
	return err
}

// checkChoices returns the choices of a list as they are kept, and none for the other types.
func checkChoices(r *audits.Refusal, kind model.FieldType, choices []string) []string {
	if kind != model.FieldTypeList {
		return []string{}
	}
	kept := slices.Clone(choices)
	for i := range kept {
		kept[i] = oneLine(kept[i])
	}
	kept = slices.DeleteFunc(unique(kept), func(choice string) bool { return choice == "" })
	if len(kept) < 2 {
		r.Add("choices", "Type at least two choices.")
	}
	if len(kept) > maxChoices {
		r.Add("choices", "Use up to 100 choices.")
	}
	for _, choice := range kept {
		if _, problem := validation.FieldValue(kind, kept, choice); problem != "" {
			r.Add("choices", problem)
		}
	}
	return kept
}

// fieldFits says what is in the way of having this field in use: its name, or too many others.
func fieldFits(ctx context.Context, q db.Queryer, r *audits.Refusal, companyID, id, checklistID, name, taken string) error {
	if used, err := nameTaken(ctx, q, "extra_fields", companyID, id, name); err != nil {
		return err
	} else if used {
		r.Add("name", taken)
	}
	// For every checklist, the one with the most of its own decides.
	var others int
	err := q.QueryRowContext(ctx,
		`WITH others AS (SELECT checklist_id FROM extra_fields WHERE company_id = ? AND archived_at IS NULL AND id <> ?)
		 SELECT (SELECT count(*) FROM others WHERE checklist_id IS NULL) + coalesce((SELECT max(n) FROM (SELECT count(*) AS n FROM others WHERE checklist_id IS NOT NULL AND ?3 IN ('', checklist_id) GROUP BY checklist_id)), 0)`,
		companyID, id, checklistID).Scan(&others)
	if err == nil && others >= maxFields {
		r.Add("checklistId", tooManyFields)
	}
	return err
}
