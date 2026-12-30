package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/scoring"
)

// designOf returns the design that a checklist has, or nil when nobody saved one.
func designOf(ctx context.Context, q db.Queryer, checklistID string) (*model.ReportDesign, error) {
	var body string
	err := q.QueryRowContext(ctx, `SELECT design FROM report_designs WHERE checklist_id = ?`, checklistID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var design model.ReportDesign
	return &design, json.Unmarshal([]byte(body), &design)
}

// Designs returns the designs that somebody saved for these checklists.
func Designs(ctx context.Context, q db.Queryer, checklists []model.Checklist) ([]model.ChecklistDesign, error) {
	list := []model.ChecklistDesign{}
	for _, c := range checklists {
		design, err := designOf(ctx, q, c.ID)
		if err != nil {
			return nil, err
		}
		if design != nil {
			list = append(list, model.ChecklistDesign{ChecklistID: c.ID, ReportDesign: *design})
		}
	}
	return list, nil
}

// Showing is a report with nothing in it that its design leaves out, for whoever may see only what it shows. The numbers
// of the questions and how many were asked stay the same.
func Showing(report model.AuditReport) model.AuditReport {
	design := report.Design
	report.Content = copied(report.Content, design != nil && design.Tags)
	if design == nil {
		return report
	}
	answers := map[string]model.AuditAnswer{}
	values := model.Answers{}
	for _, a := range report.Answers {
		answers[a.QuestionID], values[a.QuestionID] = a, a.Value
	}
	acted := map[string]bool{}
	if design.Actions {
		for _, a := range report.Actions {
			acted[a.QuestionID] = true
		}
	} else {
		report.Actions = []model.AuditAction{}
	}
	asked, shown := scoring.Shown(report.Content, values), map[string]bool{}
	content := report.Content
	for _, section := range content.Sections {
		for j := range section.Groups {
			if !design.Answers {
				section.Groups[j].Name = ""
			}
			questions := section.Groups[j].Questions
			for k, q := range questions {
				if !q.Active {
					continue
				}
				how, _, _ := scoring.Judge(q, values[q.ID])
				if asked[q.ID] && (design.Answers || design.Failures && how == scoring.Failed) {
					shown[q.ID] = true
				} else {
					questions[k] = model.Question{ID: q.ID, Type: q.Type, Active: true, Weight: q.Weight, Answers: []model.Answer{}, Action: model.Action{AnswerIDs: []string{}}, Tags: []string{}, Links: []string{}}
					if acted[q.ID] {
						questions[k].Text = q.Text
					}
				}
				// Whether it was asked is settled, without the answer that settled it.
				questions[k].ShowIf = nil
				if !asked[q.ID] {
					questions[k].ShowIf = &model.ShowIf{Is: true}
				}
			}
		}
	}
	report.Answers = slices.DeleteFunc(slices.Clone(report.Answers), func(a model.AuditAnswer) bool { return !shown[a.QuestionID] })
	report.Files = slices.DeleteFunc(slices.Clone(report.Files), func(f model.AuditFile) bool {
		return !shown[f.QuestionID] || f.Kind == model.FileKindPhoto && !design.Photos || f.Kind == model.FileKindAttachment && !design.Answers
	})
	if !design.Answers && !design.Sections {
		for i := range content.Sections {
			content.Sections[i].Name = ""
		}
	}
	if !design.Sections {
		report.Outcome.Sections = []model.SectionTally{}
	}
	if !design.Signature {
		report.Signature = nil
		if report.Approval != nil {
			approval := *report.Approval
			approval.Signed = nil
			report.Approval = &approval
		}
	}
	return report
}

// copied is a content of its own that can be changed, on request without the tags of its questions.
func copied(content model.Content, tags bool) model.Content {
	content.Sections = slices.Clone(content.Sections)
	for i := range content.Sections {
		groups := slices.Clone(content.Sections[i].Groups)
		content.Sections[i].Groups = groups
		for j := range groups {
			groups[j].Questions = slices.Clone(groups[j].Questions)
			for k := range groups[j].Questions {
				if !tags {
					groups[j].Questions[k].Tags = []string{}
				}
			}
		}
	}
	return content
}

// Logos are the ids of the logos that a report shows.
func Logos(report model.AuditReport) []string {
	ids := map[string]bool{report.Company.LogoID: true}
	if report.Design != nil {
		if report.Design.LogoID != "" {
			ids = map[string]bool{report.Design.LogoID: true}
		}
		ids[report.Design.RightLogoID] = true
	}
	delete(ids, "")
	return slices.Sorted(maps.Keys(ids))
}

// ErrOnPhone is for something that is done to a finished audit, asked for one that its auditor still works on.
var ErrOnPhone = errors.New("the audit is not finished")

// ErrArchived is for something that is not done to a report in the archive.
var ErrArchived = errors.New("the audit is archived")

// closedFor returns a finished audit, or one that waits, for somebody to do something to it as a whole. One that they may
// not see is ErrNotFound.
func closedFor(ctx context.Context, tx *sql.Tx, who access.Person, id string, what model.May) (matter, audit, error) {
	var a audit
	m, err := matterOf(ctx, tx, who.CompanyID, id)
	if err != nil {
		return m, a, err
	}
	seen, err := Sees(ctx, tx, who, id)
	if err != nil {
		return m, a, err
	}
	if !seen {
		return m, a, ErrNotFound
	}
	if !who.Can(what, m.about) {
		return m, a, access.ErrNotAllowed
	}
	if err := tx.QueryRowContext(ctx, `SELECT checklist_version_id, status, rev, rounds FROM audits WHERE id = ?`, id).Scan(&a.versionID, &a.status, &a.rev, &a.rounds); err != nil {
		return m, a, err
	}
	if !a.closed() {
		return m, a, ErrOnPhone
	}
	return m, a, nil
}

// change writes down one thing that somebody changed. beforeID is the auditor of before, or empty.
func (s *Service) change(ctx context.Context, tx *sql.Tx, who access.Person, id, beforeID string, c model.AuditChange) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit_changes (audit_id, kind, label, before, after, before_id, by_id, by_name, at)
		 SELECT ?, ?, ?, ?, ?, nullif(?, ''), id, trim(first_name || ' ' || last_name), ? FROM users WHERE id = ?`,
		id, c.Kind, c.Label, c.Before, c.After, beforeID, db.Time(s.now()), who.ID)
	return err
}

// changesOf returns what was changed since an audit was finished, newest first.
func changesOf(ctx context.Context, q db.Queryer, id string) ([]model.AuditChange, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, label, before, after, by_name, at FROM audit_changes WHERE audit_id = ? ORDER BY id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.AuditChange
	for rows.Next() {
		var c model.AuditChange
		if err := rows.Scan(&c.Kind, &c.Label, &c.Before, &c.After, &c.ByName, &c.At); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// Rebuild gives a finished report the design that its checklist has now, and has its PDF made again. Answers, names and
// score stay. One that has this design already stays as it is.
func (s *Service) Rebuild(ctx context.Context, who access.Person, id string) (model.AuditReport, error) {
	var report model.AuditReport
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		m, _, err := closedFor(ctx, tx, who, id, model.MaySetUp)
		if err != nil {
			return err
		}
		if m.archived {
			return ErrArchived
		}
		if report, err = ReportOf(ctx, tx, who.CompanyID, id); err != nil {
			return err
		}
		design, err := designOf(ctx, tx, m.about.Checklist)
		if err != nil || design == nil || report.Design != nil && *design == *report.Design {
			return err
		}
		body, err := json.Marshal(design)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audits SET snapshot = json_set(snapshot, '$.design', json(?)), updated_at = ? WHERE id = ?`, string(body), db.Time(s.now()), id); err != nil {
			return err
		}
		if err := s.change(ctx, tx, who, id, "", model.AuditChange{Kind: model.ChangeKindDesign}); err != nil {
			return err
		}
		if report, err = ReportOf(ctx, tx, who.CompanyID, id); err != nil {
			return err
		}
		return jobs.Add(ctx, tx, ReportJob, ReportKey(id), ReportPayload{who.CompanyID, id}, s.now())
	})
	return report, err
}
