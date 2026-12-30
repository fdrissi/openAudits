package audits_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// approving is a company where Tom and Priya may approve audits and Joel does them.
type approving struct {
	*kit
	tom, priya, joel string
	// told is what the hooks heard, in order.
	told []string
}

func newApproving(t *testing.T) *approving {
	t.Helper()
	k := &approving{kit: newKit(t)}
	for name, id := range map[string]*string{"Tom": &k.tom, "Priya": &k.priya, "Joel": &k.joel} {
		k.get(`SELECT id FROM users WHERE first_name = ?`, id, name)
	}
	k.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id IN (?, ?)`, k.tom, k.priya)
	k.audits.OnFinish(func(_ context.Context, _ *sql.Tx, _ string, r model.AuditReport, again bool) error {
		k.told = append(k.told, "finished "+string(r.Status)+map[bool]string{true: " again"}[again])
		return nil
	})
	k.audits.OnRelease(func(_ context.Context, _ *sql.Tx, _ string, r model.AuditReport) error {
		k.told = append(k.told, "released "+string(r.Status))
		return nil
	})
	return k
}

func (k *kit) exec(query string, args ...any) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), query, args...); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) who(id string) access.Person { return testkit.Who(k.t, k.db, id) }

// rule makes one for every audit.
func (k *approving) rule(approver, standIn string, signature bool) string {
	k.t.Helper()
	id := testkit.NewID()
	k.exec(`INSERT INTO approval_rules (id, company_id, kind, approver_id, stand_in_id, signature, created_at, updated_at) VALUES (?1, ?2, 'audits', ?3, nullif(?4, ''), ?5, ?6, ?6)`,
		id, k.company, approver, standIn, signature, db.Time(k.now))
	return id
}

// by starts an audit that somebody else may be the auditor of, with one good answer.
func (k *approving) by(starter, auditor string) string {
	k.t.Helper()
	id, d := testkit.NewID(), k.details(1)
	d.AuditorID = auditor
	if _, err := k.audits.Save(k.t.Context(), k.who(starter), id, d); err != nil {
		k.t.Fatal(err)
	}
	if _, err := k.audits.SaveAnswer(k.t.Context(), k.who(starter), id, "plain", model.AnswerChange{Value: "good", Rev: 1}); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func round(n int, answers, actions map[string]int) model.Finish {
	f := finish(answers, actions)
	f.Round = n
	return f
}

func (k *approving) finish(who, id string, f model.Finish) model.AuditReport {
	k.t.Helper()
	r, err := k.audits.Finish(k.t.Context(), k.who(who), id, f)
	if err != nil {
		k.t.Fatal(err)
	}
	return r
}

func (k *approving) waiting(auditor string) string {
	k.t.Helper()
	id := k.by(auditor, auditor)
	if r := k.finish(auditor, id, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusWaiting {
		k.t.Fatalf("it is %s, want it to wait", r.Status)
	}
	return id
}

// askAgain is what follows every change of what somebody may do.
func (k *approving) askAgain() {
	k.t.Helper()
	if err := k.db.Tx(k.t.Context(), func(tx *sql.Tx) error { return audits.AskAgain(k.t.Context(), tx, k.company, k.now) }); err != nil {
		k.t.Fatal(err)
	}
}

// refused is for somebody who may not decide about their own.
func (k *approving) refused(who, id string, n int) {
	k.t.Helper()
	for _, in := range []model.Decide{yes, back} {
		if _, err := k.decide(who, id, n, in); !errors.Is(err, audits.ErrOwnAudit) {
			k.t.Errorf("%s about their own: %v", in.Decision, err)
		}
	}
	if page, err := k.audits.Approving(k.t.Context(), k.who(who), id); err != nil || !page.Own || page.May {
		k.t.Errorf("the page says own %v, may %v (%v)", page.Own, page.May, err)
	}
}

func (k *approving) decide(who, id string, n int, in model.Decide) (model.AuditReport, error) {
	return k.audits.Decide(k.t.Context(), k.who(who), id, n, in)
}

// asked is the first name of who is asked now.
func (k *approving) asked(id string) string {
	k.t.Helper()
	var name string
	k.get(`SELECT coalesce((SELECT u.first_name FROM audit_approvals p LEFT JOIN users u ON u.id = p.asked_id JOIN audits a ON a.id = p.audit_id AND a.rounds = p.round WHERE p.audit_id = ?), '')`, &name, id)
	return name
}

// mails are the kinds and first names of the emails about an audit, in the order they were asked for.
func (k *approving) mails(id string) string {
	k.t.Helper()
	var all string
	k.get(`SELECT coalesce(group_concat(m.kind || ' ' || u.first_name, ', ' ORDER BY m.id), '') FROM approval_mails m JOIN users u ON u.id = m.user_id WHERE m.audit_id = ?`, &all, id)
	return all
}

var (
	yes  = model.Decide{Decision: model.DecisionApproved}
	back = model.Decide{Decision: model.DecisionSentBack, Comment: " The fridge has no reading. "}
)

func TestApprovedAfterWaiting(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, k.priya, true)
	id := k.waiting(k.joel)
	before, err := k.audits.Report(t.Context(), k.who(k.joel), id)
	if err != nil || before.Approval == nil || before.Approval.AskedName != "Tom Lindqvist" || !before.Approval.Signs || before.Approval.Round != 1 {
		t.Fatalf("%+v, %v", before.Approval, err)
	}
	if got := k.mails(id); got != "asked Tom" {
		t.Errorf("emails: %s", got)
	}
	list, err := k.audits.List(t.Context(), k.who(k.joel), model.AuditFilter{Status: model.AuditStatusWaiting}, "")
	if err != nil || len(list.Audits) != 1 || list.Audits[0].AskedName != "Tom Lindqvist" || list.Waiting != 1 {
		t.Errorf("the list has %+v, %v", list, err)
	}

	for name, c := range map[string]struct {
		in    model.Decide
		field string
	}{
		"no signature":          {yes, "signature"},
		"a signature unnamed":   {model.Decide{Decision: model.DecisionApproved, Signature: &model.Signature{Name: " "}}, "signature"},
		"no comment":            {model.Decide{Decision: model.DecisionSentBack, Comment: " \n "}, "comment"},
		"no decision":           {model.Decide{Comment: "Well"}, "decision"},
		"a comment that is too": {model.Decide{Decision: model.DecisionSentBack, Comment: strings.Repeat("x", 10001)}, "comment"},
	} {
		if _, err := k.decide(k.tom, id, 1, c.in); fields(t, err).Fields[c.field] == "" {
			t.Errorf("%s: %v", name, err)
		}
	}

	k.now = k.now.Add(time.Hour)
	signed := yes
	// Whoever decides signs with their own name, whatever the browser says.
	signed.Signature = &model.Signature{Name: "Priya Nair", SignedAt: "1999-01-01T00:00:00.000Z", Strokes: [][][]float64{{{1, 2}, {3, 4}}}}
	after, err := k.decide(k.tom, id, 1, signed)
	if err != nil {
		t.Fatal(err)
	}
	a := after.Approval
	if after.Status != model.AuditStatusFinished || a.ByName != "Tom Lindqvist" || a.AskedName != "" || a.At != db.Time(k.now) || a.Signed == nil || a.Signed.SignedAt != a.At || a.Signed.Name != "Tom Lindqvist" || len(a.Signed.Strokes) != 1 {
		t.Errorf("approved: %s %+v", after.Status, a)
	}
	// Beside the approval nothing in the auditor's report changes.
	after.Status, after.Approval = before.Status, before.Approval
	if !reflect.DeepEqual(after, before) {
		t.Errorf("the report changed from %+v to %+v", before, after)
	}
	if got := k.mails(id); got != "asked Tom, approved Joel" {
		t.Errorf("emails: %s", got)
	}
	if want := []string{"finished waiting", "released finished"}; !slices.Equal(k.told, want) {
		t.Errorf("told %v, want %v", k.told, want)
	}

	// Once more is the same, and anything else comes too late.
	k.now = k.now.Add(time.Hour)
	if r, err := k.decide(k.tom, id, 1, signed); err != nil || r.Approval.At != a.At {
		t.Errorf("approved twice: %+v, %v", r.Approval, err)
	}
	var decided *audits.DecidedError
	if _, err := k.decide(k.tom, id, 1, back); !errors.As(err, &decided) || decided.Approval.ByName != "Tom Lindqvist" || decided.Approval.Decision != model.DecisionApproved {
		t.Errorf("sent back after approving: %v", err)
	}
	if _, err := k.decide(k.priya, id, 1, signed); !errors.As(err, &decided) {
		t.Errorf("approved by somebody else too: %v", err)
	}
	if len(k.told) != 2 || k.mails(id) != "asked Tom, approved Joel" {
		t.Errorf("told again: %v, %s", k.told, k.mails(id))
	}
}

func TestSentBackAndFinishedAgain(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	id, action, photoID, other := k.by(k.joel, k.joel), testkit.NewID(), testkit.NewID(), testkit.NewID()
	joel := k.who(k.joel)
	save := func(question string, value any, rev int) {
		t.Helper()
		if _, err := k.audits.SaveAnswer(t.Context(), joel, id, question, model.AnswerChange{Value: value, Rev: rev}); err != nil {
			t.Fatal(err)
		}
	}
	save("action", "bad", 1)
	d := k.action(id, "action")
	if _, err := k.audits.SaveAction(t.Context(), joel, action, d); err != nil {
		t.Fatal(err)
	}
	k.fileOf(joel, photoID, photo(id, "plain", 1))
	k.arrive(photoID)
	first := round(0, map[string]int{"plain": 1, "action": 1}, map[string]int{action: 1})
	first.Files = map[string]model.FileState{photoID: {Rev: 1, SHA256: someHash}}
	first.Summary = "First"
	waited := k.finish(k.joel, id, first)
	if len(waited.Files) != 1 || len(waited.Actions) != 1 {
		t.Fatalf("%d photos and %d actions", len(waited.Files), len(waited.Actions))
	}
	if _, err := k.audits.SaveAnswer(t.Context(), joel, id, "plain", model.AnswerChange{Value: "bad", Rev: 2}); !errors.Is(err, audits.ErrFinished) {
		t.Errorf("an answer changed while it waits: %v", err)
	}
	k.exec(`UPDATE actions SET given_at = ? WHERE id = ?`, db.Time(k.now), action) // the hook of the actions does this

	k.now = k.now.Add(time.Hour)
	sent, err := k.decide(k.tom, id, 1, back)
	if err != nil || sent.Status != model.AuditStatusSentBack || sent.Approval.Comment != "The fridge has no reading." || sent.Signature != nil || sent.Summary != "First" || sent.FinishedAt != nil {
		t.Fatalf("sent back: %s %+v %+v, %v", sent.Status, sent.Approval, sent.Signature, err)
	}
	if got := k.mails(id); got != "asked Tom, sent_back Joel" {
		t.Errorf("emails: %s", got)
	}

	// A finish that was on its way from before does not finish it again.
	if late := k.finish(k.joel, id, first); late.Status != model.AuditStatusSentBack {
		t.Errorf("the first finish, sent again, makes it %s", late.Status)
	}

	// The action was given, so the audit does not change it any more. A new one is as ever.
	d.Text, d.Rev = "Something else", 2
	if stored, err := k.audits.SaveAction(t.Context(), joel, action, d); err == nil && stored.Text == "Something else" {
		t.Error("an action that was given changed through the audit")
	}
	fresh := testkit.NewID()
	if _, err := k.audits.SaveAction(t.Context(), joel, fresh, k.action(id, "action")); err != nil {
		t.Fatal(err)
	}
	save("plain", "bad", 2)
	k.fileOf(joel, other, photo(id, "plain", 1))
	k.arrive(other)
	if err := k.audits.RemoveFile(t.Context(), joel, photoID); err != nil {
		t.Fatal(err)
	}
	k.now = k.now.Add(48 * time.Hour)
	again := round(1, map[string]int{"plain": 2, "action": 1}, map[string]int{action: 1, fresh: 1})
	again.Files = map[string]model.FileState{other: {Rev: 1, SHA256: someHash}}
	again.FinishedAt, again.Signature.SignedAt = db.Time(k.now), db.Time(k.now)
	k.exec(`UPDATE approval_rules SET approver_id = ?`, k.priya)
	second := k.finish(k.joel, id, again)
	if second.Status != model.AuditStatusWaiting || second.Approval.Round != 2 || second.Approval.AskedName != "Priya Nair" || second.Outcome.Failed != 2 || len(second.Actions) != 2 || second.Files[0].ID != other {
		t.Errorf("finished again: %s %+v %+v", second.Status, second.Approval, second.Outcome)
	}
	var firstTime, finished string
	k.get(`SELECT first_finished_at FROM audits WHERE id = ?`, &firstTime, id)
	k.get(`SELECT finished_at FROM audits WHERE id = ?`, &finished, id)
	if firstTime != first.FinishedAt || finished != again.FinishedAt {
		t.Errorf("finished first at %s and now at %s", firstTime, finished)
	}
	if want := []string{"finished waiting", "finished waiting again"}; !slices.Equal(k.told, want) {
		t.Errorf("told %v, want %v", k.told, want)
	}

	// The first version stays as it was, for those who may approve.
	kept, err := k.audits.Version(t.Context(), k.who(k.priya), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	kept.Approval, kept.Status = waited.Approval, waited.Status
	if !reflect.DeepEqual(plain(t, kept), plain(t, waited)) {
		t.Errorf("the version is %+v, want %+v", kept, waited)
	}
	for name, who := range map[string]string{"its auditor": k.joel} {
		if _, err := k.audits.Version(t.Context(), k.who(who), id, 1); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s opened the version: %v", name, err)
		}
	}
	if _, err := k.audits.Version(t.Context(), k.who(k.priya), id, 2); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a version that was not sent back: %v", err)
	}
	page, err := k.audits.Approving(t.Context(), k.who(k.priya), id)
	if err != nil || len(page.Versions) != 1 || page.Versions[0].Comment != "The fridge has no reading." || page.Versions[0].ByName != "Tom Lindqvist" || page.Versions[0].AuditorName != "Joel Marsh" || !page.May || page.Own {
		t.Errorf("the page has %+v, %v", page, err)
	}
	if page, err := k.audits.Approving(t.Context(), joel, id); err != nil || !page.Own || len(page.Versions) != 0 {
		t.Errorf("the page of the auditor has %+v, %v", page, err)
	}
	if _, err := k.decide(k.tom, id, 1, yes); err == nil {
		t.Error("a decision about the first version counted for the second")
	}
	if r, err := k.decide(k.tom, id, 2, yes); err != nil || r.Status != model.AuditStatusFinished {
		t.Errorf("approved at last: %s, %v", r.Status, err)
	}
}

// plain is a report as a phone gets it.
func plain(t *testing.T, r model.AuditReport) (out any) {
	t.Helper()
	body, err := json.Marshal(r)
	if err == nil {
		err = json.Unmarshal(body, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// What is signed has to be what is stored, also when another phone changed it.
func TestFinishedAgainOnTheOtherPhone(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	joel := k.who(k.joel)
	for name, change := range map[string]func(id string){
		"an answer": func(id string) {
			if _, err := k.audits.SaveAnswer(t.Context(), joel, id, "comment", model.AnswerChange{Value: "good", Rev: 1}); err != nil {
				t.Fatal(err)
			}
		},
		"a newer answer": func(id string) {
			if _, err := k.audits.SaveAnswer(t.Context(), joel, id, "plain", model.AnswerChange{Value: "bad", Rev: 5}); err != nil {
				t.Fatal(err)
			}
		},
		"an action": func(id string) {
			if _, err := k.audits.SaveAction(t.Context(), joel, testkit.NewID(), k.action(id, "plain")); err != nil {
				t.Fatal(err)
			}
		},
		"a photo": func(id string) {
			photoID := testkit.NewID()
			k.fileOf(joel, photoID, photo(id, "plain", 1))
			k.arrive(photoID)
		},
	} {
		id := k.waiting(k.joel)
		if _, err := k.decide(k.tom, id, 1, back); err != nil {
			t.Fatal(err)
		}
		change(id)
		if _, err := k.audits.Finish(t.Context(), joel, id, round(1, map[string]int{"plain": 1}, nil)); !errors.Is(err, audits.ErrChanged) {
			t.Errorf("%s: %v, want it refused as changed", name, err)
		}
		var status string
		if k.get(`SELECT status FROM audits WHERE id = ?`, &status, id); status != "sent_back" {
			t.Errorf("%s: it is %s now", name, status)
		}
	}

	// Nobody could look at a photo that never came whole, so it holds nothing up.
	id := k.waiting(k.joel)
	if _, err := k.decide(k.tom, id, 1, back); err != nil {
		t.Fatal(err)
	}
	k.fileOf(joel, testkit.NewID(), photo(id, "plain", 1))
	if again, err := k.audits.Finish(t.Context(), joel, id, round(1, map[string]int{"plain": 1}, nil)); err != nil || again.Status != model.AuditStatusWaiting || len(again.Files) != 0 {
		t.Errorf("with a photo on its way: %s with %d photos, %v", again.Status, len(again.Files), err)
	}
}

func TestNobodyDecidesAboutTheirOwn(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, k.priya, false)
	refused := func(name, who, id string, n int, want error) {
		t.Helper()
		for _, in := range []model.Decide{yes, back} {
			if _, err := k.decide(who, id, n, in); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		}
	}
	finishBy := func(starter, auditor, want string) string {
		t.Helper()
		id := k.by(starter, auditor)
		if r := k.finish(starter, id, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusWaiting || k.asked(id) != want {
			t.Errorf("it is %s and asks %q, want %s", r.Status, k.asked(id), want)
		}
		return id
	}

	mine := finishBy(k.tom, k.joel, "Priya")
	refused("who started it", k.tom, mine, 1, audits.ErrOwnAudit)
	refused("its auditor, who may not approve", k.joel, mine, 1, audits.ErrOwnAudit)
	refused("somebody of another company", k.other.Person, mine, 1, audits.ErrNotFound)

	theirs := finishBy(k.joel, k.tom, "Priya")
	refused("its auditor", k.tom, theirs, 1, audits.ErrOwnAudit)
	both := finishBy(k.tom, k.priya, "Amara")
	refused("the stand-in who is the auditor", k.priya, both, 1, audits.ErrOwnAudit)
	if _, err := k.decide(k.kit.by, both, 1, yes); err != nil {
		t.Errorf("the owner: %v", err)
	}

	// The auditor of the first version cannot approve the second by giving the audit to somebody else.
	id := k.by(k.joel, k.tom)
	k.finish(k.joel, id, round(0, map[string]int{"plain": 1}, nil))
	if _, err := k.decide(k.priya, id, 1, back); err != nil {
		t.Fatal(err)
	}
	d := k.details(2)
	d.AuditorID = k.joel
	if _, err := k.audits.Save(t.Context(), k.who(k.joel), id, d); err != nil {
		t.Fatal(err)
	}
	k.finish(k.joel, id, round(1, map[string]int{"plain": 1}, nil))
	if k.asked(id) != "Priya" {
		t.Errorf("%s is asked, want Priya", k.asked(id))
	}
	refused("the auditor of before", k.tom, id, 2, audits.ErrOwnAudit)

	// Somebody without the permission, who sees every report.
	nobody := testkit.NewID()
	k.exec(`INSERT INTO users (id, company_id, email, first_name, last_name, job_title, short_name, time_zone, password_hash, role_id, created_at, updated_at)
	        SELECT ?, company_id, 'ben@northside.example', 'Ben', 'Hale', '', 'BH', time_zone, password_hash, role_id, created_at, updated_at FROM users WHERE id = ?`, nobody, k.joel)
	refused("without the permission", nobody, mine, 1, access.ErrNotAllowed)
	priya := k.who(k.priya)
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.priya)
	if _, err := k.audits.Decide(t.Context(), priya, mine, 1, yes); !errors.Is(err, access.ErrDisabled) {
		t.Errorf("disabled: %v", err)
	}
}

func TestTwoDecideAtTheSameTime(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	id := k.waiting(k.joel)
	who := []access.Person{k.who(k.tom), k.who(k.priya), k.who(k.kit.by)}
	errs := make([]error, 9)
	var all sync.WaitGroup
	for i := range errs {
		all.Go(func() {
			_, errs[i] = k.audits.Decide(context.WithoutCancel(t.Context()), who[i%3], id, 1, []model.Decide{yes, back}[i/3%2])
		})
	}
	all.Wait()
	var by, decision string
	k.get(`SELECT decided_by FROM audit_approvals WHERE audit_id = ?`, &by, id)
	k.get(`SELECT decision FROM audit_approvals WHERE audit_id = ?`, &decision, id)
	for i, err := range errs {
		var decided *audits.DecidedError
		won := who[i%3].ID == by && string([]model.Decide{yes, back}[i/3%2].Decision) == decision
		if won != (err == nil) || !won && (!errors.As(err, &decided) || string(decided.Approval.Decision) != decision) {
			t.Errorf("answer %d: %v", i, err)
		}
	}
	var mails int
	if k.get(`SELECT count(*) FROM approval_mails WHERE audit_id = ? AND kind <> 'asked'`, &mails, id); mails != 1 {
		t.Errorf("the auditor gets %d emails", mails)
	}
}

func TestWhoIsAsked(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	joel := k.by(k.joel, k.joel)
	if r := k.finish(k.joel, joel, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusFinished || r.Approval != nil {
		t.Errorf("without a rule it is %s", r.Status)
	}
	k.exec(`UPDATE users SET needs_approval = 1 WHERE id IN (?, ?)`, k.joel, k.kit.by)
	flagged := k.waiting(k.joel)
	if k.asked(flagged) != "Amara" {
		t.Errorf("%q is asked about somebody whose audits need approval", k.asked(flagged))
	}
	owners := k.by(k.kit.by, k.kit.by)
	if r := k.finish(k.kit.by, owners, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusFinished {
		t.Errorf("the owner's own is %s without a rule", r.Status)
	}

	k.rule(k.tom, k.priya, false)
	id := k.waiting(k.joel)
	again := func(want, mails string) {
		t.Helper()
		k.askAgain()
		if k.asked(id) != want || k.mails(id) != mails {
			t.Errorf("%q is asked, emails %s", k.asked(id), k.mails(id))
		}
	}
	again("Tom", "asked Tom")
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.tom)
	again("Priya", "asked Tom, asked Priya")
	k.exec(`UPDATE users SET role_id = (SELECT role_id FROM users WHERE id = ?) WHERE id = ?`, k.joel, k.priya)
	again("Amara", "asked Tom, asked Priya, asked Amara")
	k.exec(`UPDATE users SET disabled_at = NULL WHERE id = ?`, k.tom)
	again("Tom", "asked Tom, asked Priya, asked Amara, asked Tom")

	// One reminder, for one that still waits.
	k.now = k.now.Add(48 * time.Hour)
	remind := func(id string) {
		t.Helper()
		if err := k.audits.Remind(t.Context(), audits.RemindPayload{CompanyID: k.company, AuditID: id, Round: 1}); err != nil {
			t.Fatal(err)
		}
	}
	remind(id)
	again("Tom", "asked Tom, asked Priya, asked Amara, asked Tom, reminder Tom")
	if _, err := k.decide(k.kit.by, flagged, 1, yes); err != nil {
		t.Fatal(err)
	}
	remind(flagged)
	if got := k.mails(flagged); got != "asked Amara, approved Joel" {
		t.Errorf("reminded of a decided one: %s", got)
	}
}

// When the owner is alone nobody is left to approve, so their audits need no approval.
func TestOwnerAlone(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.exec(`UPDATE users SET role_id = (SELECT role_id FROM users WHERE id = ?) WHERE id IN (?, ?)`, k.joel, k.tom, k.priya)
	k.rule(k.kit.by, "", true)
	mine := k.by(k.kit.by, k.kit.by)
	if r := k.finish(k.kit.by, mine, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusFinished || r.Approval != nil {
		t.Errorf("the owner's is %s", r.Status)
	}
	// One that Joel is the auditor of is not the owner's alone. It waits, and the owner is the last one to ask.
	shared := func() string {
		t.Helper()
		id := k.by(k.kit.by, k.joel)
		if r := k.finish(k.kit.by, id, round(0, map[string]int{"plain": 1}, nil)); r.Status != model.AuditStatusWaiting || r.Approval.AskedName != "Amara Osei" || k.mails(id) != "asked Amara" {
			t.Errorf("shared with Joel it is %s, asks %q and tells %q", r.Status, k.asked(id), k.mails(id))
		}
		return id
	}
	id := shared()
	k.refused(k.joel, id, 1)
	page, err := k.audits.Approving(t.Context(), k.who(k.kit.by), id)
	if err != nil || !page.Own || !page.May {
		t.Errorf("the page says own %v, may %v (%v)", page.Own, page.May, err)
	}
	for _, c := range []struct {
		who string
		may bool
	}{{k.kit.by, true}, {k.joel, false}} {
		if list, err := audits.OwnApprovals(t.Context(), k.db.Read, k.who(c.who)); err != nil || len(list) != 1 || list[0].May != c.may {
			t.Errorf("the start-up data has %+v (%v), want may %v", list, err, c.may)
		}
	}
	if r, err := k.decide(k.kit.by, id, 1, back); err != nil || r.Status != model.AuditStatusSentBack {
		t.Fatalf("sent back by the owner it is %s (%v)", r.Status, err)
	}
	if list, err := audits.OwnApprovals(t.Context(), k.db.Read, k.who(k.kit.by)); err != nil || len(list) != 1 || list[0].May {
		t.Errorf("sent back, the start-up data has %+v (%v)", list, err)
	}
	k.finish(k.kit.by, id, round(1, map[string]int{"plain": 1}, nil))
	if _, err := k.audits.Version(t.Context(), k.who(k.kit.by), id, 1); err != nil {
		t.Errorf("the owner does not see the version of before: %v", err)
	}
	signed := model.Decide{Decision: model.DecisionApproved, Signature: &model.Signature{Name: "Amara Osei", Strokes: [][][]float64{{{0, 0}, {9, 9}}}}}
	for range 2 {
		if r, err := k.decide(k.kit.by, id, 2, signed); err != nil || r.Status != model.AuditStatusFinished || r.Approval.ByName != "Amara Osei" {
			t.Errorf("approved by the owner it is %s (%v)", r.Status, err)
		}
	}

	// As soon as Tom may, it is not the owner's to decide any more.
	id = shared()
	k.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, k.tom)
	k.askAgain()
	if k.mails(id) != "asked Amara, asked Tom" {
		t.Errorf("emails once Tom may approve: %s", k.mails(id))
	}
	k.refused(k.kit.by, id, 1)
}

// The owner's own audit waits for Tom. Without him it is the owner who decides, but only for as long as he cannot.
func TestOwnerIsTheLastOneAsked(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	k.exec(`UPDATE users SET role_id = (SELECT role_id FROM users WHERE id = ?) WHERE id = ?`, k.joel, k.priya)
	first, second := k.waiting(k.kit.by), k.waiting(k.kit.by)
	want := func(mails string) {
		t.Helper()
		for _, id := range []string{first, second} {
			if k.mails(id) != mails {
				t.Errorf("emails %s, want %s", k.mails(id), mails)
			}
		}
	}
	want("asked Tom")
	k.refused(k.kit.by, first, 1)

	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.tom)
	k.askAgain()
	want("asked Tom, asked Amara")
	if r, err := k.decide(k.kit.by, first, 1, yes); err != nil || r.Status != model.AuditStatusFinished {
		t.Fatalf("approved by the owner it is %s (%v)", r.Status, err)
	}

	k.exec(`UPDATE users SET disabled_at = NULL WHERE id = ?`, k.tom)
	k.askAgain()
	if k.mails(second) != "asked Tom, asked Amara, asked Tom" {
		t.Errorf("emails once Tom is back: %s", k.mails(second))
	}
	k.refused(k.kit.by, second, 1)

	// The reminder looks as well, and goes to the owner like to anybody else.
	remind := func(mails string) {
		t.Helper()
		k.now = k.now.Add(48 * time.Hour)
		if err := k.audits.Remind(t.Context(), audits.RemindPayload{CompanyID: k.company, AuditID: second, Round: 1}); err != nil {
			t.Fatal(err)
		}
		if k.mails(second) != mails {
			t.Errorf("emails %s, want %s", k.mails(second), mails)
		}
	}
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.tom)
	remind("asked Tom, asked Amara, asked Tom, asked Amara")
	remind("asked Tom, asked Amara, asked Tom, asked Amara, reminder Amara")
	if _, err := k.decide(k.kit.by, second, 1, back); err != nil {
		t.Error(err)
	}
}

// Of somebody who is not the owner it is never their own to decide, also when nobody else but the owner may.
func TestOnlyTheOwnerDecidesAboutTheirOwn(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.priya)
	id := k.waiting(k.tom)
	if k.asked(id) != "Amara" {
		t.Errorf("%q is asked", k.asked(id))
	}
	k.refused(k.tom, id, 1)
	shared := k.by(k.kit.by, k.tom)
	k.finish(k.kit.by, shared, round(0, map[string]int{"plain": 1}, nil))
	if k.asked(shared) != "Amara" {
		t.Errorf("%q is asked about one of the owner and Tom", k.asked(shared))
	}
	k.refused(k.tom, shared, 1)
}
