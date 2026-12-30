package audits

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/sheets"
	"audit/internal/validation"
)

const (
	// perRead is how many audits of an export are read at once. Nothing is held in the database while they are written.
	perRead = 50
	// contentsKept is how many checklist versions an export keeps for the audits that follow.
	contentsKept = 100
)

var summaryColumns = []sheets.Column{
	{Heading: "Date", Width: 13}, {Heading: "Checklist", Width: 32}, {Heading: "Site", Width: 28}, {Heading: "Department", Width: 20}, {Heading: "Auditor", Width: 22},
	{Heading: "Person in charge", Width: 22}, {Heading: "Status", Width: 20}, {Heading: "Result", Width: 20}, {Heading: "Score", Width: 8}, {Heading: "Passed", Width: 9},
	{Heading: "Failed", Width: 9}, {Heading: "Not applicable", Width: 14}, {Heading: "Not answered", Width: 14}, {Heading: "Critical failures", Width: 16}, {Heading: "Actions", Width: 9},
	{Heading: "Finished", Width: 13},
}

var answerColumns = []sheets.Column{
	{Heading: "Date", Width: 13}, {Heading: "Checklist", Width: 32}, {Heading: "Site", Width: 28}, {Heading: "Auditor", Width: 22}, {Heading: "Status", Width: 20},
	{Heading: "Section", Width: 24}, {Heading: "Question", Width: 50}, {Heading: "Tags", Width: 14}, {Heading: "Answer", Width: 24}, {Heading: "Unit", Width: 8},
	{Heading: "Score", Width: 8}, {Heading: "Failed", Width: 12}, {Heading: "Comment", Width: 40}, {Heading: "Photos", Width: 8},
}

var statusNames = map[model.AuditStatus]string{
	model.AuditStatusInProgress: "In progress", model.AuditStatusWaiting: "Waiting for approval", model.AuditStatusSentBack: "Sent back", model.AuditStatusFinished: "Finished",
}

var resultNames = map[model.Result]string{model.ResultFailed: "Critical failure", model.ResultPassed: "No critical failures", model.ResultNone: "No score"}

// exportRow is an audit as an export needs it.
type exportRow struct {
	model.AuditRow
	versionID, department, inCharge, zone string
	actions                               int
}

// ExportSize says how long the export of a filter will be, to ask before it is made.
func (s *Service) ExportSize(ctx context.Context, who access.Person, f model.AuditFilter) (model.ExportSize, error) {
	var size model.ExportSize
	where, args, err := s.matching(ctx, s.db.Read, who, f)
	if err != nil {
		return size, err
	}
	rows, err := s.db.Read.QueryContext(ctx, `SELECT m.audits, v.content FROM (SELECT v.id, count(*) AS audits`+listed+where+` GROUP BY v.id) m JOIN checklist_versions v ON v.id = m.id`, args...)
	if err != nil {
		return size, err
	}
	defer rows.Close()
	for rows.Next() {
		var audits int
		var body string
		if err := rows.Scan(&audits, &body); err != nil {
			return size, err
		}
		var content model.Content
		if err := json.Unmarshal([]byte(body), &content); err != nil {
			return size, err
		}
		size.Audits += audits
		size.Answers += audits * activeQuestions(content)
	}
	return size, rows.Err()
}

func activeQuestions(content model.Content) int {
	n := 0
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if q.Active {
					n++
				}
			}
		}
	}
	return n
}

// Export writes the audits that a filter finds, in the order of the list. Which ones they are is decided at the start,
// and what each says is read shortly before it is written. An error can come after a part of the file has gone out.
// told hears how many of them are done.
func (s *Service) Export(ctx context.Context, who access.Person, f model.AuditFilter, what model.ExportWhat, kind sheets.Kind, out io.Writer, told func(done, total int) error) error {
	ids, err := s.everyID(ctx, who, f)
	if err != nil {
		return err
	}
	name, columns := "Reports", summaryColumns
	if what == model.ExportWhatAnswers {
		name, columns = "Answers", answerColumns
	}
	fields, more, err := s.exportFields(ctx, ids, columns)
	if err != nil {
		return err
	}
	file, err := sheets.NewStream(out, kind, name, slices.Concat(columns, more))
	if err != nil {
		return err
	}
	defer file.Close()
	_, account, err := companies.Today(ctx, s.db.Read, who.CompanyID, s.now())
	if err != nil {
		return err
	}
	contents := map[string]model.Content{}
	done := 0
	for some := range slices.Chunk(ids, perRead) {
		found, err := s.exportRows(ctx, who.CompanyID, some)
		if err != nil {
			return err
		}
		values, err := s.fieldCells(ctx, some, fields)
		if err != nil {
			return err
		}
		if what == model.ExportWhatAnswers {
			err = s.exportAnswers(ctx, file, found, values, contents)
		} else {
			err = exportSummaries(file, found, values, account)
		}
		if err != nil {
			return err
		}
		if err := file.Flush(); err != nil {
			return err
		}
		done += len(some)
		if err := told(done, len(ids)); err != nil {
			return err
		}
	}
	return file.Finish()
}

