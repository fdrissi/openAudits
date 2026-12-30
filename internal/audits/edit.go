package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/approvals"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/validation"
)

// EditedError is for a correction that comes after one of somebody else. Now is the audit as it is after that.
type EditedError struct{ Now model.AuditEditing }

func (e *EditedError) Error() string { return "somebody corrected the audit meanwhile" }

// Editing returns what somebody can correct in an audit that was finished.
func (s *Service) Editing(ctx context.Context, who access.Person, id string) (model.AuditEditing, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.AuditEditing{}, err
	}
	defer tx.Rollback()
	return s.editing(ctx, tx, who, id)
}

func (s *Service) editing(ctx context.Context, tx *sql.Tx, who access.Person, id string) (model.AuditEditing, error) {
	var out model.AuditEditing
	m, a, err := closedFor(ctx, tx, who, id, model.MaySetUp)
	if err != nil {
		return out, err
	}
	if m.archived {
		return out, ErrArchived
	}
	report, err := ReportOf(ctx, tx, who.CompanyID, id)
	if err != nil {
		return out, err
	}
	out.ChecklistName, out.SiteName, out.Status, out.Date = report.ChecklistName, report.Site.Name, a.status, report.Date
	out.Auditor = model.NamedChoice{ID: report.Auditor.ID, Name: report.Auditor.Name}
	if report.InCharge != nil {
		out.InCharge = &model.NamedChoice{ID: report.InCharge.ID, Name: report.InCharge.Name}
	}
	_, out.Decides = m.decides(who)
	out.Decides = out.Decides && a.status == model.AuditStatusWaiting
	out.Changes = slices.DeleteFunc(report.Changes, func(c model.AuditChange) bool { return c.Kind == model.ChangeKindDesign })
	if out.Changes == nil {
		out.Changes = []model.AuditChange{}
	}
	out.Rev = len(out.Changes)
	out.Fields = report.Fields
	if out.Fields == nil {
		out.Fields = []model.AuditField{}
	}
	var zone string
	if err := tx.QueryRowContext(ctx, `SELECT time_zone FROM sites WHERE id = ?`, m.about.Site).Scan(&zone); err != nil {
		return out, err
	}
	out.LastDate = s.now().In(companies.ZoneOf(zone, time.UTC)).Format(time.DateOnly)
	able, err := approvals.People(ctx, tx, who.CompanyID, model.MayDoAudits)
	if err != nil {
		return out, err
	}
	people, err := companies.People(ctx, tx, who.CompanyID)
	if err != nil {
		return out, err
	}
	may := map[string]bool{}
	for _, p := range able {
		may[p.ID] = p.Can(model.MayDoAudits, m.about)
	}
	out.Auditors, out.People = []model.NamedChoice{}, []model.NamedChoice{}
	for _, p := range people {
		one := model.NamedChoice{ID: p.ID, Name: p.Name}
		out.People = append(out.People, one)
		if may[p.ID] {
			out.Auditors = append(out.Auditors, one)
		}
	}
	return out, nil
}

