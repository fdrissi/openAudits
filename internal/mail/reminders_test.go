package mail_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/model"
	"audit/internal/testkit"
)

var anyLink = regexp.MustCompile(regexp.QuoteMeta(origin+"/fix#") + `[\w-]{43}`)

func (k *kit) remind(ids ...string) string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.actions.Remind(k.t.Context(), k.person("Amara"), id, model.ReminderSend{Actions: ids, Again: true, Seen: 1 << 40}); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) reminderState(id, email string) string {
	k.t.Helper()
	var state string
	if err := k.db.Read.QueryRowContext(k.t.Context(), `SELECT status || ' ' || attempts FROM reminder_mails WHERE reminder_id = ? AND email = ?`, id, email).Scan(&state); err != nil {
		k.t.Fatal(err)
	}
	return state
}

// opens says which actions the links of an email open.
func (k *kit) opens(m message) []string {
	k.t.Helper()
	var ids []string
	links := anyLink.FindAllString(m.text, -1)
	if inPage := anyLink.FindAllString(m.html, -1); !slices.Equal(links, inPage) {
		k.t.Error("the page and the text of an email have different links")
	}
	for _, link := range links {
		_, id, err := k.actions.OpenLink(k.t.Context(), strings.TrimPrefix(link, origin+"/fix#"), "192.0.2.1")
		if err != nil {
			k.t.Error(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestReminderMails(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	const second = "second@outside.example"
	ids := k.given(false, "Tom", outside, "Tom", outside, second, "Tom", second)
	first := map[string]string{}
	for _, m := range k.took() {
		if found := linkIn.FindStringSubmatch(m.text); found != nil {
			_, id, _ := k.actions.OpenLink(t.Context(), found[1], "192.0.2.1")
			first[id] = found[1]
		}
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE actions SET due_date = '2027-01-08' WHERE id = ?`, ids[3]); err != nil {
		t.Fatal(err)
	}

	// Ids 5 and 6 are closed after the button was pressed, so one email is shorter and one does not go.
	press := k.remind(ids[0], ids[1], ids[2], ids[3], ids[5])
	alone := k.remind(ids[6])
	k.step(k.person("Tom"), ids[5], model.ActionChange{Step: model.ActionStepFixed})
	k.step(k.person("Amara"), ids[6], model.ActionChange{Step: model.ActionStepFixed})
	reminders := map[string]message{}
	for _, m := range k.took() {
		if strings.HasPrefix(m.words(t, "Subject"), "Reminder: ") {
			reminders[strings.Trim(m.Get("To"), "<>")] = m
		}
	}
	tom := k.person("Tom").Email
	if len(reminders) != 2 || k.reminderState(press, tom) != "sent 1" || k.reminderState(alone, second) != "dropped 0" {
		t.Fatalf("%d reminders, %s, %s", len(reminders), k.reminderState(press, tom), k.reminderState(alone, second))
	}
	m := reminders[tom]
	if m.words(t, "Subject") != "Reminder: 2 open actions" || anyLink.MatchString(m.text+m.html) || strings.Contains(m.text+m.html, ids[5]) {
		t.Errorf("Tom reads %q\n%s", m.words(t, "Subject"), m.text)
	}
	for _, id := range []string{ids[0], ids[2]} {
		if strings.Count(m.text, origin+"/actions/"+id+"\n") != 1 || strings.Count(m.html, `href="`+origin+"/actions/"+id+`"`) != 1 {
			t.Errorf("Tom cannot open %s:\n%s", id, m.text)
		}
	}
	m = reminders[outside]
	want := "Hello,\nNorthside reminds you of 2 open actions that you still have to fix. One of them is late.\n\n" +
		"Fire log up to date, Harbour Street\nWhat to do: Fill in the log\nDue: Friday 8 January 2027, 3 days late\nPriority: Medium\nLINK\n\n" +
		"Fire log up to date, Harbour Street\nWhat to do: Fill in the log\nDue: Thursday 14 January 2027\nPriority: Medium\nLINK\n\n" +
		"The links are only for you, so please do not pass them on.\n"
	if got := anyLink.ReplaceAllString(m.text, "LINK"); got != want {
		t.Errorf("the one outside reads\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(m.text+m.html, "/actions/") || strings.Contains(m.text+m.html, "Amara") {
		t.Error("the one outside learns too much")
	}
	if got := k.opens(m); !slices.Equal(got, []string{ids[3], ids[1]}) {
		t.Errorf("the links open %v, want %v", got, []string{ids[3], ids[1]})
	}

	// The links from before go on for seven days, and those of an action that was not in it go on without an end.
	var jobs string
	if err := k.db.Read.QueryRowContext(t.Context(), `SELECT coalesce(group_concat(payload || last_error), '') FROM jobs`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	for _, link := range anyLink.FindAllString(m.text, -1) {
		if token := strings.TrimPrefix(link, origin+"/fix#"); strings.Contains(jobs+k.log.String(), token) {
			t.Error("a token is in the jobs or in the log")
		}
	}
	works := func(id string) bool {
		_, _, err := k.actions.OpenLink(t.Context(), first[id], "192.0.2.1")
		return err == nil
	}
	if !works(ids[1]) || !works(ids[4]) {
		t.Error("a link from before ended at once")
	}
	k.wait(7*24*time.Hour + time.Minute)
	if works(ids[1]) || !works(ids[4]) {
		t.Error("a link from before goes on, or one ended that no newer one was sent for")
	}
	if got := k.opens(m); len(got) != 2 {
		t.Error("the links of the reminder ended")
	}
}

func TestReminderAboutOne(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	ids := k.given(true, "Tom")
	k.took()
	k.remind(ids...)
	got := k.took()
	if len(got) != 1 || got[0].words(t, "Subject") != "Reminder: Fire log up to date, Harbour Street" {
		t.Fatalf("%d emails", len(got))
	}
	want := "Hello,\nNorthside reminds you of an action that you still have to fix.\n\n" +
		"Fire log up to date, Harbour Street\nWhat to do: Fill in the log\nDue: Thursday 14 January 2027\nPriority: Medium\n" + origin + "/actions/" + ids[0] + "\n\n" +
		"The app asks you to sign in when you open the link.\n"
	if got[0].text != want {
		t.Errorf("got\n%s\nwant\n%s", got[0].text, want)
	}
}

func TestReminderAboutMany(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	var fixers []string
	for range 23 {
		fixers = append(fixers, "Tom", outside)
	}
	ids := k.given(true, fixers...)
	k.took()
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE actions SET text = ?`, strings.Repeat("Write it down.\n", 60)); err != nil {
		t.Fatal(err)
	}
	before := k.links()
	k.remind(ids...)
	got := k.took()
	if len(got) != 2 {
		t.Fatalf("%d emails", len(got))
	}
	for _, m := range got {
		end := "There are 3 more. You find the links in the emails that you got about them before.\nThe links are only for you, so please do not pass them on.\n"
		if strings.Contains(m.Get("To"), "tom@") {
			end = "There are 3 more.\n\nAll your actions are here, after signing in:\n" + origin + "/actions\n"
		}
		if m.words(t, "Subject") != "Reminder: 23 open actions" || strings.Count(m.text, "\nDue: ") != 20 || !strings.HasSuffix(m.text, end) || len(m.text) > 20*600 ||
			!strings.Contains(m.text, "These are the 20 that are due first.") {
			t.Errorf("%s: %d letters\n%s", m.Get("To"), len(m.text), m.text[max(0, len(m.text)-600):])
		}
	}
	if n := k.links() - before; n != 20 {
		t.Errorf("%d new links for 20 actions", n)
	}
}

func TestReminderTriesAgain(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	ids := k.given(true, outside, outside)
	k.took()
	before := k.links()
	answer := func(end string) {
		k.server.Lock()
		defer k.server.Unlock()
		k.server.Answer = func(command, _ string) string {
			if command == "." {
				return end
			}
			return ""
		}
	}
	answer("451 later")
	press := k.remind(ids...)
	k.run()
	if got := k.reminderState(press, outside); got != "waiting 1" || k.links() != before {
		t.Errorf("%s, and %d links that nobody has", got, k.links()-before)
	}
	answer("")
	k.wait(time.Minute)
	if got := k.took(); len(got) != 1 || len(k.opens(got[0])) != 2 || k.reminderState(press, outside) != "sent 2" {
		t.Errorf("%d emails, %s", len(got), k.reminderState(press, outside))
	}
	answer("554 no")
	press = k.remind(ids...)
	k.run()
	now, err := k.actions.Get(t.Context(), k.person("Amara"), ids[0])
	if got := k.reminderState(press, outside); got != "failed 1" || err != nil || now.EmailProblem == "" || k.links() != before+2 {
		t.Error(fmt.Sprint(got, " ", now.EmailProblem, " ", k.links()-before, " ", err))
	}
	// It did not leave, so it does not count as the one of today.
	if got, err := k.actions.Ask(t.Context(), k.person("Amara"), ids[:1]); err != nil || got.All.Actions != 1 {
		t.Errorf("%+v, %v", got, err)
	}
}