func (s *Service) everyID(ctx context.Context, who access.Person, f model.AuditFilter) ([]string, error) {
	where, args, err := s.matching(ctx, s.db.Read, who, f)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Read.QueryContext(ctx, `SELECT a.id`+listed+where+newestFirst, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) exportRows(ctx context.Context, companyID string, ids []string) ([]exportRow, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT `+rowColumns+`, v.id, coalesce((SELECT name FROM departments WHERE id = s.department_id), ''),
		   coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = a.in_charge_id), ''), s.time_zone,
		   (SELECT count(*) FROM actions x WHERE x.audit_id = a.id AND x.archived_at IS NULL)`+
			listed+`a.company_id = ? AND a.id IN (SELECT value FROM json_each(?))`+newestFirst, companyID, db.List(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []exportRow
	for rows.Next() {
		var r exportRow
		if r.AuditRow, err = scanRow(rows, &r.versionID, &r.department, &r.inCharge, &r.zone, &r.actions); err != nil {
			return nil, err
		}
		found = append(found, r)
	}
	return found, rows.Err()
}

// exportFields are the extra fields that these audits have, each as a column with the label that it has now. The name
// comes with it where that alone does not tell which one it is.
func (s *Service) exportFields(ctx context.Context, auditIDs []string, others []sheets.Column) (ids []string, columns []sheets.Column, err error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT f.id, f.name, w.label FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id AND w.version = f.version
		 WHERE f.id IN (SELECT field_id FROM audit_fields WHERE audit_id IN (SELECT value FROM json_each(?))) ORDER BY f.place, f.id`, db.List(auditIDs))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	used, names := map[string]int{}, []string{}
	for _, column := range others {
		used[column.Heading]++
	}
	for rows.Next() {
		var id, name, label string
		if err := rows.Scan(&id, &name, &label); err != nil {
			return nil, nil, err
		}
		used[label]++
		ids, names, columns = append(ids, id), append(names, name), append(columns, sheets.Column{Heading: label, Width: 22})
	}
	for i := range columns {
		if used[columns[i].Heading] > 1 {
			columns[i].Heading += " (" + names[i] + ")"
		}
	}
	return ids, columns, rows.Err()
}

