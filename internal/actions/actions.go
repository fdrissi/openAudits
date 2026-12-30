// Package actions holds what happens to an action after its audit is finished: its steps, its history, the lists,
// and the links for fixers without a login.
package actions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"audit/internal/access"
	"audit/internal/approvals"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

// ErrNotAllowed is for somebody who sees an action and may not take this step.
var ErrNotAllowed = errors.New("this person may not do that")

// ConflictError says that the action changed since the person saw it. Now is what it is like.
type ConflictError struct{ Now model.ActionDetail }

func (e *ConflictError) Error() string { return "the action has changed" }

// change runs work in one write transaction, with what the person may do in it.
func (s *Service) change(ctx context.Context, who Who, work func(tx *sql.Tx, who Who) error) error {
	return access.Tx(ctx, s.db, who.Person, nil, func(tx *sql.Tx, now access.Person) error {
		who.Person = now
		return work(tx, who)
	})
}

type Service struct {
	db      *db.DB
	secret  []byte
	now     func() time.Time
	nothing presses
}

func New(database *db.DB, secret string, now func() time.Time) *Service {
	return &Service{db: database, secret: []byte(secret), now: now, nothing: presses{at: map[string]time.Time{}}}
}

// Who is somebody who reads or changes actions: a person who signed in, or whoever opened a link, who has no ID and sees
// the one action of that link, ActionID. Email is theirs, or the one that the link was sent to.
type Who struct {
	access.Person
	Email    string
	ActionID string
}

func (w Who) byLink() bool { return w.ID == "" }

// mayApprove says whether somebody approves fixes, answers requests for more time, opens actions again and gives them to
// somebody else, for some of the actions at least.
func (w Who) mayApprove() bool { return !w.byLink() && w.May(model.MayApproveActions) }

// seen is the condition for the actions this person sees: the ones given to them and by them, the ones they are asked to
// check, and the ones that their access covers. It is the only one there is, for one action and for lists.
func (w Who) seen() (string, []any) {
	const counts = `a.company_id = ? AND a.given_at IS NOT NULL AND a.archived_at IS NULL`
	if w.byLink() {
		return counts + ` AND a.id = ?`, []any{w.CompanyID, w.ActionID}
	}
	covered, args := w.Filter(model.MaySeeAllActions, `d.site_id`, `(SELECT checklist_id FROM checklist_versions WHERE id = d.checklist_version_id)`)
	switch covered {
	case `true`:
		return counts, []any{w.CompanyID}
	case `false`:
		return counts + ` AND (a.fixer_user_id = ? OR a.given_by = ? OR a.asked_id = ?)`, []any{w.CompanyID, w.ID, w.ID, w.ID}
	}
	return counts + ` AND (a.fixer_user_id = ? OR a.given_by = ? OR a.asked_id = ? OR a.audit_id IN (SELECT d.id FROM audits d WHERE d.company_id = ? AND ` + covered + `))`,
		append([]any{w.CompanyID, w.ID, w.ID, w.ID, w.CompanyID}, args...)
}

// action is a row with what its rules need and nobody is shown.
type action struct {
	model.ActionRow
	auditID, questionID     string
	fixerUserID, fixerEmail string
	// address is where the fixer gets email. login says that they can sign in, and reachable that they are still there.
	address          string
	login, reachable bool
	giverID          string
	place            access.Thing
	// askedID is who is asked to check the fix, and fixedBy who said that it is done, while it waits.
	askedID, askedName, fixedBy string
}

const columns = `a.id, a.rev, a.status, a.question, a.text, s.name, s.time_zone, coalesce(trim(f.first_name || ' ' || f.last_name), x.name, a.fixer_email),
	trim(g.first_name || ' ' || g.last_name), a.priority_name, a.priority_colour, a.due_date, a.given_at, coalesce(a.fixed_on, ''), coalesce(a.closed_at, ''),
	a.approval_required, coalesce(r.new_date, ''), a.audit_id, a.question_id, coalesce(a.fixer_user_id, ''), coalesce(a.fixer_email, ''),
	coalesce(f.email, a.fixer_email), coalesce(f.password_hash, '') <> '', f.disabled_at IS NULL, a.given_by, s.id, coalesce(s.department_id, ''), v.checklist_id,
	coalesce(a.asked_id, ''), coalesce(trim(k.first_name || ' ' || k.last_name), ''),
	coalesce(iif(a.status = 'waiting', (SELECT user_id FROM action_events WHERE action_id = a.id AND what = 'fixed' ORDER BY rev DESC LIMIT 1), ''), '')
	FROM actions a JOIN audits d ON d.id = a.audit_id JOIN checklist_versions v ON v.id = d.checklist_version_id JOIN sites s ON s.id = d.site_id JOIN users g ON g.id = a.given_by
	LEFT JOIN users f ON f.id = a.fixer_user_id
	LEFT JOIN users k ON k.id = a.asked_id
	LEFT JOIN fixers x ON x.company_id = a.company_id AND x.email = a.fixer_email AND x.user_id IS NULL AND x.archived_at IS NULL
	LEFT JOIN action_requests r ON r.action_id = a.id AND r.state = 'open'`

