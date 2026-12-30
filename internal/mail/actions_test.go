package mail_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

const outside = "contractor@outside.example"

var linkIn = regexp.MustCompile(regexp.QuoteMeta(origin+"/fix#") + `([\w-]{43})\n`)

// given is an audit that is finished with one action for each of these. Those with an @ have no login.
func (k *kit) given(approval bool, fixers ...string) []string {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), `UPDATE users SET password_hash = 'x' WHERE password_hash = ''`); err != nil {
		k.t.Fatal(err)
	}
	var list []model.ActionDetails
	for _, fixer := range fixers {
		a := model.ActionDetails{QuestionID: "Fire log up to date", Text: "Fill in the log", Priority: model.PriorityMedium, DueDate: "2027-01-14"}
		if strings.Contains(fixer, "@") {
			a.FixerEmail = fixer
		} else {
			a.FixerUserID = k.person(fixer).ID
		}
		list = append(list, a)
	}
	_, ids := testkit.FinishedWith(k.t, k.db, k.audits, list, "Fire log up to date")
	if _, err := k.db.Write.ExecContext(k.t.Context(), `UPDATE actions SET approval_required = ?`, approval); err != nil {
		k.t.Fatal(err)
	}
	return ids
}

func (k *kit) person(name string) actions.Who {
	k.t.Helper()
	var who actions.Who
	if err := k.db.Read.QueryRowContext(k.t.Context(), `SELECT id, email FROM users WHERE first_name = ?`, name).Scan(&who.ID, &who.Email); err != nil {
		k.t.Fatal(err)
	}
	who.Person = testkit.Who(k.t, k.db, who.ID)
	return who
}

// step takes a step that must work.
func (k *kit) step(who actions.Who, id string, c model.ActionChange) {
	k.t.Helper()
	now, err := k.actions.Get(k.t.Context(), who, id)
	if err != nil {
		k.t.Fatal(err)
	}
	c.Rev, c.At = now.Rev, db.Time(k.clock())
	if c.Step == model.ActionStepFixed {
		photo := testkit.NewID()
		if _, err := k.actions.SavePhoto(k.t.Context(), who, photo, model.FileDetails{
			ActionID: id, Kind: model.FileKindPhoto, Name: "fix.jpg", Size: 9, SHA256: strings.Repeat("ab", 32), TakenAt: c.At, Rev: 1,
		}); err != nil {
			k.t.Fatal(err)
		}
		if _, err := k.db.Write.ExecContext(k.t.Context(), `UPDATE files SET stored_at = ? WHERE id = ?`, c.At, photo); err != nil {
			k.t.Fatal(err)
		}
		c.Text, c.Date, c.Photos = "The log is up to date", c.At[:10], []string{photo}
	}
	if _, err := k.actions.Change(k.t.Context(), who, id, testkit.NewID(), c); err != nil {
		k.t.Fatal(c.Step, err)
	}
}

// took returns the emails since the last time, and takes them away.
func (k *kit) took() []message {
	k.t.Helper()
	k.run()
	var list []message
	for _, m := range k.server.Took() {
		list = append(list, read(k.t, m.Data))
	}
	k.server.Lock()
	k.server.Mails = nil
	k.server.Unlock()
	return list
}

func (k *kit) state(id, email string) string {
	k.t.Helper()
	var state string
	if err := k.db.Read.QueryRowContext(k.t.Context(),
		`SELECT m.status || ' ' || m.attempts FROM action_mails m JOIN action_events e ON e.id = m.event_id WHERE e.action_id = ? AND m.email = ? ORDER BY e.rev DESC LIMIT 1`, id, email).Scan(&state); err != nil {
		k.t.Fatal(err)
	}
	return state
}

func (k *kit) links() int {
	k.t.Helper()
	var n int
	if err := k.db.Read.QueryRowContext(k.t.Context(), `SELECT count(*) FROM action_links`).Scan(&n); err != nil {
		k.t.Fatal(err)
	}
	return n
}