// fieldCells returns the cells of these extra fields for each audit. One that the audit does not have stays empty.
func (s *Service) fieldCells(ctx context.Context, auditIDs, fields []string) (map[string][]any, error) {
	out := map[string][]any{}
	for _, id := range auditIDs {
		out[id] = make([]any, len(fields))
	}
	if len(fields) == 0 {
		return out, nil
	}
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT x.audit_id, x.field_id, x.value, w.type FROM audit_fields x JOIN extra_field_versions w ON w.field_id = x.field_id AND w.version = x.version WHERE x.audit_id IN (SELECT value FROM json_each(?))`, db.List(auditIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var auditID, fieldID, value string
		var kind model.FieldType
		if err := rows.Scan(&auditID, &fieldID, &value, &kind); err != nil {
			return nil, err
		}
		cell := any(value)
		if value == "" {
			cell = "Not filled in"
		} else if kind == model.FieldTypeNumber {
			if cell, err = strconv.ParseFloat(value, 64); err != nil {
				return nil, err
			}
		}
		// Somebody can fill in a field that no audit had when the columns were settled.
		if i := slices.Index(fields, fieldID); i >= 0 {
			out[auditID][i] = cell
		}
	}
	return out, rows.Err()
}

func percent(score *int) any {
	if score == nil {
		return nil
	}
	return sheets.Percent(*score)
}

func exportSummaries(file *sheets.Stream, audits []exportRow, fields map[string][]any, account *time.Location) error {
	for _, a := range audits {
		finished := sheets.Day("")
		if a.FinishedAt != nil {
			at, err := db.ParseTime(*a.FinishedAt)
			if err != nil {
				return err
			}
			finished = sheets.Day(at.In(companies.ZoneOf(a.zone, account)).Format(time.DateOnly))
		}
		if err := file.Add(append([]any{sheets.Day(a.Date), a.ChecklistName, a.SiteName, a.department, a.AuditorName, a.inCharge, statusNames[a.Status], resultNames[a.Result], percent(a.Score),
			a.Passed, a.Failed, a.NotApplicable, a.Unanswered, len(a.Critical), a.actions, finished}, fields[a.ID]...)...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) exportAnswers(ctx context.Context, file *sheets.Stream, audits []exportRow, fields map[string][]any, contents map[string]model.Content) error {
	ids := make([]string, len(audits))
	for i, a := range audits {
		ids[i] = a.ID
	}
	answers, err := s.answersOfMany(ctx, ids)
	if err != nil {
		return err
	}
	photos, err := s.photosOfMany(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range audits {
		content, kept := contents[a.versionID]
		if !kept {
			if content, err = ContentOf(ctx, s.db.Read, a.versionID); err != nil {
				return err
			}
			if len(contents) == contentsKept {
				clear(contents)
			}
			contents[a.versionID] = content
		}
		given, values := answers[a.ID], model.Answers{}
		for id, answer := range given {
			values[id] = answer.Value
		}
		shown := scoring.Shown(content, values)
		for _, section := range content.Sections {
			for _, group := range section.Groups {
				for _, q := range group.Questions {
					if !shown[q.ID] {
						continue
					}
					how, score, critical := scoring.Judge(q, values[q.ID])
					failed := ""
					if critical {
						failed = "Critical"
					} else if how == scoring.Failed {
						failed = "Yes"
					}
					answer, unit := answerCell(q, values[q.ID])
					if err := file.Add(append([]any{sheets.Day(a.Date), a.ChecklistName, a.SiteName, a.AuditorName, statusNames[a.Status], section.Name, q.Text, strings.Join(q.Tags, ", "),
						answer, unit, percent(score), failed, strings.TrimSpace(given[q.ID].Comment), photos[a.ID][q.ID]}, fields[a.ID]...)...); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// answerCell is an answer as the report has it, with the unit on its own so that a figure stays one.
func answerCell(q model.Question, value any) (answer any, unit string) {
	if !validation.Given(value) || !validation.ValidAnswer(q, value) {
		return "Not answered", ""
	}
	if number, ok := value.(float64); ok {
		return number, q.Unit
	}
	text := value.(string)
	if scoring.IsChoice(q.Type) {
		return q.Answers[slices.IndexFunc(q.Answers, func(a model.Answer) bool { return a.ID == text })].Name, ""
	}
	switch q.Type {
	case model.QuestionTypeDate:
		return sheets.Day(text), ""
	case model.QuestionTypeDatetime:
		return sheets.Moment(text), ""
	case model.QuestionTypePhoto:
		return "Photo", ""
	case model.QuestionTypeSignature:
		return "Signed", ""
	}
	return text, ""
}

// answersOfMany returns the answers of some audits, by audit and question.
func (s *Service) answersOfMany(ctx context.Context, ids []string) (map[string]map[string]model.AnswerChange, error) {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT audit_id, question_id, value, comment FROM answers WHERE audit_id IN (SELECT value FROM json_each(?))`, db.List(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]model.AnswerChange{}
	for rows.Next() {
		var auditID, questionID, value string
		var a model.AnswerChange
		if err := rows.Scan(&auditID, &questionID, &value, &a.Comment); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(value), &a.Value); err != nil {
			return nil, err
		}
		if out[auditID] == nil {
			out[auditID] = map[string]model.AnswerChange{}
		}
		out[auditID][questionID] = a
	}
	return out, rows.Err()
}

func (s *Service) photosOfMany(ctx context.Context, ids []string) (map[string]map[string]int, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT audit_id, question_id, count(*) FROM files WHERE audit_id IN (SELECT value FROM json_each(?)) AND kind = 'photo' AND action_id IS NULL AND archived_at IS NULL AND stored_at IS NOT NULL
		 GROUP BY audit_id, question_id`, db.List(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var auditID, questionID string
		var n int
		if err := rows.Scan(&auditID, &questionID, &n); err != nil {
			return nil, err
		}
		if out[auditID] == nil {
			out[auditID] = map[string]int{}
		}
		out[auditID][questionID] = n
	}
	return out, rows.Err()
}
