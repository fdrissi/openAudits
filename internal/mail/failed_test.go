package mail_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// asked is a Yes and No question that tells somebody when it fails.
func asked(id, text, told string) model.Question {
	return model.Question{
		ID: id, Text: text, Type: model.QuestionTypeButtons, Active: true, Weight: 1, EmailOnFail: told,
		Answers: []model.Answer{{ID: "yes", Name: "Yes", Score: new(100)}, {ID: "no", Name: "No", Score: new(0), CountsAsFailed: true}},
	}
}

func (k *kit) one(query string, args ...any) string {
	k.t.Helper()
	var value string
	if err := k.db.Read.QueryRowContext(k.t.Context(), query, args...).Scan(&value); err != nil {
		k.t.Fatal(err)
	}
	return value
}

func (k *kit) do(query string, args ...any) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), query, args...); err != nil {
		k.t.Fatal(err)
	}
}

// audited starts an audit of these questions on Harbour Street, answers it, and returns what finishes it.
func (k *kit) audited(answers map[string]string, questions ...model.Question) model.Finish {
	k.t.Helper()
	ctx, at := k.t.Context(), db.Time(testkit.Start)
	content := model.Content{Sections: []model.Section{{ID: "s", Name: "Room", Groups: []model.Group{{ID: "g", Questions: questions}}}}}
	if err := checklists.Add(ctx, k.db.Write, k.company, "Doors <b>&", content, testkit.Start); err != nil {
		k.t.Fatal(err)
	}
	k.audit = testkit.NewID()
	_, err := k.audits.Save(ctx, k.me(), k.audit, model.AuditDetails{
		ChecklistVersionID: k.one(`SELECT current_version_id FROM checklists WHERE name = 'Doors <b>&'`), SiteID: k.one(`SELECT id FROM sites WHERE code = 'HS'`),
		AuditorID: k.owner, Date: "2027-01-12", StartedAt: at, Rev: 1,
	})
	if err != nil {
		k.t.Fatal(err)
	}
	finish := model.Finish{
		Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at,
		Signature: model.Signature{Name: "Amara Osei", SignedAt: at},
	}
	for question, answer := range answers {
		value, comment, _ := strings.Cut(answer, ": ")
		if _, err := k.audits.SaveAnswer(ctx, k.auditor(), k.audit, question, model.AnswerChange{Value: value, Comment: comment, Rev: 1}); err != nil {
			k.t.Fatal(err)
		}
		finish.Answers[question] = 1
	}
	return finish
}

func (k *kit) finish(f model.Finish) {
	k.t.Helper()
	if _, err := k.audits.Finish(k.t.Context(), k.auditor(), k.audit, f); err != nil {
		k.t.Error(err)
	}
}

func (k *kit) sends() []model.Send {
	k.t.Helper()
	list, err := k.mail.List(k.t.Context(), k.me(), k.audit)
	if err != nil {
		k.t.Fatal(err)
	}
	slices.SortFunc(list.Sends, func(a, b model.Send) int { return strings.Compare(a.Recipients[0].Email, b.Recipients[0].Email) })
	return list.Sends
}

func TestEachAddressHearsOnceWhatFailed(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	tom := k.one(`SELECT id FROM users WHERE email = 'tom@northside.example'`)
	priya := k.one(`SELECT id FROM users WHERE email = 'priya@northside.example'`)
	// The person in charge of the site is Tom too, written in another way.
	k.do(`UPDATE site_recipients SET email = 'Tom@Northside.example' WHERE email = 'tom@northside.example'`)
	hidden := asked("hidden", "Hidden question", priya)
	hidden.ShowIf = &model.ShowIf{QuestionID: "good", Is: true, AnswerID: "no"}
	off := asked("off", "Switched off", priya)
	off.Active = false
	f := k.audited(map[string]string{"good": "yes", "hidden": "no: Seen by nobody", "door": "no: It is <i>stuck</i>\r\nBcc: x@y.example", "light": "no", "sign": "no"},
		asked("good", "Floor dry", priya), hidden, off, asked("door", "Door closed", tom), asked("light", "Light on", model.SiteManager),
		asked("sign", "Sign up", priya), asked("open", "Not answered", priya))

	// The phone sends it twice at the same time, and again after a restart.
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() { k.finish(f) })
	}
	both.Wait()
	k.start()
	k.finish(f)
	k.run()
	k.start()
	k.finish(f)
	k.run()
	k.expectCopies(map[string]int{"priya": 1, "tom": 1})

	sends := k.sends()
	if len(sends) != 2 || sends[0].Status != model.SendSent || sends[1].Status != model.SendSent || sends[0].By != "Amara Osei" {
		t.Fatalf("the list says %+v", sends)
	}
	for _, m := range k.server.Took() {
		email := read(t, m.Data)
		want, subject := "Hello,\nThis question failed in the audit Doors <b>& at Harbour Street on 12 January 2027.\n\n"+
			"5. Sign up\n\nYou get this because the checklist names you for this question.\n",
			"1 question failed: Doors <b>&, Harbour Street, 12 January 2027"
		if strings.HasPrefix(strings.ToLower(m.To[0]), "tom") {
			want, subject = "Hello,\nThese 2 questions failed in the audit Doors <b>& at Harbour Street on 12 January 2027.\n\n"+
				"3. Door closed\nComment: It is <i>stuck</i>\nBcc: x@y.example\n\n4. Light on\n\nYou get this because the checklist names you for these 2 questions.\n",
				"2 questions failed: Doors <b>&, Harbour Street, 12 January 2027"
		}
		want += "\nThe report is here, after signing in:\n" + origin + "/audits/" + k.audit + "/report\n"
		if email.text != want || email.words(t, "Subject") != subject || email.Get("Bcc") != "" || email.pdf != "" {
			t.Errorf("%s got %q: %q, want %q", m.To[0], email.words(t, "Subject"), email.text, want)
		}
		if strings.Contains(email.html, "<b>") || strings.Contains(email.html, "<i>") {
			t.Error("the text of a person became HTML")
		}
	}
}

