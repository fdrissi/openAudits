package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

// MissingError lists what the phone has and the server does not.
type MissingError struct{ model.Missing }

func (e *MissingError) Error() string { return "something has not arrived yet" }

// ReportJob is the kind of job that makes the PDF of a finished audit. Its payload is a ReportPayload.
const ReportJob = "report"

type ReportPayload struct {
	CompanyID string `json:"companyId"`
	AuditID   string `json:"auditId"`
}

// ReportKey is the key of the one job that makes the PDF of an audit.
func ReportKey(auditID string) string { return ReportJob + ":" + auditID }

// Finish checks everything, works out the result from the stored answers and locks the audit. Sent a second time it
// changes nothing and returns the report as it is by now.
func (s *Service) Finish(ctx context.Context, who access.Person, id string, f model.Finish) (model.AuditReport, error) {
	var report model.AuditReport
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		stored, err := find(ctx, tx, who, id)
		if errors.Is(err, ErrNotFound) {
			return &MissingError{model.Missing{Audit: true, Answers: []string{}, Actions: []string{}, Files: []string{}}}
		}
		if err != nil {
			return err
		}
		if stored.closed() || f.Round < stored.rounds {
			report, err = ReportOf(ctx, tx, who.CompanyID, id)
			return err
		}
		if err := allowed(ctx, tx, who, id, s.now()); err != nil {
			return err
		}
		matter, err := matterOf(ctx, tx, who.CompanyID, id)
		if err != nil {
			return err
		}
		needs, err := approvalFor(ctx, tx, who.CompanyID, id, matter, stored)
		if err != nil {
			return err
		}
		status, next, err := leads(stepFinish, position{
			status: stored.status, asks: needs != nil, alone: needs != nil && matter.owners && slices.Contains(matter.own, needs.askedID()), first: stored.rounds == 0, own: true,
		})
		if err != nil {
			return err
		}
		if err := s.finish(ctx, tx, who.CompanyID, id, stored, status, f); err != nil {
			return err
		}
		if next.ask {
			if err := ask(ctx, tx, who.CompanyID, id, stored.rounds+1, matter.auditor, *needs, s.now()); err != nil {
				return err
			}
		}
		if report, err = ReportOf(ctx, tx, who.CompanyID, id); err != nil {
			return err
		}
		for _, told := range s.finished {
			if err := told(ctx, tx, who.CompanyID, report, !next.counts); err != nil {
				return err
			}
		}
		if next.release {
			return s.release(ctx, tx, who.CompanyID, report, s.now())
		}
		return nil
	})
	return report, err
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, companyID, id string, stored audit, status model.AuditStatus, f model.Finish) error {
	answers, err := answersOf(ctx, tx, id)
	if err != nil {
		return err
	}
	actions, err := actionsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	files, err := filesOf(ctx, tx, id)
	if err != nil {
		return err
	}
	given, hasAction, hasPhoto := map[string]model.AnswerChange{}, map[string]bool{}, map[string]bool{}
	answerRevs, actionRevs := map[string]int{}, map[string]int{}
	for _, a := range answers {
		given[a.QuestionID], answerRevs[a.QuestionID] = a.AnswerChange, a.Rev
	}
	for _, a := range actions {
		hasAction[a.QuestionID], actionRevs[a.ID] = true, a.Rev
	}
	here := map[string]model.FileState{}
	var unlisted []string
	unknown := false
	for _, file := range files {
		if _, listed := f.Files[file.ID]; !listed {
			unlisted = append(unlisted, file.ID)
			unknown = unknown || file.stored
			continue
		}
		if file.stored {
			here[file.ID] = model.FileState{Rev: file.Rev, SHA256: file.SHA256}
		}
		if file.Kind == model.FileKindPhoto {
			hasPhoto[file.QuestionID] = true
		}
	}
	missing := model.Missing{Answers: older(answerRevs, f.Answers), Actions: older(actionRevs, f.Actions), Files: []string{}}
	for id, wanted := range f.Files {
		if got, ok := here[id]; !ok || got.Rev < wanted.Rev || got.SHA256 != wanted.SHA256 {
			missing.Files = append(missing.Files, id)
		}
	}
	slices.Sort(missing.Files)
	if len(missing.Answers)+len(missing.Actions)+len(missing.Files) > 0 {
		return &MissingError{missing}
	}
	// One that was sent back can be open on two phones. What is signed has to be what is here, but for the actions that
	// were given: those go on by themselves.
	if stored.rounds > 0 {
		for _, a := range actions {
			if a.Given {
				delete(actionRevs, a.ID)
			}
		}
		if unknown || len(older(f.Answers, answerRevs)) > 0 || len(older(f.Actions, actionRevs)) > 0 || newerFiles(files, f.Files) {
			return ErrChanged
		}
	}

	ours, err := has(ctx, tx,
		`SELECT 1 FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN checklists c ON c.id = v.checklist_id JOIN sites s ON s.id = a.site_id
		 WHERE a.id = ? AND c.company_id = ? AND s.company_id = ?`, id, companyID, companyID)
	if err != nil {
		return err
	}
	if !ours {
		return refuse("audit", "The checklist or the site of this audit is not one of this company.")
	}
	content, err := ContentOf(ctx, tx, stored.versionID)
	if err != nil {
		return err
	}
	if err := checkFinish(content, validation.Gaps(content, given, hasAction, hasPhoto), f); err != nil {
		return err
	}
	signed, err := db.ParseTime(f.Signature.SignedAt)
	if err != nil {
		return refuse("signature", "The time of the signature cannot be read.")
	}
	finished, err := db.ParseTime(f.FinishedAt)
	if err != nil {
		return refuse("finishedAt", "The time of finishing cannot be read.")
	}
	// The phone may have been offline since, so its times count, but never one that is still to come.
	now := s.now()
	if signed.After(now) {
		signed = now
	}
	if finished.After(now) {
		finished = now
	}

	// The phone took these away, and the message about it came too early or not at all.
	if err := DropFiles(ctx, tx, companyID, unlisted, now); err != nil {
		return err
	}
	outcome, err := scoreAndStore(ctx, tx, id, content)
	if err != nil {
		return err
	}
	if err := KeepResults(ctx, tx, id); err != nil {
		return err
	}
	hidden := hiddenQuestions(content, answers)
	for _, a := range actions {
		if !hidden[a.QuestionID] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE actions SET archived_at = ?, updated_at = ? WHERE id = ? AND given_at IS NULL`, db.Time(now), db.Time(now), a.ID); err != nil {
			return err
		}
	}
	if f.Result != outcome.Result || !sameScore(f.Score, outcome.Score) {
		s.log.Warn("the phone worked out another result", "audit", id, "phone", scoreText(f.Score, f.Result), "server", scoreText(outcome.Score, outcome.Result))
	}
	strokes := f.Signature.Strokes
	if strokes == nil {
		strokes = [][][]float64{}
	}
	signature, err := json.Marshal(strokes)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE audits SET status = ?, rounds = rounds + 1, summary = ?, signature = ?, signed_name = ?, signed_at = ?, finished_at = ?, first_finished_at = coalesce(first_finished_at, ?), updated_at = ? WHERE id = ?`,
		status, f.Summary, string(signature), f.Signature.Name, db.Time(signed), db.Time(finished), db.Time(finished), db.Time(now), id); err != nil {
		return err
	}
	if err := s.keepFields(ctx, tx, companyID, id, f.Fields); err != nil {
		return err
	}
	if err := askFields(ctx, tx, id); err != nil {
		return err
	}
	if err := Freeze(ctx, tx, companyID, id, hidden); err != nil {
		return err
	}
	return jobs.Add(ctx, tx, ReportJob, ReportKey(id), ReportPayload{companyID, id}, now)
}

