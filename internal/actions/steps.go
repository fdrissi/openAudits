package actions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

// maxPhotos is how many photos of the fix one action can have, and maxSent how many can be on their way to one.
const (
	maxPhotos = 10
	maxSent   = 20
)

const (
	open       = model.ActionStatusOpen
	inProgress = model.ActionStatusInProgress
	waiting    = model.ActionStatusWaiting
	closed     = model.ActionStatusClosed
)

// rule is what a step needs. Without a to, the status stays as it is.
type rule struct {
	from []model.ActionStatus
	to   model.ActionStatus
	// approver is for who may approve. The other steps are for who fixes it, and for who may approve.
	approver bool
	// text says what to write when there is none and it has to be there.
	text   string
	photos bool
	// mails says that somebody gets an email about it.
	mails bool
}

var rules = map[model.ActionStep]rule{
	model.ActionStepStart:   {from: []model.ActionStatus{open}, to: inProgress, photos: true},
	model.ActionStepStop:    {from: []model.ActionStatus{inProgress}, to: open, photos: true},
	model.ActionStepComment: {from: []model.ActionStatus{open, inProgress, waiting}, text: "Write a comment first.", photos: true},
	// Closed, or waiting when somebody has to approve it.
	model.ActionStepFixed:      {from: []model.ActionStatus{open, inProgress}, to: closed, text: "Write what you did.", photos: true, mails: true},
	model.ActionStepApprove:    {from: []model.ActionStatus{waiting}, to: closed, approver: true, mails: true},
	model.ActionStepSendBack:   {from: []model.ActionStatus{waiting}, to: inProgress, approver: true, text: "Write what still needs doing.", mails: true},
	model.ActionStepOpenAgain:  {from: []model.ActionStatus{closed}, to: inProgress, approver: true, text: "Write why it is open again.", mails: true},
	model.ActionStepAskTime:    {from: []model.ActionStatus{open, inProgress}, text: "Say why you need more time.", mails: true},
	model.ActionStepAnswerTime: {from: []model.ActionStatus{open, inProgress}, approver: true, mails: true},
	model.ActionStepChangeDate: {from: []model.ActionStatus{open, inProgress}, approver: true, mails: true},
	model.ActionStepFixer:      {from: []model.ActionStatus{open, inProgress}, approver: true, mails: true},
	model.ActionStepNewLink:    {from: []model.ActionStatus{open, inProgress, waiting}, approver: true, mails: true},
}

// Leads says which status a step makes of another one, and whether it can be taken from there. approval is whether
// somebody has to approve a fix. The web app has the same in web/src/actions.ts, and testdata/actions the cases for both.
func Leads(step model.ActionStep, from model.ActionStatus, approval bool) (model.ActionStatus, bool) {
	rule := rules[step]
	if !slices.Contains(rule.from, from) {
		return from, false
	}
	return rule.leads(step, from, approval), true
}

func (r rule) leads(step model.ActionStep, from model.ActionStatus, approval bool) model.ActionStatus {
	switch {
	case r.to == "":
		return from
	case step == model.ActionStepFixed && approval:
		return waiting
	}
	return r.to
}

// is says what an action is, for a step that does not fit.
var is = map[model.ActionStatus]string{
	open:       "This action is open",
	inProgress: "This action is in progress",
	waiting:    "This action is waiting for approval",
	closed:     "This action is closed",
}

func refuse(field, message string) error {
	return &audits.Refusal{First: message, Fields: map[string]string{field: message}}
}

