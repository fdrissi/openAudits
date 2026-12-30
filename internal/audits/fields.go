package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

// keepFields keeps what somebody filled in. A value that does not fit is left out with the reason: a phone that was
// offline must not lose its audit over one. For the same reason one that is missing is no error.
func (s *Service) keepFields(ctx context.Context, tx *sql.Tx, companyID, auditID string, values []model.FieldValue) error {
	for _, v := range values {
		var kind model.FieldType
		var body string
		err := tx.QueryRowContext(ctx, `SELECT w.type, w.choices FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id WHERE f.id = ? AND f.company_id = ? AND w.version = ?`, v.ID, companyID, v.Version).
			Scan(&kind, &body)
		if errors.Is(err, sql.ErrNoRows) {
			s.log.Warn("an audit has an extra field that is not there", "audit", auditID, "field", v.ID, "version", v.Version)
			continue
		}
		if err != nil {
			return err
		}
		var choices []string
		if err := json.Unmarshal([]byte(body), &choices); err != nil {
			return err
		}
		kept, problem := validation.FieldValue(kind, choices, v.Value)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO audit_fields (audit_id, field_id, version, value, refused) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT DO UPDATE SET version = excluded.version, value = excluded.value, refused = excluded.refused`,
			auditID, v.ID, v.Version, kept, problem); err != nil {
			return err
		}
	}
	return nil
}

// askFields adds the required fields that a phone never showed, so that the report says that they were not filled in.
func askFields(ctx context.Context, tx *sql.Tx, auditID string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit_fields (audit_id, field_id, version)
		 SELECT a.id, f.id, f.version FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN sites s ON s.id = a.site_id JOIN extra_fields f ON f.company_id = a.company_id
		 WHERE a.id = ? AND f.required = 1 AND f.archived_at IS NULL AND (f.checklist_id IS NULL OR f.checklist_id = v.checklist_id) AND (f.department_id IS NULL OR f.department_id = s.department_id)
		 ON CONFLICT DO NOTHING`, auditID)
	return err
}

// The extra fields x of an audit, with what they are called there.
const fieldsHere = ` FROM audit_fields x JOIN extra_fields f ON f.id = x.field_id JOIN extra_field_versions w ON w.field_id = x.field_id AND w.version = x.version WHERE x.audit_id = `

func fieldsOf(ctx context.Context, q db.Queryer, auditID string) ([]model.AuditField, error) {
	rows, err := q.QueryContext(ctx, `SELECT x.field_id, x.version, x.value, x.refused, w.label, w.type, w.choices`+fieldsHere+`? ORDER BY f.place, f.id`, auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var fields []model.AuditField
	for rows.Next() {
		var f model.AuditField
		var choices string
		if err := rows.Scan(&f.ID, &f.Version, &f.Value, &f.Refused, &f.Label, &f.Type, &choices); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(choices), &f.Choices); err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}
	return fields, rows.Err()
}

func valuesOf(ctx context.Context, q db.Queryer, auditID string) ([]model.FieldValue, error) {
	fields, err := fieldsOf(ctx, q, auditID)
	var values []model.FieldValue
	for _, f := range fields {
		values = append(values, f.FieldValue)
	}
	return values, err
}

// fieldFilter is the condition that an extra field of an audit a says this: all of it for a list or a number, a part of it for the others.
func fieldFilter(id, says string) (string, []any) {
	number, _ := validation.FieldValue(model.FieldTypeNumber, nil, says)
	return `EXISTS (SELECT 1` + fieldsHere + `a.id AND x.field_id = ? AND CASE w.type WHEN 'list' THEN x.value = ? WHEN 'number' THEN x.value <> '' AND x.value = ? ELSE instr(fold(x.value), fold(?)) > 0 END)`,
		[]any{id, says, number, says}
}

// fieldChoices are the extra fields of the lists that some audits have, with everything that could ever be chosen in
// them. seen is the condition for the audits.
func (s *Service) fieldChoices(ctx context.Context, who access.Person, seen string, args []any) ([]model.FieldChoice, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT f.id, coalesce(f.checklist_id, ''), w.label, w.type, w.choices FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id
		 WHERE f.company_id = ? AND f.in_list = 1
		   AND EXISTS (SELECT 1 FROM audit_fields x JOIN audits a ON a.id = x.audit_id JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE x.field_id = f.id AND `+seen+`)
		 ORDER BY f.place, f.id, w.version DESC`, append([]any{who.CompanyID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FieldChoice{}
	for rows.Next() {
		var f model.FieldChoice
		var body string
		if err := rows.Scan(&f.ID, &f.ChecklistID, &f.Label, &f.Type, &body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &f.Choices); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].ID != f.ID {
			out = append(out, f)
			continue
		}
		newest := &out[len(out)-1]
		for _, choice := range f.Choices {
			if newest.Type == model.FieldTypeList && !slices.Contains(newest.Choices, choice) {
				newest.Choices = append(newest.Choices, choice)
			}
		}
	}
	return out, rows.Err()
}
