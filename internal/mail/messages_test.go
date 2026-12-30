package mail_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/model"
	"audit/internal/testkit"
)

// announce publishes a message to people that is there since 07:00 today, and returns its id.
func (k *kit) announce(confirm bool, names ...string) string {
	k.t.Helper()
	ids := []string{}
	for _, name := range names {
		ids = append(ids, k.person(name).ID)
	}
	id, today := testkit.NewID(), k.clock().Format(time.DateOnly)
	_, err := k.told.Publish(k.t.Context(), k.me(), id, model.SaveMessage{Rev: 1, MessageDetails: model.MessageDetails{
		Place: model.MessageForAll, SendTo: model.MessageToPeople, Chosen: ids, Title: "Fridge doors <b>& more", Text: "Only in the app: keep them shut.",
		Frequency: model.MessageDaily, StartOn: today, EndOn: k.clock().AddDate(0, 0, 9).Format(time.DateOnly), StartTime: "07:00", MustConfirm: confirm,
	}})
	k.must(err)
	return id
}

func (k *kit) remindOf(message string, names ...string) {
	k.t.Helper()
	ids := []string{}
	for _, name := range names {
		ids = append(ids, k.person(name).ID)
	}
	_, err := k.told.Remind(k.t.Context(), k.me(), message, testkit.NewID(), model.RemindOf{People: ids})
	k.must(err)
}

func TestReminderOfAMessage(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := k.announce(true, "Tom", "Priya", "Joel")
	if n := len(k.took()); n != 0 {
		t.Fatalf("publishing sent %d emails", n)
	}
	k.remindOf(id, "Tom", "Priya", "Joel")
	// Priya confirms before the email leaves.
	at := k.clock().Format(time.RFC3339)
	_, err := k.told.Seen(t.Context(), k.person("Priya").Person, id, "2027-01-11", model.SaveSeen{ReadAt: at, ConfirmedAt: &at, SentAt: at})
	k.must(err)
	var got []string
	for _, m := range k.took() {
		got = append(got, m.Get("To"))
		if m.words(t, "Subject") != "Please confirm: Fridge doors <b>& more" || m.Get("Cc") != "" ||
			m.text != "Hello,\nthere is a message for you in the audit app of Northside. You have not confirmed yet that you have read it.\n\nFridge doors <b>& more\n\nThe message is here, after signing in:\n"+origin+"/messages\n" {
			t.Errorf("%s\n%s", m.words(t, "Subject"), m.text)
		}
		if strings.Contains(m.html, "<b>") || strings.Count(m.html, `href="`+origin+`/messages"`) != 1 {
			t.Error(m.html)
		}
		for _, name := range []string{"Amara", "Tom", "Priya", "Joel", "shut"} {
			if strings.Contains(m.text+m.html, name) {
				t.Errorf("the email to %s says %q", m.Get("To"), name)
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"<joel@northside.example>", "<tom@northside.example>"}) {
		t.Errorf("the emails went to %v", got)
	}

	k.wait(24 * time.Hour)
	k.remindOf(k.announce(false, "Tom"), "Tom")
	if list := k.took(); len(list) != 1 || list[0].words(t, "Subject") != "Please read: Fridge doors <b>& more" || !strings.Contains(list[0].text, "You have not read it yet.") {
		t.Errorf("%+v", list)
	}
}

// The app is stopped in the middle of a reminder. After the next start only those who are left get an email.
func TestStoppedInTheMiddleOfAReminder(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := k.announce(true, "Tom", "Priya", "Joel")
	k.remindOf(id, "Tom", "Priya", "Joel")
	ctx, stop := context.WithCancel(t.Context())
	taken := 0
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "MAIL" {
			if taken++; taken == 2 {
				stop()
			}
		}
		return ""
	}
	k.server.Unlock()
	if err := k.queue.RunDue(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got := k.copies(); len(got) != 2 {
		t.Fatalf("before the start: %v", got)
	}
	k.start()
	k.run()
	k.start()
	k.run()
	k.expectCopies(map[string]int{"tom": 1, "priya": 1, "joel": 1})
	if got := k.one(`SELECT group_concat(DISTINCT status) FROM message_mails`); got != "sent" {
		t.Error(got)
	}
}
