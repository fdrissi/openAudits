package actions_test

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

const outside = "contractor@outside.example"

// kit is the sample company with a finished audit: question "Fire log up to date" gave Tom an action and somebody
// outside another one. Amara is the owner, Priya gave them, and Joel has nothing to do with them.
type kit struct {
	t                               *testing.T
	db                              *db.DB
	actions                         *actions.Service
	audits                          *audits.Service
	now                             time.Time
	company, audit                  string
	tomHas, outsideHas              string
	amara, tom, priya, joel, byLink actions.Who
	other                           testkit.Other
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, db: testkit.Sample(t), now: testkit.Start}
	k.other = testkit.Elsewhere(t, k.db)
	clock := func() time.Time { return k.now }
	k.actions = actions.New(k.db, testkit.Secret, clock)
	k.audits = audits.New(k.db, slog.New(slog.DiscardHandler), clock)
	k.audits.OnFinish(k.actions.Give)
	k.scan(`SELECT company_id FROM users WHERE is_owner = 1`, &k.company)
	for name, who := range map[string]*actions.Who{"Amara": &k.amara, "Tom": &k.tom, "Priya": &k.priya, "Joel": &k.joel} {
		k.scan(`SELECT id, email FROM users WHERE first_name = '`+name+`'`, &who.ID, &who.Email)
		who.Person = testkit.Who(t, k.db, who.ID)
	}
	k.exec(`UPDATE users SET password_hash = 'x' WHERE password_hash = '' AND company_id = ?`, k.company)
	action := model.ActionDetails{QuestionID: "Fire log up to date", Text: "Fill in the log", Priority: model.PriorityMedium, DueDate: "2027-01-14"}
	mine, theirs := action, action
	mine.FixerUserID, theirs.FixerEmail = k.tom.ID, outside
	audit, ids := testkit.FinishedWith(t, k.db, k.audits, []model.ActionDetails{mine, theirs}, "Fire log up to date")
	k.audit, k.tomHas, k.outsideHas = audit, ids[0], ids[1]
	k.exec(`UPDATE actions SET given_by = ? WHERE audit_id = ?`, k.priya.ID, audit)
	k.byLink = actions.Who{Person: access.Person{CompanyID: k.company}, ActionID: k.outsideHas, Email: outside}
	return k
}

// stranger is an owner of another company.
func (k *kit) stranger() actions.Who {
	return actions.Who{Person: access.Person{CompanyID: "other", ID: k.other.Person, Access: access.App("other").Access}}
}

func (k *kit) exec(query string, args ...any) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), query, args...); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) scan(query string, into ...any) {
	k.t.Helper()
	if err := k.db.Read.QueryRowContext(k.t.Context(), query).Scan(into...); err != nil {
		k.t.Fatal(query, err)
	}
}

func (k *kit) count(query string) int {
	k.t.Helper()
	var n int
	k.scan(query, &n)
	return n
}

// photo is one of the fix that has arrived.
func (k *kit) photo(who actions.Who, action string) string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.actions.SavePhoto(k.t.Context(), who, id, model.FileDetails{
		ActionID: action, Kind: model.FileKindPhoto, Name: "fix.jpg", Size: 9, SHA256: strings.Repeat("ab", 32), TakenAt: db.Time(k.now), Rev: 1,
	}); err != nil {
		k.t.Fatal(err)
	}
	k.exec(`UPDATE files SET stored_at = ? WHERE id = ?`, db.Time(k.now), id)
	return id
}

// change fills in what every step needs, on top of what the test says.
func (k *kit) change(rev int, step model.ActionStep, set func(*model.ActionChange)) model.ActionChange {
	c := model.ActionChange{Rev: rev, Step: step, Text: "A few words", At: db.Time(k.now)}
	switch step {
	case model.ActionStepFixed:
		c.Date = "2027-01-11"
	case model.ActionStepAskTime:
		c.Date = "2027-01-20"
	case model.ActionStepAnswerTime:
		c.Answer = model.TimeAnswerYes
	case model.ActionStepChangeDate:
		c.Date = "2027-01-25"
	case model.ActionStepFixer:
		c.FixerEmail = "somebody-else@outside.example"
	}
	if set != nil {
		set(&c)
	}
	return c
}

// take takes a step that must work.
func (k *kit) take(who actions.Who, id string, step model.ActionStep, set func(*model.ActionChange)) model.ActionDetail {
	k.t.Helper()
	rev := k.count(`SELECT rev FROM actions WHERE id = '` + id + `'`)
	c := k.change(rev, step, set)
	if step == model.ActionStepFixed && len(c.Photos) == 0 {
		c.Photos = []string{k.photo(who, id)}
	}
	got, err := k.actions.Change(k.t.Context(), who, id, testkit.NewID(), c)
	if err != nil {
		k.t.Fatal(step, err)
	}
	return got
}

// copyOf makes one more action like another, in the status that is wanted.
func (k *kit) copyOf(id string, status model.ActionStatus, approval bool) string {
	k.t.Helper()
	made := testkit.NewID()
	k.exec(`INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, priority, due_date, status, rev, created_at, updated_at,
			approval_required, given_at, given_by, question, priority_id, priority_name, priority_colour, fixed_on, closed_at)
		SELECT ?1, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, priority, due_date, ?2, 1, created_at, updated_at,
			?3, given_at, given_by, question, priority_id, priority_name, priority_colour, iif(?2 IN ('waiting', 'closed'), '2027-01-11', NULL), iif(?2 = 'closed', given_at, NULL)
		FROM actions WHERE id = ?4`, made, status, approval, id)
	k.exec(`INSERT INTO action_events (id, action_id, company_id, rev, what, status, user_id, at) SELECT id, id, company_id, 1, 'given', status, given_by, given_at FROM actions WHERE id = ?`, made)
	return made
}

func (k *kit) events(id string) int {
	return k.count(`SELECT count(*) FROM action_events WHERE action_id = '` + id + `'`)
}

func (k *kit) mails(id string) string {
	k.t.Helper()
	var got string
	k.scan(`SELECT coalesce(group_concat(e.what || ' ' || m.email, ', ' ORDER BY e.rev, m.email), '') FROM action_mails m JOIN action_events e ON e.id = m.event_id WHERE e.action_id = '`+id+`'`, &got)
	return got
}

// field returns what a refusal says about one field.
func field(t *testing.T, err error, name string) string {
	t.Helper()
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) {
		t.Errorf("got %v, want a refusal", err)
		return ""
	}
	return refusal.Fields[name]
}