// Change takes one step with an action, and returns the action as it is after it. The same change a second time, and
// a step to where the action is already, change nothing.
func (s *Service) Change(ctx context.Context, who Who, id, changeID string, c model.ActionChange) (model.ActionDetail, error) {
	var out model.ActionDetail
	err := s.change(ctx, who, func(tx *sql.Tx, who Who) error {
		a, err := s.find(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !audits.ValidID(changeID) {
			return audits.ErrNotFound
		}
		done, err := s.taken(ctx, tx, who, a, changeID, c)
		if err != nil {
			return err
		}
		if !done {
			if err := s.step(ctx, tx, who, a, changeID, c); err != nil {
				var conflict *ConflictError
				if errors.As(err, &conflict) {
					now, readErr := s.detail(ctx, tx, who, id)
					conflict.Now = now
					return errors.Join(readErr, err)
				}
				return err
			}
		}
		out, err = s.detail(ctx, tx, who, id)
		return err
	})
	return out, err
}

// taken says whether this step was taken already: by this very change, by the same person just before it, or because
// the action is there and nothing of this change would be lost.
func (s *Service) taken(ctx context.Context, tx *sql.Tx, who Who, a action, changeID string, c model.ActionChange) (bool, error) {
	var actionID, userID, email string
	err := tx.QueryRowContext(ctx, `SELECT action_id, coalesce(user_id, ''), coalesce(email, '') FROM action_events WHERE id = ?`, changeID).Scan(&actionID, &userID, &email)
	if err == nil {
		if actionID != a.ID || userID != who.ID || who.byLink() && email != who.Email {
			return false, audits.ErrNotFound
		}
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	rule, known := rules[c.Step]
	if !known {
		return false, refuse("step", "This app is out of date. Reload it and try again.")
	}
	if rule.approver && !a.May.Approve || !rule.approver && !a.May.Fix {
		return false, ErrNotAllowed
	}
	if rule.to == "" || rule.leads(c.Step, a.Status, a.NeedsApproval) != a.Status || len(c.Photos) > 0 {
		return false, nil
	}
	if c.Text == "" {
		return true, nil
	}
	var what model.ActionStep
	var text string
	if err := tx.QueryRowContext(ctx, `SELECT what, text, coalesce(user_id, ''), coalesce(email, '') FROM action_events WHERE action_id = ? ORDER BY rev DESC LIMIT 1`, a.ID).
		Scan(&what, &text, &userID, &email); err != nil {
		return false, err
	}
	return what == c.Step && text == c.Text && userID == who.ID && (!who.byLink() || email == who.Email), nil
}

func (s *Service) step(ctx context.Context, tx *sql.Tx, who Who, a action, changeID string, c model.ActionChange) error {
	rule := rules[c.Step]
	if c.Rev != a.Rev {
		return &ConflictError{}
	}
	to, fits := Leads(c.Step, a.Status, a.NeedsApproval)
	if !fits {
		return refuse("step", is[a.Status]+", so this cannot be done with it now.")
	}
	needsText := rule.text
	if c.Step == model.ActionStepAnswerTime && c.Answer == model.TimeAnswerNo {
		needsText = "Write why there is no more time."
	}
	switch {
	case needsText != "" && scoring.Blank(c.Text):
		return refuse("text", needsText)
	case utf8.RuneCountInString(c.Text) > validation.MaxText:
		return refuse("text", "This is too long. Use up to 10,000 characters.")
	case len(c.Photos) > 0 && !rule.photos:
		return refuse("photos", "Photos do not belong to this step.")
	}
	phoneAt, err := db.ParseTime(c.At)
	if err != nil {
		return refuse("at", "The time of this change cannot be read.")
	}

	event := model.ActionEvent{ID: changeID, What: c.Step, Status: to, Text: c.Text}
	now := s.now()
	today := now.In(zoneOf(a.TimeZone)).Format(time.DateOnly)
	switch c.Step {
	case model.ActionStepFixed:
		if !validation.ValidDate(c.Date) {
			return refuse("date", "Pick a date.")
		}
		if c.Date > today {
			return refuse("date", "Pick today or an earlier day.")
		}
		event.Date = c.Date
	case model.ActionStepAskTime:
		if a.AskedDate != "" {
			return refuse("step", "Somebody asked for more time already. Wait for the answer.")
		}
		if !validation.ValidDate(c.Date) || c.Date <= a.DueDate {
			return refuse("date", "Pick a date after the due date.")
		}
		event.Date = c.Date
	case model.ActionStepAnswerTime:
		if a.AskedDate == "" {
			return refuse("step", "Nobody asks for more time any more.")
		}
		event.Answer = c.Answer
		switch c.Answer {
		case model.TimeAnswerYes:
			event.Date = a.AskedDate
		case model.TimeAnswerOther:
			if !validation.ValidDate(c.Date) || c.Date < today {
				return refuse("date", "Pick today or a later day.")
			}
			event.Date = c.Date
		case model.TimeAnswerNo:
			event.Date = a.DueDate
		default:
			return refuse("answer", "Say yes or no, or pick another date.")
		}
	case model.ActionStepChangeDate:
		if !validation.ValidDate(c.Date) || c.Date < today {
			return refuse("date", "Pick today or a later day.")
		}
		if c.Date == a.DueDate {
			return refuse("date", "Pick a different date. It is due on this one already.")
		}
		event.Date = c.Date
		if a.AskedDate != "" {
			event.Answer = model.TimeAnswerOther
		}
	case model.ActionStepNewLink:
		if a.login {
			return refuse("step", a.FixerName+" signs in and does not need a link.")
		}
	case model.ActionStepFixer:
		if event.Text, err = s.newFixer(ctx, tx, who.CompanyID, a, c); err != nil {
			return err
		}
	}

	var userID, email any = who.ID, nil
	if who.byLink() {
		userID, email = nil, who.Email
	}
	var onPhone any
	if gap := phoneAt.Sub(now).Abs(); gap > time.Minute {
		onPhone = db.Time(phoneAt)
	}
	at := db.Time(now)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO action_events (id, action_id, company_id, rev, what, status, text, date, answer, user_id, email, at, phone_at) VALUES (?, ?, ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), ?, ?, ?, ?)`,
		changeID, a.ID, who.CompanyID, a.Rev+1, c.Step, event.Status, event.Text, event.Date, event.Answer, userID, email, at, onPhone); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE actions SET rev = rev + 1, status = ?, updated_at = ? WHERE id = ?`, event.Status, at, a.ID); err != nil {
		return err
	}
	if err := s.keepPhotos(ctx, tx, who, a.ID, changeID, c.Step, c.Photos); err != nil {
		return err
	}
	if err := s.apply(ctx, tx, who, a, event, at, userID); err != nil {
		return err
	}
	if !rule.mails {
		return nil
	}
	after, err := s.find(ctx, tx, who, a.ID)
	if err != nil {
		return err
	}
	return s.tell(ctx, tx, who, after, changeID, c.Step)
}