func TestActionMails(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	if _, err := k.db.Write.ExecContext(t.Context(), `INSERT INTO fixers (id, company_id, name, name_key, email, cc, created_at, updated_at)
		VALUES ('contractor', ?, 'Northside Repairs', 'northside repairs', ?, '["office@outside.example"]', '', '')`, k.company, outside); err != nil {
		t.Fatal(err)
	}
	ids := k.given(true, "Tom", outside, "second@outside.example")
	links := map[string]string{}
	for _, m := range k.took() {
		for _, text := range []string{m.text, m.html} {
			if n := strings.Count(text, "/fix#"); n > strings.Count(text, `href="`)+1 {
				t.Errorf("%s has %d links", m.Get("To"), n)
			}
		}
		if found := linkIn.FindStringSubmatch(m.text); found != nil {
			links[strings.Trim(m.Get("To"), "<>")] = found[1]
		}
		if to := m.Get("To"); strings.Contains(to, "tom@") && !strings.Contains(m.text, origin+"/actions/"+ids[0]+"\n") {
			t.Errorf("Tom cannot open the action:\n%s", m.text)
		} else if strings.Contains(to, "office@") && (strings.Contains(m.text, "http") || !strings.Contains(m.text, "gave out an action")) {
			t.Errorf("the copy says\n%s", m.text)
		}
	}
	if len(links) != 2 || links[outside] == "" || links["second@outside.example"] == "" || links[outside] == links["second@outside.example"] {
		t.Fatalf("the links are %v", links)
	}
	for email, id := range map[string]string{outside: ids[1], "second@outside.example": ids[2]} {
		if _, opened, err := k.actions.OpenLink(t.Context(), links[email], "192.0.2.1"); err != nil || opened != id {
			t.Errorf("the link of %s: %v", email, err)
		}
	}
	// The database and the log have none of the tokens.
	var jobs string
	if err := k.db.Read.QueryRowContext(t.Context(), `SELECT coalesce(group_concat(payload || last_error), '') FROM jobs`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	for _, token := range links {
		if strings.Contains(jobs, token) || strings.Contains(k.log.String(), token) {
			t.Error("a token is in the jobs or in the log")
		}
	}

	// Each step as the fixer reads it.
	amara, byLink := k.person("Amara"), actions.Who{Person: access.Person{CompanyID: k.company}, ActionID: ids[1], Email: outside}
	for _, step := range []struct {
		who           actions.Who
		change        model.ActionChange
		subject, says string
		mails         int
		giver         bool // reads it, and nobody else
	}{
		{who: byLink, change: model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-20", Text: "The part is late"}, mails: 1, giver: true,
			subject: "More time asked for: ", says: "Hello,\nNorthside Repairs asks for more time for the action at Harbour Street, until Wednesday 20 January 2027. It is due Thursday 14 January 2027 now.\n\nThe part is late\n\n" +
				"Question: Fire log up to date\nWhat to do: Fill in the log\n\nPlease give the time, pick another date or say no.\n"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepAnswerTime, Answer: model.TimeAnswerYes}, mails: 2,
			subject: "More time: ", says: "agreed to more time for the action at Harbour Street. It is due Wednesday 20 January 2027 now."},
		{who: byLink, change: model.ActionChange{Step: model.ActionStepFixed}, mails: 1, giver: true,
			subject: "Waiting for approval: ", says: "Hello,\nNorthside Repairs fixed this at Harbour Street on Monday 11 January 2027. It is waiting for your approval.\n\nThe log is up to date\n\n" +
				"Question: Fire log up to date\nWhat to do: Fill in the log\n\nPlease approve the fix, or send it back and write what still needs doing.\n"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepSendBack, Text: "Page 3 is empty"}, mails: 2,
			subject: "Not done yet: ", says: "sent the action back.\n\nPage 3 is empty\n"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepNewLink}, mails: 1, subject: "New link: ", says: "The links from before end in 7 days."},
		{who: byLink, change: model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-25", Text: "Two more pages"}, mails: 1, giver: true,
			subject: "More time asked for: ", says: "until Monday 25 January 2027. It is due Wednesday 20 January 2027 now."},
		{who: amara, change: model.ActionChange{Step: model.ActionStepAnswerTime, Answer: model.TimeAnswerOther, Date: "2027-01-22"}, mails: 2,
			subject: "New due date: ", says: "It is due Friday 22 January 2027 now."},
		{who: amara, change: model.ActionChange{Step: model.ActionStepChangeDate, Date: "2027-01-21", Text: "We need it for the visit"}, mails: 2,
			subject: "New due date: ", says: " changed the due date of the action at Harbour Street. It is due Thursday 21 January 2027 now.\n\nWe need it for the visit\n"},
		{who: byLink, change: model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-24", Text: "Page 9"}, mails: 1, giver: true, subject: "More time asked for: ", says: "Page 9"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepChangeDate, Date: "2027-01-22"}, mails: 2,
			subject: "New due date: ", says: "another date than the one asked for. It is due Friday 22 January 2027 now."},
		{who: byLink, change: model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-26", Text: "One more page"}, mails: 1, giver: true, subject: "More time asked for: ", says: "One more page"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepAnswerTime, Answer: model.TimeAnswerNo, Text: "It has to be done"}, mails: 2,
			subject: "No more time: ", says: "It stays due Friday 22 January 2027.\n\nIt has to be done\n"},
		{who: byLink, change: model.ActionChange{Step: model.ActionStepFixed}, mails: 1, giver: true,
			subject: "Waiting for approval: ", says: "Hello,\nNorthside Repairs fixed this at Harbour Street on Monday 11 January 2027. It is waiting for your approval.\n\nThe log is up to date\n\n" +
				"Question: Fire log up to date\nWhat to do: Fill in the log\n\nPlease approve the fix, or send it back and write what still needs doing.\n"},
		{who: amara, change: model.ActionChange{Step: model.ActionStepApprove}, mails: 2, subject: "Closed: ", says: "approved the fix at Harbour Street. The action is closed."},
		{who: amara, change: model.ActionChange{Step: model.ActionStepOpenAgain, Text: "Page 4 is empty"}, mails: 2, subject: "Open again: ", says: "opened this action at Harbour Street again.\n\nPage 4 is empty\n"},
	} {
		k.step(step.who, ids[1], step.change)
		got := k.took()
		if len(got) != step.mails {
			t.Errorf("%s: %d emails, want %d", step.change.Step, len(got), step.mails)
			continue
		}
		for _, m := range got {
			if step.giver {
				subject := m.words(t, "Subject")
				if !strings.Contains(m.Get("To"), "owner@") || !strings.HasPrefix(subject, step.subject) || !strings.Contains(m.text, step.says) ||
					strings.Contains(m.text+m.html, "/fix#") || !strings.Contains(m.text, origin+"/actions/"+ids[1]+"\n") || strings.Contains(subject+m.text+m.html, "\u2014") {
					t.Errorf("%s: %s %q\n%s", step.change.Step, m.Get("To"), subject, m.text)
				}
				continue
			}
			if strings.Contains(m.Get("To"), "office@") {
				if strings.Contains(m.text, "http") {
					t.Errorf("a copy has a link:\n%s", m.text)
				}
				continue
			}
			subject := m.words(t, "Subject")
			if !strings.HasPrefix(subject, step.subject) || !strings.Contains(m.text, step.says) || !linkIn.MatchString(m.text) || strings.Contains(subject+m.text+m.html, "\u2014") {
				t.Errorf("%s: %q\n%s", step.change.Step, subject, m.text)
			}
		}
	}
}