func TestWhoIsInChargeOfASite(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change string
		want   string
	}{
		"its reports go to somebody": {`SELECT 1`, "tom@northside.example"},
		"only its usual fixer is known": {`DELETE FROM site_recipients WHERE kind = 'to';
			INSERT INTO fixers (id, company_id, name, name_key, email, created_at, updated_at) SELECT 'f', company_id, 'Sam', 'sam', 'sam@repairs.example', '', '' FROM users WHERE is_owner;
			UPDATE sites SET usual_fixer_id = 'f'`, "sam@repairs.example"},
		"the fixer has left": {`DELETE FROM site_recipients WHERE kind = 'to';
			INSERT INTO fixers (id, company_id, user_id, created_at, updated_at) SELECT 'f', company_id, id, '', '' FROM users WHERE email = 'priya@northside.example';
			UPDATE users SET disabled_at = '2027-01-01T00:00:00.000Z' WHERE email = 'priya@northside.example'; UPDATE sites SET usual_fixer_id = 'f'`, ""},
		"nobody is known": {`DELETE FROM site_recipients`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			k.do(test.change)
			k.finish(k.audited(map[string]string{"door": "no"}, asked("door", "Door closed", model.SiteManager)))
			k.run()
			var got []string
			for _, send := range k.sends() {
				got = append(got, send.Recipients[0].Email+" "+string(send.Status))
			}
			var want []string
			if test.want != "" {
				want = []string{test.want + " saved"} // there is no mail server, so it is a file
			}
			if !slices.Equal(got, want) || len(k.saved()) != len(want) {
				t.Errorf("got %v and %d files, want %v", got, len(k.saved()), want)
			}
			if strings.Contains(k.log.String(), "nobody to tell") != (test.want == "") {
				t.Errorf("the log says %s", k.log.String())
			}
		})
	}
}

func TestAPersonWhoLeftHearsNothing(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	other := testkit.Elsewhere(t, k.db)
	tom := k.one(`SELECT id FROM users WHERE email = 'tom@northside.example'`)
	k.do(`UPDATE users SET disabled_at = '2027-01-01T00:00:00.000Z' WHERE id = ?`, tom)
	k.finish(k.audited(map[string]string{"door": "no", "light": "no"}, asked("door", "Door closed", tom), asked("light", "Light on", other.Person)))
	k.run()
	if sends := k.sends(); len(sends) != 0 || len(k.saved()) != 0 {
		t.Errorf("sent %+v", sends)
	}
}

// A report that does not have what failed at its top does not tell it in an email either.
func TestHighlightsFollowTheDesign(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		design string
		told   bool
	}{"failures first": {`true`, true}, "without them": {`false`, false}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k, tom, _ := approving(t)
			f := k.audited(map[string]string{"door": "no"}, asked("door", "Door closed", ""))
			k.do(`INSERT INTO report_designs (checklist_id, company_id, design, updated_at) SELECT id, company_id, json_object('photoSize', 'medium', 'failures', json(?)), '' FROM checklists WHERE name = 'Doors <b>&'`, test.design)
			k.finish(f)
			k.run()
			k.must(k.decide(tom, 1, yes))
			if _, err := k.saveAs("The report", "office"); err != nil {
				t.Fatal(err)
			}
			k.run()
			for _, who := range []string{"tom", "office"} {
				mails := k.about(who)
				if len(mails) != 1 || !strings.Contains(mails[0].text, "0 passed, 1 failed") {
					t.Fatalf("%s got %+v", who, mails)
				}
				if strings.Contains(mails[0].text, "Door closed") != test.told || strings.Contains(mails[0].html, "Door closed") != test.told {
					t.Errorf("%s reads %s", who, mails[0].text)
				}
			}
		})
	}
}