// Edit corrects who did an audit, who was in charge at the site, the day and the extra fields. Each correction is written down with who
// made it. Answers, score and signature stay, and so does what the schedule counted.
func (s *Service) Edit(ctx context.Context, who access.Person, id string, in model.EditAudit) (model.AuditEditing, error) {
	var out model.AuditEditing
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		now, err := s.editing(ctx, tx, who, id)
		if err != nil {
			return err
		}
		out = now
		inCharge := model.NamedChoice{}
		if now.InCharge != nil {
			inCharge = *now.InCharge
		}
		wrong := &Refusal{}
		fields := changedFields(now.Fields, in.Fields, wrong)
		if in.AuditorID == now.Auditor.ID && in.InChargeID == inCharge.ID && in.Date == now.Date && len(fields)+len(wrong.Fields) == 0 {
			return nil
		}
		if in.Rev != now.Rev {
			return &EditedError{now}
		}
		auditor, newOne := named(now.Auditors, in.AuditorID), in.AuditorID != now.Auditor.ID
		if newOne && auditor.ID == "" {
			wrong.Add("auditorId", "Choose somebody who may do audits with this checklist at this site.")
		}
		charge := named(now.People, in.InChargeID)
		if in.InChargeID == inCharge.ID {
			charge = inCharge
		} else if in.InChargeID != "" && charge.ID == "" {
			wrong.Add("inChargeId", "Choose a person from the list.")
		}
		if in.Date != now.Date && !validation.ValidDate(in.Date) {
			wrong.Add("date", "Choose the date of the audit.")
		} else if in.Date != now.Date && in.Date > now.LastDate {
			wrong.Add("date", "The date of the audit is in the future.")
		}
		if len(wrong.Fields) > 0 {
			return wrong
		}
		at := db.Time(s.now())
		if newOne {
			if err := s.change(ctx, tx, who, id, now.Auditor.ID, model.AuditChange{Kind: model.ChangeKindAuditor, Before: now.Auditor.Name, After: auditor.Name}); err != nil {
				return err
			}
			if err := putPerson(ctx, tx, id, "auditor", auditor.ID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE audits SET auditor_id = ? WHERE id = ?`, auditor.ID, id); err != nil {
				return err
			}
		}
		if charge.ID != inCharge.ID {
			if err := s.change(ctx, tx, who, id, "", model.AuditChange{Kind: model.ChangeKindInCharge, Before: inCharge.Name, After: charge.Name}); err != nil {
				return err
			}
			if err := putPerson(ctx, tx, id, "inCharge", charge.ID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE audits SET in_charge_id = nullif(?, '') WHERE id = ?`, charge.ID, id); err != nil {
				return err
			}
		}
		if in.Date != now.Date {
			if err := s.change(ctx, tx, who, id, "", model.AuditChange{Kind: model.ChangeKindDate, Before: now.Date, After: in.Date}); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE audits SET audit_date = ? WHERE id = ?`, in.Date, id); err != nil {
				return err
			}
		}
		for _, f := range fields {
			if err := s.change(ctx, tx, who, id, "", model.AuditChange{Kind: model.ChangeKindField, Label: f.Label, Before: f.before, After: f.Value}); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE audit_fields SET value = ?, refused = '' WHERE audit_id = ? AND field_id = ?`, f.Value, id, f.ID); err != nil {
				return err
			}
		}
		if len(fields) > 0 {
			if err := putFields(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audits SET updated_at = ? WHERE id = ?`, at, id); err != nil {
			return err
		}
		if newOne {
			// Whoever is asked can be the new auditor.
			if err := AskAgain(ctx, tx, who.CompanyID, s.now()); err != nil {
				return err
			}
		}
		if err := jobs.Add(ctx, tx, ReportJob, ReportKey(id), ReportPayload{who.CompanyID, id}, s.now()); err != nil {
			return err
		}
		out, err = s.editing(ctx, tx, who, id)
		return err
	})
	return out, err
}

type changedField struct {
	model.AuditField
	before string
}

// changedFields are the extra fields that get another value, with the ones that do not fit in wrong.
func changedFields(fields []model.AuditField, values map[string]string, wrong *Refusal) []changedField {
	var changed []changedField
	for _, f := range fields {
		value, given := values[f.ID]
		if !given || value == f.Value {
			continue
		}
		kept, problem := validation.FieldValue(f.Type, f.Choices, value)
		if problem != "" {
			wrong.Add("fields."+f.ID, problem)
			continue
		}
		if kept != f.Value {
			before := f.Value
			f.Value = kept
			changed = append(changed, changedField{f, before})
		}
	}
	return changed
}

// putFields puts the extra fields in the report of an audit as they are now.
func putFields(ctx context.Context, tx *sql.Tx, auditID string) error {
	fields, err := fieldsOf(ctx, tx, auditID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audits SET snapshot = json_set(snapshot, '$.fields', json(?)) WHERE id = ?`, string(body), auditID)
	return err
}

// named finds one of these, or an empty one.
func named(list []model.NamedChoice, id string) model.NamedChoice {
	if at := slices.IndexFunc(list, func(c model.NamedChoice) bool { return c.ID == id }); at >= 0 {
		return list[at]
	}
	return model.NamedChoice{}
}

// putPerson puts somebody in the report of an audit as they are now, or takes them out when id is empty.
func putPerson(ctx context.Context, tx *sql.Tx, auditID, as, id string) error {
	if id == "" {
		_, err := tx.ExecContext(ctx, `UPDATE audits SET snapshot = json_remove(snapshot, '$.`+as+`') WHERE id = ?`, auditID)
		return err
	}
	var p model.Person
	if err := tx.QueryRowContext(ctx, `SELECT id, trim(first_name || ' ' || last_name), job_title FROM users WHERE id = ?`, id).Scan(&p.ID, &p.Name, &p.JobTitle); err != nil {
		return err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audits SET snapshot = json_set(snapshot, '$.`+as+`', json(?)) WHERE id = ?`, string(body), auditID)
	return err
}
