package mail_test

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// approving is a company where Tom approves every audit of the owner, and Priya when Tom cannot.
func approving(t *testing.T) (k *kit, tom, priya string) {
	t.Helper()
	k = newKit(t, model.MailSecurityStartTLS)
	k.connect()
	tom, priya = k.one(`SELECT id FROM users WHERE first_name = 'Tom'`), k.one(`SELECT id FROM users WHERE first_name = 'Priya'`)
	k.do(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id IN (?, ?)`, tom, priya)
	k.do(`INSERT INTO approval_rules (id, company_id, kind, approver_id, stand_in_id, created_at, updated_at) VALUES (?1, ?2, 'audits', ?3, ?4, ?5, ?5)`,
		testkit.NewID(), k.company, tom, priya, db.Time(testkit.Start))
	return k, tom, priya
}

func (k *kit) decide(who string, round int, in model.Decide) error {
	_, err := k.audits.Decide(k.t.Context(), testkit.Who(k.t, k.db, who), k.audit, round, in)
	return err
}

func (k *kit) must(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}

// saveAs asks for the report to be sent with a text.
func (k *kit) saveAs(text string, names ...string) (string, error) {
	k.t.Helper()
	id := testkit.NewID()
	_, err := k.mail.Save(k.t.Context(), k.me(), k.audit, id, model.SaveSend{Recipients: to(model.RecipientTo, names...), Subject: text, Message: "For [person]"})
	return id, err
}

// about returns the emails that one address got, oldest first, and forgets what went before.
func (k *kit) about(name string) []message {
	k.t.Helper()
	var list []message
	for _, m := range k.server.Took() {
		if slices.ContainsFunc(m.To, func(to string) bool { return strings.HasPrefix(to, name+"@") }) {
			list = append(list, read(k.t, m.Data))
		}
	}
	return list
}

func (k *kit) subjects(name string) []string {
	k.t.Helper()
	var list []string
	for _, m := range k.about(name) {
		list = append(list, m.words(k.t, "Subject"))
	}
	return list
}

var (
	yes  = model.Decide{Decision: model.DecisionApproved}
	back = model.Decide{Decision: model.DecisionSentBack, Comment: "The door has no photo.\nPlease add one."}
)

func TestNoReportLeavesBeforeItIsApproved(t *testing.T) {
	t.Parallel()
	k, tom, _ := approving(t)
	f := k.audited(map[string]string{"door": "no"}, asked("door", "Door closed", model.SiteManager))
	if _, err := k.saveAs("Too early", "ben"); err == nil {
		t.Error("a report was taken to be sent before the audit was finished")
	}
	k.finish(f)
	first, err := k.saveAs("First [checklist] [score]", "ben", "ann")
	k.must(err)
	k.run()
	k.wait(3 * 24 * time.Hour)
	k.start()
	k.run()
	if got := k.copies(); got["ben"]+got["ann"] > 0 {
		t.Fatalf("a report left before the approval: %v", got)
	}
	if n := k.one(`SELECT count(*) FROM jobs WHERE key = 'mail:' || ?`, first); n != "0" {
		t.Error("a report that waits has a job already")
	}
	if s := k.sent(first); !s.Held || s.Status != model.SendWaiting || s.Subject != "First [checklist] [score]" {
		t.Errorf("the list says %+v", s)
	}
	if n, err := k.mail.Held(t.Context(), k.company, k.audit); n != 2 || err != nil {
		t.Errorf("%d people wait for it (%v), want 2", n, err)
	}

	k.must(k.decide(tom, 1, back))
	second, err := k.saveAs("Second [checklist] [score]", "BEN")
	k.must(err)
	k.run()
	if _, err := k.audits.SaveAnswer(t.Context(), k.auditor(), k.audit, "door", model.AnswerChange{Value: "yes", Rev: 2}); err != nil {
		t.Fatal(err)
	}
	f.Answers["door"], f.Round = 2, 1
	k.finish(f)
	k.run()
	if got := k.copies(); got["ben"]+got["BEN"]+got["ann"] > 0 {
		t.Fatalf("a report left before the second approval: %v", got)
	}

	k.must(k.decide(tom, 2, yes))
	k.must(k.decide(tom, 2, yes))
	k.run()
	k.start()
	k.must(k.decide(tom, 2, yes))
	k.run()
	if got := k.subjects("ann"); !slices.Equal(got, []string{"First Doors <b>& 100%"}) {
		t.Errorf("Ann got %q", got)
	}
	if got := append(k.subjects("ben"), k.subjects("BEN")...); !slices.Equal(got, []string{"Second Doors <b>& 100%"}) {
		t.Errorf("Ben got %q, want only the newest", got)
	}
	if email := k.about("ann")[0]; !strings.HasPrefix(email.text, "For Amara Osei\n") || email.pdf == "" {
		t.Errorf("Ann got %q", email.text)
	}
	k.expect(second, model.SendSent, "BEN sent")
	if s := k.sent(second); s.Held {
		t.Error("the send still waits for the approval")
	}
	// The question failed the first time, and only then somebody was told.
	if got := k.subjects("tom"); len(slices.DeleteFunc(got, func(s string) bool { return !strings.Contains(s, "question failed") })) != 1 {
		t.Errorf("Tom got %q, want one email about the question", got)
	}

	after, err := k.saveAs("After", "carl")
	k.must(err)
	k.run()
	k.expect(after, model.SendSent, "carl sent")
}

// TestChosenWhileItIsDecided has a report chosen, the audit finished and approved all at the same moment.
func TestChosenWhileItIsDecided(t *testing.T) {
	t.Parallel()
	k, tom, _ := approving(t)
	k.finish(k.audited(map[string]string{"door": "yes"}, asked("door", "Door closed", "")))
	var both sync.WaitGroup
	var failed [6]error
	for i := range 5 {
		both.Go(func() { _, failed[i] = k.saveAs("Report", fmt.Sprintf("person%d", i)) })
	}
	both.Go(func() { failed[5] = k.decide(tom, 1, yes) })
	both.Wait()
	for _, err := range failed {
		k.must(err)
	}
	k.run()
	k.run()
	got := k.copies()
	for i := range 5 {
		if got[fmt.Sprintf("person%d", i)] != 1 {
			t.Errorf("copies: %v, want one for each", got)
		}
	}
}

var approveLink = regexp.MustCompile(regexp.QuoteMeta(origin) + `/approve#([\w-]+)`)

func (k *kit) token(m message) string {
	k.t.Helper()
	found := approveLink.FindStringSubmatch(m.text)
	if found == nil {
		k.t.Fatalf("no link in %q", m.text)
	}
	return found[1]
}

func TestEmailsAboutAnApproval(t *testing.T) {
	t.Parallel()
	k, tom, priya := approving(t)
	f := k.audited(map[string]string{"door": "no"}, asked("door", "Door closed", ""))
	k.finish(f)
	k.run()
	mails := k.about("tom")
	if len(mails) != 1 {
		t.Fatalf("Tom got %d emails, want 1", len(mails))
	}
	first := mails[0]
	if got := first.words(t, "Subject"); got != "Approve: Doors <b>&, Harbour Street" {
		t.Errorf("the subject is %q", got)
	}
	for _, want := range []string{"Amara Osei finished an audit.", "Site: Harbour Street\nDate: Tuesday 12 January 2027\nAuditor: Amara Osei\nFinished: Monday 11 January 2027, ", "0 passed, 1 failed\n1. Door closed\n"} {
		if !strings.Contains(first.text, want) {
			t.Errorf("%q is not in %q", want, first.text)
		}
	}
	if strings.Contains(first.html, "<b>") {
		t.Error("the name of a checklist became HTML")
	}
	k.wait(2*24*time.Hour - time.Minute)
	k.run()
	if n := len(k.about("tom")); n != 1 {
		t.Fatalf("Tom got %d emails before two days were over, want 1", n)
	}
	k.wait(time.Minute)
	k.run()
	k.wait(10 * 24 * time.Hour)
	k.run()
	mails = k.about("tom")
	if len(mails) != 2 || mails[1].words(t, "Subject") != "Reminder, approve: Doors <b>&, Harbour Street" {
		t.Fatalf("Tom got %q, want one reminder", k.subjects("tom"))
	}
	if k.token(first) == k.token(mails[1]) {
		t.Error("two emails have the same link")
	}
	kept := k.one(`SELECT group_concat(payload) FROM jobs`) + k.log.String()
	if strings.Contains(kept, k.token(first)) || strings.Contains(kept, k.token(mails[1])) {
		t.Error("a link was written down")
	}

	k.must(k.decide(tom, 1, back))
	k.run()
	told := k.about("owner")
	if len(told) != 1 || told[0].words(t, "Subject") != "Sent back: Doors <b>&, Harbour Street" ||
		!strings.Contains(told[0].text, "What needs to change:\nThe door has no photo.\nPlease add one.\n") || !strings.Contains(told[0].text, origin+"/audits/"+k.audit+"/report\n") {
		t.Fatalf("the auditor got %+v", told)
	}
	// Nobody is reminded of an audit that is back with its auditor.
	k.wait(3 * 24 * time.Hour)
	k.run()
	f.Round = 1
	k.finish(f)
	k.do(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.clock()), tom)
	k.must(k.db.Tx(t.Context(), func(tx *sql.Tx) error { return audits.AskAgain(t.Context(), tx, k.company, k.clock()) }))
	k.run()
	if n := len(k.about("tom")); n != 2 {
		t.Errorf("Tom got %d emails, the last after being disabled", n)
	}
	if got := k.subjects("priya"); !slices.Equal(got, []string{"Approve: Doors <b>&, Harbour Street"}) {
		t.Errorf("Priya got %q", got)
	}
	k.must(k.decide(priya, 2, yes))
	k.run()
	told = k.about("owner")
	if len(told) != 2 || told[1].words(t, "Subject") != "Approved: Doors <b>&, Harbour Street" || !strings.Contains(told[1].text, "Priya Nair approved your audit.") {
		t.Errorf("the auditor got %q", k.subjects("owner"))
	}
}

// TestDecidedBeforeTheEmail drops an email that comes too late to be of use.
func TestDecidedBeforeTheEmail(t *testing.T) {
	t.Parallel()
	k, _, priya := approving(t)
	k.finish(k.audited(map[string]string{"door": "yes"}, asked("door", "Door closed", "")))
	k.must(k.decide(priya, 1, yes))
	k.run()
	if got := k.subjects("tom"); len(got) != 0 {
		t.Errorf("Tom got %q about an audit that was approved already", got)
	}
	if got := k.one(`SELECT status FROM approval_mails WHERE kind = 'asked'`); got != "dropped" {
		t.Errorf("the email is %s", got)
	}
}

// An archived report is not sent. What waited for it goes out when it is back.
func TestNoEmailOfAnArchivedReport(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := k.save(to(model.RecipientTo, "ann"))
	archive := func(archived bool) {
		t.Helper()
		for range 2 {
			if got, err := k.audits.Archive(t.Context(), k.me(), model.ArchiveAudits{IDs: []string{k.audit}, Archived: archived}); err != nil || len(got.Done) != 1 {
				t.Fatal(got, err)
			}
		}
	}
	archive(true)
	k.wait(time.Hour)
	k.start()
	k.run()
	k.expectCopies(map[string]int{})
	if s := k.sent(id); !s.Held || s.Status != model.SendWaiting {
		t.Errorf("%+v", s)
	}
	if _, err := k.saveAs("Another", "ben"); !errors.Is(err, audits.ErrArchived) {
		t.Errorf("one more: %v", err)
	}
	// The one that is there already was taken, and says so again.
	again := model.SaveSend{Recipients: to(model.RecipientTo, "ann"), Subject: "Fire safety report", Message: "Hello"}
	if got, err := k.mail.Save(t.Context(), k.me(), k.audit, id, again); err != nil || got.ID != id {
		t.Errorf("%+v, %v", got, err)
	}
	archive(false)
	k.run()
	k.run()
	k.expectCopies(map[string]int{"ann": 1})
	k.expect(id, model.SendSent, "ann sent")
	archive(true)
	archive(false)
	k.run()
	k.expectCopies(map[string]int{"ann": 1})
}