// KeepResults writes down how each answer of an audit counts, in place of what was there from an earlier finish.
func KeepResults(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM answer_results WHERE audit_id = ?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO answer_results (audit_id, question_id, section_id, place, passed, failed, not_applicable, critical)
		 SELECT a.id, j.value ->> 0, j.value ->> 1, j.key, j.value ->> 2, j.value ->> 3, j.value ->> 4, j.value ->> 5
		 FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id,
		   json_each(judged(v.content, (SELECT json_group_object(question_id, json(value)) FROM answers WHERE audit_id = a.id))) j
		 WHERE a.id = ?`, id)
	return err
}

// hiddenQuestions are the ones that are not asked because of the answers. What was filled in there is kept, and nothing shows it.
func hiddenQuestions(content model.Content, answers []model.AuditAnswer) map[string]bool {
	values := model.Answers{}
	for _, a := range answers {
		values[a.QuestionID] = a.Value
	}
	shown, hidden := scoring.Shown(content, values), map[string]bool{}
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if q.Active && !shown[q.ID] {
					hidden[q.ID] = true
				}
			}
		}
	}
	return hidden
}

// newerFiles says whether something was drawn on a photo that the phone does not know of.
func newerFiles(files []storedFile, known map[string]model.FileState) bool {
	return slices.ContainsFunc(files, func(f storedFile) bool { return f.stored && f.Rev > known[f.ID].Rev })
}

// older returns what the phone has that is not stored, or only in an older state.
func older(stored, wanted map[string]int) []string {
	missing := []string{}
	for id, rev := range wanted {
		if got, ok := stored[id]; !ok || got < rev {
			missing = append(missing, id)
		}
	}
	slices.Sort(missing)
	return missing
}

var needWords = map[model.Need]string{
	model.NeedAnswer:      "needs an answer",
	model.NeedOtherAnswer: "has an answer that does not fit it",
	model.NeedComment:     "needs a comment",
	model.NeedAction:      "needs an action",
	model.NeedPhoto:       "needs a photo",
}

func checkFinish(content model.Content, gaps []model.Gap, f model.Finish) error {
	fields, message := map[string]string{}, ""
	add := func(field, text string) {
		if message == "" {
			message = text
		}
		if fields[field] != "" {
			text = fields[field] + " " + text
		}
		fields[field] = text
	}
	for _, gap := range gaps {
		q, number := question(content, gap.QuestionID)
		add(gap.QuestionID, fmt.Sprintf("Question %d, %s, %s.", number, q.Text, needWords[gap.Need]))
	}
	if utf8.RuneCountInString(f.Summary) > validation.MaxText {
		add("summary", "The summary is too long. Use up to 10,000 characters.")
	}
	name := f.Signature.Name
	if scoring.Blank(name) || utf8.RuneCountInString(name) > 200 || (len(f.Signature.Strokes) > 0 && !validation.ValidStrokes(f.Signature.Strokes)) {
		add("signature", "The audit needs a signature.")
	}
	if len(fields) == 0 {
		return nil
	}
	return &Refusal{First: message, Fields: fields}
}

func sameScore(a, b *int) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func scoreText(score *int, result model.Result) string {
	if score == nil {
		return string(result)
	}
	return fmt.Sprintf("%d%% %s", *score, result)
}

// snapshot is the part of a report that comes from tables that can still change after the audit is finished.
type snapshot struct {
	Company       model.Company       `json:"company"`
	ChecklistName string              `json:"checklistName"`
	Site          model.Site          `json:"site"`
	Auditor       model.Person        `json:"auditor"`
	InCharge      *model.Person       `json:"inCharge,omitempty"`
	Fields        []model.AuditField  `json:"fields,omitempty"`
	Actions       []model.AuditAction `json:"actions"`
	Files         []model.AuditFile   `json:"files"`
	// Design is left out when the checklist had none, and before there were any.
	Design *model.ReportDesign `json:"design,omitempty"`
}

// current reads the snapshot as it is now, without what belongs to hidden questions.
func current(ctx context.Context, tx *sql.Tx, companyID, id string, hidden map[string]bool) (snapshot, error) {
	var now snapshot
	var departmentID, checklistID string
	var inCharge model.Person
	err := tx.QueryRowContext(ctx,
		`SELECT c.name, u.id, trim(u.first_name || ' ' || u.last_name), u.job_title,
		   s.id, s.name, s.code, s.address, s.postcode, s.latitude, s.longitude, s.time_zone, coalesce(s.department_id, ''), c.id,
		   coalesce(p.id, ''), coalesce(trim(p.first_name || ' ' || p.last_name), ''), coalesce(p.job_title, '')
		 FROM audits a
		 JOIN checklist_versions v ON v.id = a.checklist_version_id
		 JOIN checklists c ON c.id = v.checklist_id
		 JOIN sites s ON s.id = a.site_id
		 JOIN users u ON u.id = a.auditor_id
		 LEFT JOIN users p ON p.id = a.in_charge_id
		 WHERE a.id = ? AND a.company_id = ?`, id, companyID).
		Scan(&now.ChecklistName, &now.Auditor.ID, &now.Auditor.Name, &now.Auditor.JobTitle,
			&now.Site.ID, &now.Site.Name, &now.Site.Code, &now.Site.Address, &now.Site.Postcode, &now.Site.Latitude, &now.Site.Longitude, &now.Site.TimeZone, &departmentID, &checklistID,
			&inCharge.ID, &inCharge.Name, &inCharge.JobTitle)
	if err != nil {
		return now, err
	}
	if inCharge.ID != "" {
		now.InCharge = &inCharge
	}
	if now.Company, err = companies.Of(ctx, tx, companyID, departmentID); err != nil {
		return now, err
	}
	if now.Design, err = designOf(ctx, tx, checklistID); err != nil {
		return now, err
	}
	if now.Fields, err = fieldsOf(ctx, tx, id); err != nil {
		return now, err
	}
	if now.Actions, err = actionsOf(ctx, tx, id); err != nil {
		return now, err
	}
	now.Actions = slices.DeleteFunc(now.Actions, func(a model.AuditAction) bool { return hidden[a.QuestionID] })
	files, err := filesOf(ctx, tx, id)
	now.Files = []model.AuditFile{}
	for _, file := range files {
		if file.stored && !hidden[file.QuestionID] {
			now.Files = append(now.Files, file.AuditFile)
		}
	}
	return now, err
}

// Freeze stores the snapshot of an audit that is being finished, so that its report never changes again.
func Freeze(ctx context.Context, tx *sql.Tx, companyID, id string, hidden map[string]bool) error {
	now, err := current(ctx, tx, companyID, id, hidden)
	if err != nil {
		return err
	}
	body, err := json.Marshal(now)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audits SET snapshot = ? WHERE id = ?`, string(body), id)
	return err
}

