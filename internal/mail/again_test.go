package mail_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	reports "audit/internal/mail"
	"audit/internal/model"
	"audit/internal/testkit"
)

func TestEmailAgain(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := k.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM site_recipients`)
	if err := reports.SetSiteRecipients(t.Context(), k.db.Write, k.company, k.one(`SELECT site_id FROM audits WHERE id = ?`, k.audit), []string{"ann@northside.example"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// Fire safety goes to each by themselves, the others in one email.
	k.deliver(func(d *model.Delivery) {
		d.Combined, d.To, d.Bcc = false, []string{"ben@northside.example"}, []string{"Ann@northside.example", "cat@northside.example"}
	})
	other := func(set string, args ...any) string {
		t.Helper()
		id := testkit.Finished(t, k.db)
		exec(`UPDATE audits SET `+set+` WHERE id = '`+id+`'`, args...)
		return id
	}
	same := `checklist_version_id = (SELECT v.id FROM checklist_versions v JOIN checklists c ON c.id = v.checklist_id WHERE c.name = 'Opening checks' ORDER BY v.number DESC LIMIT 1)`
	usual, nobody := other(same), other(same+`, site_id = (SELECT id FROM sites WHERE name = 'Mill Road')`)
	waiting, open, archived := other(`status = 'waiting'`), other(`status = 'in_progress'`), other(`archived_at = 'x'`)
	ids := []string{k.audit, usual, nobody, waiting, open, archived, testkit.NewID()}

	expect := func(got model.ReportEmails, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var left []string
		for _, one := range got.LeftOut {
			left = append(left, one.Reason)
			if (one.Name == "") != (one.ID == ids[6]) {
				t.Errorf("%+v", one)
			}
		}
		want := []string{
			"Nobody usually gets its report. Open it and choose who does.", "It has to be approved first.", "Its auditor still works on it.", "It is archived.",
			"It is not there any more, or you have no access to it.",
		}
		if got.Reports != 2 || got.Emails != 4 || got.People != 3 || !slices.Equal(left, want) {
			t.Errorf("%+v", got)
		}
	}
	expect(k.mail.UsualEmails(t.Context(), k.me(), ids))
	if n := k.one(`SELECT count(*) FROM sends`); n != "0" {
		t.Errorf("asking made %s emails", n)
	}
	emails := make([]model.ReportEmail, len(ids))
	for i, id := range ids {
		emails[i] = model.ReportEmail{AuditID: id, SendID: testkit.NewID()}
	}
	for range 2 { // pressed twice, or sent again after the answer got lost
		expect(k.mail.EmailAgain(t.Context(), k.me(), emails))
		k.run()
	}
	k.expectCopies(map[string]int{"ann": 2, "ben": 1, "cat": 1})
	k.expect(emails[0].SendID, model.SendSent, "ann sent", "ben sent", "cat sent")
	if got := k.sent(emails[0].SendID); got.Subject != "Fire safety" {
		t.Errorf("the subject is %q", got.Subject)
	}

	many := make([]string, 201)
	if _, err := k.mail.UsualEmails(t.Context(), k.me(), many); !errors.Is(err, reports.ErrTooMany) {
		t.Errorf("201 reports: %v", err)
	}
	if _, err := k.mail.EmailAgain(t.Context(), k.me(), make([]model.ReportEmail, 201)); !errors.Is(err, reports.ErrTooMany) {
		t.Errorf("201 emails: %v", err)
	}
	if got, err := k.mail.UsualEmails(t.Context(), k.me(), nil); err != nil || !reflect.DeepEqual(got, model.ReportEmails{LeftOut: []model.LeftOut{}}) {
		t.Errorf("%+v, %v", got, err)
	}
}