// read returns the actions this person sees, as far as they fit the rest of the query.
func (s *Service) read(ctx context.Context, q db.Queryer, who Who, days *days, rest string, args ...any) ([]action, error) {
	rules, err := approvals.Load(ctx, q, who.CompanyID, model.ApprovalKindActions)
	if err != nil {
		return nil, err
	}
	where, first := who.seen()
	rows, err := q.QueryContext(ctx, `SELECT `+columns+` WHERE `+where+rest, append(first, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []action
	for rows.Next() {
		var a action
		if err := rows.Scan(&a.ID, &a.Rev, &a.Status, &a.Question, &a.Text, &a.SiteName, &a.TimeZone, &a.FixerName,
			&a.GiverName, &a.PriorityName, &a.PriorityColour, &a.DueDate, &a.GivenOn, &a.FixedOn, &a.ClosedOn,
			&a.NeedsApproval, &a.AskedDate, &a.auditID, &a.questionID, &a.fixerUserID, &a.fixerEmail,
			&a.address, &a.login, &a.reachable, &a.giverID, &a.place.Site, &a.place.Department, &a.place.Checklist,
			&a.askedID, &a.askedName, &a.fixedBy); err != nil {
			return nil, err
		}
		zone := days.zone(a.TimeZone)
		a.TimeZone = zone.String()
		for _, at := range []*string{&a.GivenOn, &a.ClosedOn} {
			if *at == "" {
				continue
			}
			moment, err := db.ParseTime(*at)
			if err != nil {
				return nil, err
			}
			*at = moment.In(zone).Format(time.DateOnly)
		}
		if a.Status == open || a.Status == inProgress {
			_, asks := approvals.Wins(rules, a.place)
			a.NeedsApproval = a.NeedsApproval || asks
		} else if a.Status == waiting {
			a.NeedsApproval = true // also when the rule that asked is gone
		}
		a.May = a.rights(who)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (a *action) rights(who Who) model.ActionRights {
	approve := !who.byLink() && who.Can(model.MayApproveActions, a.place)
	may := model.ActionRights{Fix: who.byLink() || approve || who.ID == a.fixerUserID, Approve: approve}
	// Somebody else checks what a person fixed. The owner always may, because there can be nobody else.
	if a.Status == waiting && (who.ID == a.fixedBy || who.ID == a.fixerUserID) && who.ID != a.askedID && !who.IsOwner() {
		may.Approve = false
	}
	return may
}

// find returns one action that this person sees, or audits.ErrNotFound.
func (s *Service) find(ctx context.Context, q db.Queryer, who Who, id string) (action, error) {
	days, err := s.days(ctx, q, who.CompanyID)
	if err != nil {
		return action{}, err
	}
	found, err := s.read(ctx, q, who, days, ` AND a.id = ?`, id)
	if err != nil {
		return action{}, err
	}
	if len(found) == 0 {
		return action{}, audits.ErrNotFound
	}
	return found[0], nil
}

// ofFixer is the row of table fixers that belongs to an action, if there is one. A person of the company who was a
// fixer from outside before can still be there with only their email.
const ofFixer = ` FROM fixers f WHERE f.company_id = actions.company_id AND f.archived_at IS NULL
	AND (f.user_id = actions.fixer_user_id OR f.email = coalesce(actions.fixer_email, (SELECT email FROM users WHERE id = actions.fixer_user_id)))
	ORDER BY f.user_id IS NULL LIMIT 1`

// fromFixer is what an action takes over from its fixer when it gets them.
const fromFixer = `department_id = coalesce((SELECT f.department_id` + ofFixer + `),
	(SELECT s.department_id FROM audits d JOIN sites s ON s.id = d.site_id WHERE d.id = actions.audit_id)),
	copy_to = coalesce((SELECT f.cc` + ofFixer + `), '[]')`

// Give makes the actions of an audit that is finished count: from now on they are in the lists and somebody has to fix them.
func (s *Service) Give(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport, _ bool) error {
	if len(report.Actions) == 0 {
		return nil
	}
	questions := map[string]string{}
	for _, section := range report.Content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				questions[q.ID] = q.Text
			}
		}
	}
	who := Who{Person: access.Person{CompanyID: companyID, ID: report.Auditor.ID}}
	if err := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, who.ID).Scan(&who.Email); err != nil {
		return err
	}
	now := db.Time(s.now())
	for _, a := range report.Actions {
		if a.Given {
			continue // since the audit was finished before
		}
		if a.FixerEmail != "" {
			if err := s.toPerson(ctx, tx, companyID, a.ID, a.FixerEmail); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE actions SET given_at = ?1, given_by = ?2, question = ?3, search_key = fold(?3 || char(10) || text), source_answer = (SELECT value FROM answers WHERE audit_id = actions.audit_id AND question_id = actions.question_id), `+fromFixer+`
			 WHERE id = ?4`, now, report.Auditor.ID, questions[a.QuestionID], a.ID); err != nil {
			return err
		}
		// The first line of the history has the id of the action, as the ones from before there was a history.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO action_events (id, action_id, company_id, rev, what, status, date, user_id, at) VALUES (?1, ?1, ?2, ?3, 'given', 'open', ?4, ?5, ?6)`,
			a.ID, companyID, a.Rev, a.DueDate, report.Auditor.ID, now); err != nil {
			return err
		}
		given, err := s.find(ctx, tx, who, a.ID)
		if err != nil {
			return err
		}
		if err := s.tell(ctx, tx, who, given, a.ID, model.ActionStepGiven); err != nil {
			return err
		}
	}
	return nil
}

