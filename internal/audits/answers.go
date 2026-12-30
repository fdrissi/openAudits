package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

// SaveAnswer keeps an answer with its comment, and returns what is stored after it.
func (s *Service) SaveAnswer(ctx context.Context, who access.Person, auditID, questionID string, change model.AnswerChange) (model.AnswerChange, error) {
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		stored, err := find(ctx, tx, who, auditID)
		if err != nil {
			return err
		}
		var value string
		var old model.AnswerChange
		err = tx.QueryRowContext(ctx, `SELECT value, comment, rev FROM answers WHERE audit_id = ? AND question_id = ?`, auditID, questionID).
			Scan(&value, &old.Comment, &old.Rev)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && old.Rev >= change.Rev {
			change = old
			return json.Unmarshal([]byte(value), &change.Value)
		}
		if stored.closed() {
			return ErrFinished
		}
		if err := allowed(ctx, tx, who, auditID, s.now()); err != nil {
			return err
		}
		content, err := ContentOf(ctx, tx, stored.versionID)
		if err != nil {
			return err
		}
		if err := checkAnswer(content, questionID, change); err != nil {
			return err
		}
		body, err := json.Marshal(change.Value)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO answers (audit_id, question_id, value, comment, rev, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT DO UPDATE SET value = excluded.value, comment = excluded.comment, rev = excluded.rev, updated_at = excluded.updated_at`,
			auditID, questionID, string(body), change.Comment, change.Rev, db.Time(s.now())); err != nil {
			return err
		}
		_, err = scoreAndStore(ctx, tx, auditID, content)
		return err
	})
	return change, err
}

func checkAnswer(content model.Content, questionID string, change model.AnswerChange) error {
	q, _ := question(content, questionID)
	switch {
	case q == nil:
		return refuse("questionId", "The checklist does not have this question.")
	case !validation.ValidAnswer(*q, change.Value):
		return refuse("value", "This answer does not fit the question.")
	case utf8.RuneCountInString(change.Comment) > validation.MaxText:
		return refuse("comment", "The comment is too long. Use up to 10,000 characters.")
	case change.Rev < 1:
		return refuse("rev", "The change has no number.")
	}
	return nil
}

// question returns an active question and its number, counted from the top of the checklist.
func question(content model.Content, id string) (*model.Question, int) {
	number := 0
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for i := range group.Questions {
				if q := &group.Questions[i]; q.Active {
					number++
					if q.ID == id {
						return q, number
					}
				}
			}
		}
	}
	return nil, 0
}

func answersOf(ctx context.Context, q db.Queryer, auditID string) ([]model.AuditAnswer, error) {
	rows, err := q.QueryContext(ctx, `SELECT question_id, value, comment, rev FROM answers WHERE audit_id = ? ORDER BY question_id`, auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	answers := []model.AuditAnswer{}
	for rows.Next() {
		var a model.AuditAnswer
		var value string
		if err := rows.Scan(&a.QuestionID, &value, &a.Comment, &a.Rev); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(value), &a.Value); err != nil {
			return nil, err
		}
		answers = append(answers, a)
	}
	return answers, rows.Err()
}

// SaveAction keeps an action, and returns what is stored after it.
func (s *Service) SaveAction(ctx context.Context, who access.Person, id string, d model.ActionDetails) (model.ActionDetails, error) {
	if !ValidID(id) {
		return d, ErrNotFound
	}
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		var owner string
		var old model.ActionDetails
		var given bool
		err := tx.QueryRowContext(ctx,
			`SELECT company_id, audit_id, question_id, text, coalesce(fixer_user_id, ''), coalesce(fixer_email, ''), priority, coalesce(priority_id, ''), due_date, rev, given_at IS NOT NULL FROM actions WHERE id = ?`, id).
			Scan(&owner, &old.AuditID, &old.QuestionID, &old.Text, &old.FixerUserID, &old.FixerEmail, &old.Priority, &old.PriorityID, &old.DueDate, &old.Rev, &given)
		isNew := errors.Is(err, sql.ErrNoRows)
		if err != nil && !isNew {
			return err
		}
		if !isNew && (owner != who.CompanyID || old.AuditID != d.AuditID || old.QuestionID != d.QuestionID) {
			return ErrNotFound
		}
		stored, err := find(ctx, tx, who, d.AuditID)
		if err != nil {
			return err
		}
		if !isNew && old.Rev >= d.Rev {
			d = old
			return nil
		}
		if stored.closed() {
			return ErrFinished
		}
		if err := allowed(ctx, tx, who, d.AuditID, s.now()); err != nil {
			return err
		}
		// The audit was sent back, and its actions were not.
		if given {
			return refuse("id", "This action was given already. Change it under Actions.")
		}
		d.FixerEmail = auth.CleanEmail(d.FixerEmail)
		priority, err := priorityOf(ctx, tx, who.CompanyID, d)
		if err != nil {
			return err
		}
		d.Priority, d.PriorityID = priority.standard, priority.id
		if err := checkAction(ctx, tx, who.CompanyID, stored.versionID, d); err != nil {
			return err
		}
		now := db.Time(s.now())
		_, err = tx.ExecContext(ctx,
			`INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, due_date, rev, created_at, updated_at, approval_required, priority, priority_id, priority_name, priority_colour)
			 VALUES (?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), ?, ?, ?, ?,
			   EXISTS (SELECT 1 FROM fixers WHERE company_id = ? AND archived_at IS NULL AND approval_required = 1 AND (user_id = ? OR (user_id IS NULL AND email = ?))),
			   ?, ?, ?, ?)
			 ON CONFLICT DO UPDATE SET text = excluded.text, fixer_user_id = excluded.fixer_user_id, fixer_email = excluded.fixer_email,
			   -- What a fixer had when the action got them stays, until the action gets another one.
			   approval_required = CASE WHEN fixer_user_id IS excluded.fixer_user_id AND fixer_email IS excluded.fixer_email THEN approval_required ELSE excluded.approval_required END,
			   -- So does what the priority was called when it was chosen.
			   priority_name = CASE WHEN priority_id = excluded.priority_id THEN priority_name ELSE excluded.priority_name END,
			   priority_colour = CASE WHEN priority_id = excluded.priority_id THEN priority_colour ELSE excluded.priority_colour END,
			   priority = excluded.priority, priority_id = excluded.priority_id, due_date = excluded.due_date, rev = excluded.rev, updated_at = excluded.updated_at`,
			id, who.CompanyID, d.AuditID, d.QuestionID, d.Text, d.FixerUserID, d.FixerEmail, d.DueDate, d.Rev, now, now, who.CompanyID, d.FixerUserID, d.FixerEmail,
			priority.standard, priority.id, priority.name, priority.colour)
		return err
	})
	return d, err
}

type priority struct {
	id, name, colour string
	standard         model.Priority
}

// priorityOf finds the priority of an action, or nothing when there is no such one for its checklist. One that was
// archived since counts too: the phone may have been offline.
func priorityOf(ctx context.Context, tx *sql.Tx, companyID string, d model.ActionDetails) (priority, error) {
	var p priority
	where, arg := `id = ? AND (checklist_id IS NULL OR checklist_id = (SELECT v.checklist_id FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?))`, []any{companyID, d.PriorityID, d.AuditID}
	if d.PriorityID == "" {
		where, arg = `standard = ?`, []any{companyID, d.Priority}
	}
	err := tx.QueryRowContext(ctx, `SELECT id, name, colour, coalesce(standard, '') FROM priorities WHERE company_id = ? AND `+where, arg...).Scan(&p.id, &p.name, &p.colour, &p.standard)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return p, err
}

func checkAction(ctx context.Context, tx *sql.Tx, companyID, versionID string, d model.ActionDetails) error {
	content, err := ContentOf(ctx, tx, versionID)
	if err != nil {
		return err
	}
	var auditDate string
	if err := tx.QueryRowContext(ctx, `SELECT audit_date FROM audits WHERE id = ?`, d.AuditID).Scan(&auditDate); err != nil {
		return err
	}
	fields := map[string]string{}
	if q, _ := question(content, d.QuestionID); q == nil {
		fields["questionId"] = "The checklist does not have this question."
	}
	if scoring.Blank(d.Text) {
		fields["text"] = "Say what needs doing."
	} else if utf8.RuneCountInString(d.Text) > validation.MaxText {
		fields["text"] = "This is too long. Use up to 10,000 characters."
	}
	switch {
	case (d.FixerUserID == "") == (d.FixerEmail == ""):
		fields["fixer"] = "Choose who fixes it."
	case d.FixerEmail != "":
		if auth.CheckEmail(d.FixerEmail) != nil {
			fields["fixer"] = "Enter an email address, such as name@company.com"
		}
	default:
		found, err := has(ctx, tx, `SELECT 1 FROM users WHERE id = ? AND company_id = ?`, d.FixerUserID, companyID)
		if err != nil {
			return err
		}
		if !found {
			fields["fixer"] = "Choose a person from the list."
		}
	}
	if d.PriorityID == "" {
		fields["priority"] = "Choose a priority."
	}
	// Compared with the audit, not with today: the phone may have been offline for days.
	if !validation.ValidDate(d.DueDate) {
		fields["dueDate"] = "Choose a due date."
	} else if d.DueDate < auditDate {
		fields["dueDate"] = "The due date is before the audit."
	}
	if d.Rev < 1 {
		fields["rev"] = "The change has no number."
	}
	if len(fields) == 0 {
		return nil
	}
	return &Refusal{First: first(fields, "questionId", "text", "fixer", "priority", "dueDate", "rev"), Fields: fields}
}

func actionsOf(ctx context.Context, q db.Queryer, auditID string) ([]model.AuditAction, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT a.id, coalesce(trim(u.first_name || ' ' || u.last_name), f.name, a.fixer_email), a.audit_id, a.question_id, a.text,
		   coalesce(a.fixer_user_id, ''), coalesce(a.fixer_email, ''), a.priority, coalesce(a.priority_id, ''), a.priority_name, a.due_date, a.rev, a.given_at IS NOT NULL
		 FROM actions a LEFT JOIN users u ON u.id = a.fixer_user_id
		 LEFT JOIN fixers f ON f.company_id = a.company_id AND f.email = a.fixer_email AND f.archived_at IS NULL AND f.user_id IS NULL
		 WHERE a.audit_id = ? AND a.archived_at IS NULL ORDER BY a.id`, auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	actions := []model.AuditAction{}
	for rows.Next() {
		var a model.AuditAction
		if err := rows.Scan(&a.ID, &a.FixerName, &a.AuditID, &a.QuestionID, &a.Text, &a.FixerUserID, &a.FixerEmail, &a.Priority, &a.PriorityID, &a.PriorityName, &a.DueDate, &a.Rev, &a.Given); err != nil {
			return nil, err
		}
		actions = append(actions, a)
	}
	return actions, rows.Err()
}