// Report returns everything the report of an audit shows, when this person may see it.
func (s *Service) Report(ctx context.Context, who access.Person, id string) (model.AuditReport, error) {
	// One transaction, so that the parts belong together.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.AuditReport{}, err
	}
	defer tx.Rollback()
	seen, err := Sees(ctx, tx, who, id)
	if err != nil {
		return model.AuditReport{}, err
	}
	if !seen {
		return model.AuditReport{}, ErrNotFound
	}
	return ReportOf(ctx, tx, who.CompanyID, id)
}

// ReportOf returns the report inside a transaction, for code that asked before who wants it.
func ReportOf(ctx context.Context, tx *sql.Tx, companyID, id string) (model.AuditReport, error) {
	return reportOf(ctx, tx, companyID, id, false)
}

// reportOf returns the report, on request with what belongs to hidden questions too.
func reportOf(ctx context.Context, tx *sql.Tx, companyID, id string, whole bool) (model.AuditReport, error) {
	r := model.AuditReport{ID: id}
	var content, strokes, signedName, critical, sections, frozen string
	var signedAt *string
	var archived model.Archived
	var rounds int
	err := tx.QueryRowContext(ctx,
		`SELECT a.status, v.checklist_id, v.content, a.audit_date, a.started_at, a.finished_at,
		   a.summary, a.signature, a.signed_name, a.signed_at,
		   a.score, a.result, a.passed, a.failed, a.not_applicable, a.unanswered, a.critical, a.sections, coalesce(a.snapshot, ''), a.rounds,
		   coalesce(a.archived_at, ''), coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = a.archived_by), '')
		 FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id
		 WHERE a.id = ? AND a.company_id = ?`, id, companyID).
		Scan(&r.Status, &r.ChecklistID, &content, &r.Date, &r.StartedAt, &r.FinishedAt,
			&r.Summary, &strokes, &signedName, &signedAt,
			&r.Outcome.Score, &r.Outcome.Result, &r.Outcome.Passed, &r.Outcome.Failed, &r.Outcome.NotApplicable, &r.Outcome.Unanswered, &critical, &sections, &frozen, &rounds, &archived.At, &archived.ByName)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	for _, part := range []struct {
		body string
		into any
	}{{content, &r.Content}, {critical, &r.Outcome.Critical}, {sections, &r.Outcome.Sections}} {
		if err := json.Unmarshal([]byte(part.body), part.into); err != nil {
			return r, err
		}
	}
	if signedAt != nil {
		r.Signature = &model.Signature{Name: signedName, SignedAt: *signedAt}
		if err := json.Unmarshal([]byte(strokes), &r.Signature.Strokes); err != nil {
			return r, err
		}
	}
	if r.Answers, err = answersOf(ctx, tx, id); err != nil {
		return r, err
	}
	if r.Status != model.AuditStatusInProgress {
		if r.Approval, _, err = approvalOf(ctx, tx, id, rounds); err != nil {
			return r, err
		}
	}
	hidden := map[string]bool{}
	if !whole {
		hidden = hiddenQuestions(r.Content, r.Answers)
	}
	r.Answers = slices.DeleteFunc(r.Answers, func(a model.AuditAnswer) bool { return hidden[a.QuestionID] })
	var parts snapshot
	if frozen != "" {
		err = json.Unmarshal([]byte(frozen), &parts)
	} else {
		parts, err = current(ctx, tx, companyID, id, hidden)
	}
	if err != nil {
		return r, err
	}
	r.Company, r.ChecklistName, r.Site, r.Auditor, r.InCharge, r.Fields = parts.Company, parts.ChecklistName, parts.Site, parts.Auditor, parts.InCharge, parts.Fields
	r.Actions, r.Files, r.Design = parts.Actions, parts.Files, parts.Design
	if archived.At != "" {
		r.Archived = &archived
	}
	r.Changes, err = changesOf(ctx, tx, id)
	return r, err
}