// apply stores what a step changes besides the status.
func (s *Service) apply(ctx context.Context, tx *sql.Tx, who Who, a action, event model.ActionEvent, at string, userID any) error {
	run := func(query string, args ...any) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}
	drop := func() error {
		return run(`UPDATE action_requests SET state = 'dropped' WHERE action_id = ? AND state = 'open'`, a.ID)
	}
	switch event.What {
	case model.ActionStepFixed:
		if err := errors.Join(drop(), run(`UPDATE actions SET fixed_on = ? WHERE id = ?`, event.Date, a.ID)); err != nil {
			return err
		}
		if event.Status == waiting {
			return s.askFor(ctx, tx, who, a)
		}
	case model.ActionStepSendBack, model.ActionStepOpenAgain:
		return run(`UPDATE actions SET fixed_on = NULL, closed_at = NULL, closed_by = NULL WHERE id = ?`, a.ID)
	case model.ActionStepAskTime:
		return run(`INSERT INTO action_requests (id, action_id, new_date, reason) VALUES (?, ?, ?, ?)`, event.ID, a.ID, event.Date, event.Text)
	// Another date is an answer to whoever asked for more time.
	case model.ActionStepAnswerTime, model.ActionStepChangeDate:
		return errors.Join(
			run(`UPDATE action_requests SET state = ? WHERE action_id = ? AND state = 'open'`, event.Answer, a.ID),
			run(`UPDATE actions SET due_date = ? WHERE id = ?`, event.Date, a.ID))
	case model.ActionStepFixer:
		return errors.Join(drop(), run(`UPDATE action_links SET ends_at = ? WHERE action_id = ? AND (ends_at IS NULL OR ends_at > ?)`, at, a.ID, at))
	}
	if event.Status == closed {
		if err := run(`UPDATE actions SET closed_at = ?, closed_by = ? WHERE id = ?`, at, userID, a.ID); err != nil {
			return err
		}
		return s.dropUnused(ctx, tx, a.ID)
	}
	return nil
}

