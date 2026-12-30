package actions_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// rule makes one for every fix, or for those at the site of the audit.
func (k *kit) rule(kind model.ApprovalKind, approver string, here bool) string {
	k.t.Helper()
	id := testkit.NewID()
	k.exec(`INSERT INTO approval_rules (id, company_id, kind, approver_id, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?5)`, id, k.company, kind, approver, db.Time(k.now))
	if here {
		k.exec(`INSERT INTO approval_rule_places (rule_id, site_id) SELECT ?, site_id FROM audits WHERE id = ?`, id, k.audit)
	}
	return id
}

// mayApprove gives people a role that approves fixes at every site, without seeing all actions, and nothing else.
func (k *kit) mayApprove(people ...*actions.Who) {
	k.t.Helper()
	role, rule := testkit.NewID(), testkit.NewID()
	k.exec(`INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at) VALUES (?1, ?2, ?1, ?1, 'permissions', '["approve_actions"]', '', '')`, rule, k.company)
	k.exec(`INSERT INTO roles (id, company_id, name, name_key, type, created_at, updated_at) VALUES (?1, ?2, ?1, ?1, 'auditor', '', '')`, role, k.company)
	k.exec(`INSERT INTO role_access_rules (role_id, rule_id) VALUES (?, ?)`, role, rule)
	for _, who := range people {
		k.exec(`UPDATE users SET role_id = ? WHERE id = ?`, role, who.ID)
		who.Person = testkit.Who(k.t, k.db, who.ID)
	}
}

func (k *kit) asked(id string) string {
	k.t.Helper()
	var name string
	k.scan(`SELECT coalesce((SELECT u.first_name FROM actions a JOIN users u ON u.id = a.asked_id WHERE a.id = '`+id+`'), '')`, &name)
	return name
}

func TestARuleAsksForTheCheckOfAFix(t *testing.T) {
	k := newKit(t)
	k.mayApprove(&k.joel, &k.priya)
	k.exec(`UPDATE actions SET given_by = ?`, k.amara.ID)
	k.rule(model.ApprovalKindActions, k.priya.ID, false)
	k.rule(model.ApprovalKindActions, k.joel.ID, true)

	before, err := k.actions.Get(t.Context(), k.tom, k.tomHas)
	if err != nil || !before.NeedsApproval {
		t.Fatalf("the fixer is not told that it needs approval: %+v, %v", before, err)
	}
	if _, err := k.actions.Get(t.Context(), k.joel, k.tomHas); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("Joel sees it before anybody asks: %v", err)
	}
	if got := k.take(k.tom, k.tomHas, model.ActionStepFixed, nil); got.Status != waiting || got.AskedName != "Joel Marsh" || got.May.Approve {
		t.Errorf("%s, asked %q, %+v", got.Status, got.AskedName, got.May)
	}
	if got, want := k.mails(k.tomHas), "given tom@northside.example, fixed joel@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	if _, err := k.actions.Get(t.Context(), k.priya, k.tomHas); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("Priya sees it, who is not asked: %v", err)
	}
	if got := k.take(k.joel, k.tomHas, model.ActionStepApprove, nil); got.Status != closed || got.AskedName != "" {
		t.Errorf("%s, asked %q", got.Status, got.AskedName)
	}
}

// The rule that counts is the one there is when the fix comes in, and one that goes away meanwhile approves nothing.
func TestARuleThatChangesWhileAnActionIsOpen(t *testing.T) {
	k := newKit(t)
	k.mayApprove(&k.joel)
	rule := k.rule(model.ApprovalKindActions, k.joel.ID, false)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, nil)
	k.exec(`UPDATE approval_rules SET archived_at = 'x' WHERE id = ?`, rule)
	if got, err := k.actions.Get(t.Context(), k.amara, k.tomHas); err != nil || got.Status != waiting || !got.NeedsApproval {
		t.Errorf("%s, %v", got.Status, err)
	}
	if got := k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil); got.Status != closed {
		t.Errorf("%s without a rule, want closed", got.Status)
	}
}

func TestNobodyChecksTheirOwnFix(t *testing.T) {
	k := newKit(t)
	k.mayApprove(&k.joel, &k.tom)
	k.rule(model.ApprovalKindActions, k.tom.ID, false)
	// Tom is asked by the rule and has the action.
	if got := k.take(k.tom, k.tomHas, model.ActionStepFixed, nil); got.AskedName != "Amara Osei" || got.May.Approve {
		t.Errorf("asked %q, %+v", got.AskedName, got.May)
	}
	if _, err := k.actions.Change(t.Context(), k.tom, k.tomHas, testkit.NewID(), k.change(2, model.ActionStepApprove, nil)); !errors.Is(err, actions.ErrNotAllowed) {
		t.Errorf("Tom approves it: %v", err)
	}
	// Tom says it for somebody else.
	k.exec(`UPDATE actions SET given_by = ?`, k.tom.ID)
	k.take(k.tom, k.outsideHas, model.ActionStepFixed, nil)
	if got := k.asked(k.outsideHas); got != "Amara" {
		t.Errorf("asked %q", got)
	}
	k.take(k.amara, k.outsideHas, model.ActionStepSendBack, nil)
	k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil)
	if got := k.asked(k.outsideHas); got != "Tom" {
		t.Errorf("asked %q after somebody else fixed it", got)
	}
}

