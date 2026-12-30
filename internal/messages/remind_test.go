package messages_test

import (
	"errors"
	"testing"

	"audit/internal/audits"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/testkit"
)

// remind asks for a reminder to these people and returns its id.
func (k *kit) remind(by, id string, names ...string) (string, error) {
	k.Helper()
	reminder := testkit.NewID()
	_, err := k.told.Remind(k.Context(), k.Who(by), id, reminder, model.RemindOf{People: k.ids(names...)})
	return reminder, err
}

func (k *kit) mails(reminder string) string {
	k.Helper()
	return k.text(`SELECT coalesce(group_concat(name, ' '), '') FROM (SELECT u.first_name AS name FROM message_mails x JOIN users u ON u.id = x.user_id WHERE x.reminder_id = ? ORDER BY u.first_name)`, reminder)
}

// A reminder goes to those who have not confirmed, once a day.
func TestRemind(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	refused := func(what, want string, err error) {
		t.Helper()
		if got := fields(t, err)["people"]; got != want {
			t.Errorf("%s: %q", what, got)
		}
	}
	in := k.message("Nia", "Omar", "Sol", "Una")
	draft := testkit.NewID()
	if _, err := k.told.Save(t.Context(), k.Who("Amara"), draft, in); err != nil {
		t.Fatal(err)
	}
	if _, err := k.remind("Amara", draft, "Nia"); !errors.Is(err, messages.ErrDraft) {
		t.Fatal(err)
	}
	id := k.publish(in)
	_, err := k.remind("Amara", id, "Nia")
	refused("before it starts", "Nobody is left to remind.", err)

	k.at("2027-01-11T10:00:00Z")
	if _, err := k.seen("Nia", id, "2027-01-11", "2027-01-11T09:30:00Z", "2027-01-11T09:31:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.seen("Omar", id, "2027-01-11", "2027-01-11T09:30:00Z", ""); err != nil {
		t.Fatal(err)
	}
	k.disable("Una", true)
	if got := k.get(id); names(got.Reminder.People) != "Omar Sol" || got.Reminder.Today || got.Reminder.LastAt != nil {
		t.Fatalf("%+v", got.Reminder)
	}
	if _, err := k.remind("Ada", id, "Omar"); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("an admin of another place", err)
	}
	// The page was opened before Nia confirmed and Una was disabled: neither gets anything.
	first, err := k.remind("Amara", id, "Nia", "Omar", "Una")
	if err != nil || k.mails(first) != "Omar" {
		t.Fatal(k.mails(first), err)
	}
	if _, err := k.told.Remind(t.Context(), k.Who("Amara"), id, first, model.RemindOf{People: k.ids("Omar", "Sol")}); err != nil || k.mails(first) != "Omar" {
		t.Fatal("the same one again", k.mails(first), err)
	}
	if _, err := k.told.Remind(t.Context(), k.Who("Boss"), id, first, model.RemindOf{People: k.ids("Sol")}); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("the id of somebody else's", err)
	}
	k.at("2027-01-11T23:59:59Z")
	_, err = k.remind("Boss", id, "Sol")
	refused("twice a day", "There was a reminder of this message today already. The next one can go tomorrow.", err)
	if got := k.get(id); !got.Reminder.Today {
		t.Errorf("%+v", got.Reminder)
	}
	k.at("2027-01-12T00:00:00Z")
	second, err := k.remind("Boss", id, "Omar", "Sol")
	if err != nil || k.mails(second) != "Omar Sol" || k.text(`SELECT count(*) FROM jobs WHERE kind = ?`, messages.MailJob) != "3" {
		t.Fatal(k.mails(second), err)
	}
	if _, err := k.told.Stop(t.Context(), k.Who("Amara"), id); err != nil {
		t.Fatal(err)
	}
	k.at("2027-01-13T09:00:00Z")
	_, err = k.remind("Amara", id, "Omar")
	refused("stopped", "This message is stopped, so nobody has to be reminded of it.", err)

	// Where nobody has to confirm anything, it goes to those who have not read it.
	in.MustConfirm, in.Chosen = false, k.ids("Omar", "Sol")
	in.StartOn = "2027-01-13"
	read := k.publish(in)
	if _, err := k.seen("Omar", read, "2027-01-13", "2027-01-13T09:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	if got := names(k.get(read).Reminder.People); got != "Sol" {
		t.Error(got)
	}
}

// Whoever confirms, is disabled or gets another email before the email goes out does not get it.
func TestTold(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.publish(k.message("Nia", "Omar", "Sol", "Una"))
	k.at("2027-01-11T10:00:00Z")
	reminder, err := k.remind("Amara", id, "Nia", "Omar", "Sol", "Una")
	k.must(err)
	told := func() string {
		t.Helper()
		var list []model.NameChoice
		for _, name := range []string{"Nia", "Omar", "Sol", "Una"} {
			p := messages.MailPayload{CompanyID: k.Company, Email: k.text(`SELECT email FROM message_mails WHERE reminder_id = ? AND user_id = ?`, reminder, k.People[name]),
				MailID: k.text(`SELECT id FROM message_mails WHERE reminder_id = ? AND user_id = ?`, reminder, k.People[name])}
			got, err := k.told.Told(t.Context(), p)
			k.must(err)
			if got != nil {
				list = append(list, model.NameChoice{Name: name})
			}
		}
		return names(list)
	}
	if got := told(); got != "Nia Omar Sol Una" {
		t.Fatal(got)
	}
	if _, err := k.seen("Nia", id, "2027-01-11", "2027-01-11T09:59:00Z", "2027-01-11T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	k.disable("Una", true)
	k.Exec(`UPDATE users SET email = 'new@northside.example' WHERE id = ?`, k.People["Sol"])
	if got := told(); got != "Omar" {
		t.Fatal(got)
	}
	if _, err := k.told.Stop(t.Context(), k.Who("Amara"), id); err != nil {
		t.Fatal(err)
	}
	if got := told(); got != "" {
		t.Fatal(got)
	}
}