// newFixer gives an action to somebody else, and returns their name. The email of a person of the company means that person.
func (s *Service) newFixer(ctx context.Context, tx *sql.Tx, companyID string, a action, c model.ActionChange) (string, error) {
	userID, email := c.FixerUserID, auth.CleanEmail(c.FixerEmail)
	if email != "" && userID == "" {
		person, err := userWith(ctx, tx, companyID, email)
		if err != nil {
			return "", err
		}
		if person != "" {
			userID, email = person, ""
		}
	}
	switch {
	case (userID == "") == (email == ""):
		return "", refuse("fixer", "Choose who fixes it.")
	case userID == a.fixerUserID && email == a.fixerEmail:
		return "", refuse("fixer", a.FixerName+" has this action already.")
	case email != "":
		if auth.CheckEmail(email) != nil {
			return "", refuse("fixer", "Enter an email address, such as name@company.com")
		}
	default:
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ? AND disabled_at IS NULL AND company_id = ?`, userID, companyID).Scan(new(int))
		if errors.Is(err, sql.ErrNoRows) {
			return "", refuse("fixer", "Choose a person from the list.")
		}
		if err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE actions SET fixer_user_id = nullif(?, ''), fixer_email = nullif(?, '') WHERE id = ?`, userID, email, a.ID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE actions SET `+fromFixer+`, approval_required = coalesce((SELECT f.approval_required`+ofFixer+`), 0) WHERE id = ?`, a.ID); err != nil {
		return "", err
	}
	var name string
	err := tx.QueryRowContext(ctx,
		`SELECT coalesce(trim(u.first_name || ' ' || u.last_name), (SELECT f.name`+ofFixer+`), fixer_email)
		 FROM actions LEFT JOIN users u ON u.id = fixer_user_id WHERE actions.id = ?`, a.ID).Scan(&name)
	return name, err
}

// keepPhotos adds photos of the fix to the step they came with. A fix needs at least one, now or from before.
func (s *Service) keepPhotos(ctx context.Context, tx *sql.Tx, who Who, actionID, changeID string, step model.ActionStep, ids []string) error {
	missing := &audits.MissingError{Missing: model.Missing{Answers: []string{}, Actions: []string{}, Files: []string{}}}
	for _, id := range ids {
		sent, args := sentBy(who)
		result, err := tx.ExecContext(ctx,
			`UPDATE files SET event_id = ? WHERE id = ? AND action_id = ? AND company_id = ? AND event_id IS NULL AND archived_at IS NULL AND stored_at IS NOT NULL AND `+sent,
			append([]any{changeID, id, actionID, who.CompanyID}, args...)...)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			missing.Files = append(missing.Files, id)
		}
	}
	if len(missing.Files) > 0 {
		return missing
	}
	var photos int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE action_id = ? AND event_id IS NOT NULL`, actionID).Scan(&photos); err != nil {
		return err
	}
	if photos > maxPhotos {
		return refuse("photos", fmt.Sprintf("An action can have up to %d photos of the fix. This would make %d.", maxPhotos, photos))
	}
	if step == model.ActionStepFixed && photos == 0 {
		return refuse("photos", "Add a photo of the fix to close it.")
	}
	return nil
}