func TestSomebodyElseIsAskedToCheck(t *testing.T) {
	k := newKit(t)
	k.mayApprove(&k.joel)
	k.rule(model.ApprovalKindActions, k.joel.ID, false)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, nil)
	k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil)
	k.take(k.joel, k.outsideHas, model.ActionStepApprove, nil)
	k.exec(`UPDATE users SET role_id = (SELECT role_id FROM users WHERE id = ?) WHERE id = ?`, k.priya.ID, k.joel.ID)
	for range 2 {
		if err := k.db.Tx(t.Context(), func(tx *sql.Tx) error { return actions.AskAgain(t.Context(), tx, k.company, k.now) }); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := k.mails(k.tomHas), "given tom@northside.example, fixed joel@northside.example, fixed owner@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	about, err := k.actions.About(t.Context(), actions.MailPayload{CompanyID: k.company, ActionID: k.tomHas, EventID: k.last(k.tomHas), Email: k.joel.Email, Part: actions.PartAsked})
	if about != nil || err != nil {
		t.Errorf("the email to Joel still goes: %+v, %v", about, err)
	}
	k.joel.Person = testkit.Who(t, k.db, k.joel.ID)
	for _, id := range []string{k.tomHas, k.outsideHas} {
		if _, err := k.actions.Get(t.Context(), k.joel, id); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("Joel still sees it: %v", err)
		}
	}
}

func (k *kit) last(id string) string {
	k.t.Helper()
	var event string
	k.scan(`SELECT id FROM action_events WHERE action_id = '`+id+`' ORDER BY rev DESC LIMIT 1`, &event)
	return event
}

// An audit that was sent back and is finished again gives out only what is new.
func TestASecondFinishGivesOnlyWhatIsNew(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, k.priya.ID)
	k.rule(model.ApprovalKindAudits, k.priya.ID, false)
	action := model.ActionDetails{QuestionID: "Fire log up to date", Text: "Fill in the log", FixerUserID: k.tom.ID, Priority: model.PriorityMedium, DueDate: "2027-01-14"}
	audit, ids := testkit.FinishedWith(t, k.db, k.audits, []model.ActionDetails{action}, "Fire log up to date")
	if r, err := k.audits.Decide(t.Context(), testkit.Who(t, k.db, k.priya.ID), audit, 1, model.Decide{Decision: model.DecisionSentBack, Comment: "The lock too"}); err != nil || r.Status != model.AuditStatusSentBack {
		t.Fatalf("%s, %v", r.Status, err)
	}
	k.take(k.tom, ids[0], model.ActionStepStart, nil)
	events, mails := k.events(ids[0]), k.mails(ids[0])

	fresh := testkit.NewID()
	action.AuditID, action.Text, action.Rev = audit, "Lock it too", 1
	k.scan(`SELECT question_id FROM actions WHERE id = '`+ids[0]+`'`, &action.QuestionID)
	if _, err := k.audits.SaveAction(t.Context(), k.amara.Person, fresh, action); err != nil {
		t.Fatal(err)
	}
	f := model.Finish{Answers: map[string]int{}, Actions: map[string]int{ids[0]: 1, fresh: 1}, Files: map[string]model.FileState{}, Result: model.ResultPassed, Round: 1,
		FinishedAt: db.Time(k.now), Signature: model.Signature{Name: "Amara Osei", SignedAt: db.Time(k.now)}}
	var answers string
	k.scan(`SELECT json_group_object(question_id, rev) FROM answers WHERE audit_id = '`+audit+`'`, &answers)
	if err := json.Unmarshal([]byte(answers), &f.Answers); err != nil {
		t.Fatal(err)
	}
	if r, err := k.audits.Finish(t.Context(), k.amara.Person, audit, f); err != nil || r.Status != model.AuditStatusWaiting {
		t.Fatalf("%s, %v", r.Status, err)
	}
	if k.events(ids[0]) != events || k.mails(ids[0]) != mails {
		t.Errorf("given again: %d events, emails %s", k.events(ids[0]), k.mails(ids[0]))
	}
	if got, err := k.actions.Get(t.Context(), k.tom, ids[0]); err != nil || got.Status != inProgress {
		t.Errorf("%s, %v", got.Status, err)
	}
	if got := k.mails(fresh); got != "given tom@northside.example" {
		t.Errorf("the new one: emails %q", got)
	}
}