func TestActionMailsThatAreLate(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	ids := k.given(true, outside, "Tom")
	amara, tom := k.person("Amara"), k.person("Tom")
	// Nobody was told yet, and it is somebody else's already.
	k.step(amara, ids[0], model.ActionChange{Step: model.ActionStepFixer, FixerEmail: "second@outside.example"})
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepFixed})
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepSendBack, Text: "Page 2 is empty"})
	// The new fixer, and Tom, who has the action again and hears why.
	if got := k.took(); len(got) != 3 {
		t.Errorf("%d emails", len(got))
	}
	if got := k.state(ids[1], amara.Email); got != "dropped 0" {
		t.Errorf("the email about a fix that was sent back is %s", got)
	}
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-20", Text: "The part is late"})
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepAnswerTime, Answer: model.TimeAnswerYes})
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepAskTime, Date: "2027-01-21", Text: "It is still late"})
	if got := k.took(); len(got) != 2 || strings.Contains(got[0].text+got[1].text, "The part is late") {
		t.Errorf("%d emails", len(got))
	}
	// Of two new dates before the emails go, the last one counts, and it answers the question.
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepChangeDate, Date: "2027-01-22"})
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepChangeDate, Date: "2027-01-23"})
	if got := k.took(); len(got) != 1 || !strings.Contains(got[0].text, "Saturday 23 January 2027") {
		t.Errorf("%d emails", len(got))
	}
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepFixed})
	if got := k.state(ids[0], outside); got != "dropped 0" {
		t.Errorf("the email to the first fixer is %s", got)
	}
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepSendBack, Text: "Page 3 is empty"})
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepFixed})
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepApprove})
	k.step(amara, ids[1], model.ActionChange{Step: model.ActionStepOpenAgain, Text: "Page 4 is empty"})
	if got := k.took(); len(got) != 1 || !strings.Contains(got[0].text, "Page 4 is empty") {
		t.Errorf("%d emails", len(got))
	}
}