// toPerson gives an action with a typed email to the person of the company it belongs to, if it does. They sign in like
// everybody else. An approval that the action needed already stays.
func (s *Service) toPerson(ctx context.Context, tx *sql.Tx, companyID, id, email string) error {
	userID, err := userWith(ctx, tx, companyID, email)
	if err != nil || userID == "" {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE actions SET fixer_user_id = ?, fixer_email = NULL WHERE id = ?`, userID, id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE actions SET approval_required = max(approval_required, coalesce((SELECT f.approval_required`+ofFixer+`), 0)) WHERE id = ?`, id)
	return err
}

// userWith returns who of the company signs in with this email, or nothing.
func userWith(ctx context.Context, q db.Queryer, companyID, email string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM users WHERE company_id = ? AND email = ? AND disabled_at IS NULL`, companyID, auth.CleanEmail(email)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// MailJob is the kind of job that sends one email about one step to one address. Its payload is a MailPayload.
const MailJob = "action-mail"

type MailPayload struct {
	CompanyID string `json:"companyId"`
	ActionID  string `json:"actionId"`
	EventID   string `json:"eventId"`
	Email     string `json:"email"`
	// Part is what this person has to do with the action.
	Part Part `json:"part"`
}

type Part string

const (
	PartFixer Part = "fixer"
	PartGiver Part = "giver"
	// PartAsked is who is asked to check a fix.
	PartAsked Part = "asked"
	// PartCopy is somebody who gets a copy of what the fixer gets. There is never a link in it.
	PartCopy Part = "copy"
)

// asks says whether a step waits for an answer: a request for more time for one of whoever gave the action, and a fix
// for one of whoever is asked to check it. Only they get an email about it.
func asks(step model.ActionStep, to model.ActionStatus) bool {
	return step == model.ActionStepAskTime || step == model.ActionStepFixed && to == waiting
}

// tell asks for the emails about a step: one for each person, and none for the one who took it.
func (s *Service) tell(ctx context.Context, tx *sql.Tx, who Who, a action, eventID string, step model.ActionStep) error {
	told := map[string]bool{who.Email: true}
	add := func(email string, part Part) error {
		if told[email] {
			return nil
		}
		told[email] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO action_mails (event_id, email, updated_at) VALUES (?, ?, ?)`, eventID, email, db.Time(s.now())); err != nil {
			return err
		}
		return jobs.Add(ctx, tx, MailJob, MailJob+":"+eventID+":"+email, MailPayload{who.CompanyID, a.ID, eventID, email, part}, s.now())
	}
	asked := asks(step, a.Status)
	if !asked && a.reachable && a.address != who.Email {
		if err := add(a.address, PartFixer); err != nil {
			return err
		}
		var copies string
		if err := tx.QueryRowContext(ctx, `SELECT copy_to FROM actions WHERE id = ?`, a.ID).Scan(&copies); err != nil {
			return err
		}
		var emails []string
		if err := json.Unmarshal([]byte(copies), &emails); err != nil {
			return err
		}
		for _, email := range emails {
			if step == model.ActionStepNewLink {
				break
			}
			if err := add(email, PartCopy); err != nil {
				return err
			}
		}
	}
	if !asked && a.Status != closed {
		return nil
	}
	if asked && a.Status == waiting {
		checks, err := personOf(ctx, tx, "asked_id", who.CompanyID, a.ID)
		if err != nil || checks.byLink() {
			return err
		}
		return add(checks.Email, PartAsked)
	}
	giver, err := personOf(ctx, tx, "given_by", who.CompanyID, a.ID)
	if err != nil || giver.byLink() || asked && !giver.Can(model.MayApproveActions, a.place) {
		return err
	}
	return add(giver.Email, PartGiver)
}

// personOf returns who a column of an action names, or nobody when their account is off.
func personOf(ctx context.Context, q db.Queryer, column, companyID, id string) (Who, error) {
	who := Who{Person: access.Person{CompanyID: companyID}}
	var may string
	err := q.QueryRowContext(ctx, `SELECT u.id, u.email, `+access.Column+` FROM actions a JOIN users u ON u.id = a.`+column+` WHERE a.id = ? AND a.company_id = ? AND u.disabled_at IS NULL`, id, companyID).
		Scan(&who.ID, &who.Email, &may)
	if errors.Is(err, sql.ErrNoRows) {
		return who, nil
	}
	if err == nil {
		who.Access, err = access.Read(may)
	}
	return who, err
}