// Somebody who signs in reads the names that they see in the app, and nobody else learns who works there.
func TestNamesInActionMails(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	ids := k.given(true, "Tom", outside)
	for _, change := range []string{`UPDATE users SET role_id = (SELECT id FROM roles WHERE type = 'admin' AND company_id = users.company_id) WHERE first_name = 'Priya'`, `UPDATE actions SET copy_to = '["office@outside.example"]'`} {
		if _, err := k.db.Write.ExecContext(t.Context(), change); err != nil {
			t.Fatal(err)
		}
	}
	k.took()
	priya := k.person("Priya")
	k.step(k.person("Tom"), ids[0], model.ActionChange{Step: model.ActionStepFixed})
	k.step(actions.Who{Person: access.Person{CompanyID: k.company}, ActionID: ids[1], Email: outside}, ids[1], model.ActionChange{Step: model.ActionStepFixed})
	// Whoever gave them may not approve any more when the job runs.
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE users SET is_owner = 0 WHERE first_name = 'Amara'`); err != nil {
		t.Fatal(err)
	}
	if got := k.took(); len(got) != 0 {
		t.Errorf("%d emails to somebody who may not answer", len(got))
	}
	for _, id := range ids {
		k.step(priya, id, model.ActionChange{Step: model.ActionStepSendBack, Text: "Page 3 is empty"})
	}
	got := k.took()
	if len(got) != 4 {
		t.Fatalf("%d emails, want 4", len(got))
	}
	for _, m := range got {
		inside := strings.Contains(m.Get("To"), "tom@")
		if strings.Contains(m.text, "Priya") != inside || strings.Contains(m.text, "A colleague of Amara Osei") == inside {
			t.Errorf("%s reads\n%s", m.Get("To"), m.text)
		}
	}
}

func TestActionMailTriesAgain(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	seen := ""
	answer := func(to string) {
		k.server.Lock()
		defer k.server.Unlock()
		k.server.Answer = func(command, _ string) string {
			if command != "." || to == "" {
				return ""
			}
			return to
		}
	}
	answer("451 later")
	id := k.given(false, outside)[0]
	k.run()
	if got := k.state(id, outside); got != "waiting 1" || k.links() != 0 {
		t.Errorf("%s, and %d links that nobody has", got, k.links())
	}
	amara := k.person("Amara")
	if now, err := k.actions.Get(t.Context(), amara, id); err != nil || now.EmailProblem == "" || strings.Contains(now.EmailProblem, "451") {
		t.Errorf("%q, %v", now.EmailProblem, err)
	}
	answer("")
	k.wait(time.Minute)
	got := k.took()
	if len(got) != 1 || k.state(id, outside) != "sent 2" || k.links() != 1 {
		t.Fatalf("%d emails, %s, %d links", len(got), k.state(id, outside), k.links())
	}
	seen = linkIn.FindStringSubmatch(got[0].text)[1]
	if now, err := k.actions.Get(t.Context(), amara, id); err != nil || now.EmailProblem != "" {
		t.Errorf("%q, %v", now.EmailProblem, err)
	}

	// The email arrived, but no answer came. Its link works, and so does the one of the next try.
	hear := func(answer func(token string) string) {
		k.server.Lock()
		defer k.server.Unlock()
		k.server.Answer = func(command, data string) string {
			if command != "." {
				return ""
			}
			seen = linkIn.FindStringSubmatch(read(t, data).text)[1]
			return answer(seen)
		}
	}
	hear(func(string) string { return testkit.HangUp })
	k.step(amara, id, model.ActionChange{Step: model.ActionStepNewLink})
	first := k.took()
	perhaps := seen
	answer("")
	k.wait(time.Minute)
	second := k.took()
	if len(first) != 1 || len(second) != 1 || first[0].Get("Message-ID") == second[0].Get("Message-ID") {
		t.Fatalf("%d and %d emails, and with one id a mailbox shows only the first", len(first), len(second))
	}
	for _, token := range []string{perhaps, linkIn.FindStringSubmatch(second[0].text)[1]} {
		if _, _, err := k.actions.OpenLink(t.Context(), token, "192.0.2.1"); err != nil {
			t.Error(err)
		}
	}

	// A mail server that says the link back.
	hear(func(token string) string { return "554 no: " + token + " " + origin + "/fix#" + token })
	k.step(amara, id, model.ActionChange{Step: model.ActionStepNewLink})
	k.run()
	if got := k.state(id, outside); got != "failed 1" {
		t.Errorf("the refused email is %s", got)
	}
	if strings.Contains(k.log.String(), seen) || strings.Contains(k.log.String(), perhaps) || !strings.Contains(k.log.String(), "554") {
		t.Error("the token is in the log, or the answer is not")
	}
}

func TestActionMailAsAFile(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityNone)
	ids := k.given(false, outside, "Tom")
	k.run()
	files, err := filepath.Glob(filepath.Join(k.dir, "*.eml"))
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	var opened []string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if found := linkIn.FindStringSubmatch(read(t, string(data)).text); found != nil {
			_, id, err := k.actions.OpenLink(t.Context(), found[1], "192.0.2.1")
			if err != nil {
				t.Error(err)
			}
			opened = append(opened, id)
		}
	}
	if !slices.Equal(opened, ids[:1]) {
		t.Errorf("the links open %v", opened)
	}
	// Closing it tells the one who gave it, and nobody twice.
	tom := k.person("Tom")
	k.step(tom, ids[1], model.ActionChange{Step: model.ActionStepFixed})
	k.run()
	k.run()
	if files, _ = filepath.Glob(filepath.Join(k.dir, "*.eml")); len(files) != 3 {
		t.Errorf("%d emails, want 3", len(files))
	}
	if _, _, err := k.actions.OpenLink(t.Context(), strings.Repeat("a", 43), "192.0.2.1"); !errors.Is(err, actions.ErrNoLink) {
		t.Error(fmt.Sprint("a made-up link: ", err))
	}
}
