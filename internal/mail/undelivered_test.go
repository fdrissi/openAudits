package mail_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/auth"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

func (k *kit) refuse(all bool) {
	k.server.Lock()
	defer k.server.Unlock()
	k.server.Answer = func(command, _ string) string {
		if all && command == "." {
			return "554 5.7.1 no, " + origin
		}
		return ""
	}
}

// failed are the emails that somebody sees were not sent, one line each.
func (k *kit) failed(who access.Person) (list []string, keys []model.EmailKey) {
	k.t.Helper()
	got, err := k.mail.Undelivered(k.t.Context(), who)
	k.must(err)
	if got.Total != len(got.Emails) {
		k.t.Errorf("%d of %d", len(got.Emails), got.Total)
	}
	for _, one := range got.Emails {
		again := ""
		if one.Again {
			again = ", again"
		}
		list = append(list, string(one.Kind)+": "+one.What+": "+one.About+": "+one.Name+" <"+one.To+">"+again)
		keys = append(keys, one.EmailKey)
		if one.Reason != "The mail server refused the email." || one.At == "" {
			k.t.Errorf("%+v", one)
		}
	}
	slices.Sort(list)
	return list, keys
}

// Every kind of email that was given up on is shown to those who may know, and tried again once.
func TestUndelivered(t *testing.T) {
	t.Parallel()
	k, tom, priya := approving(t)
	k.refuse(true)
	k.finish(k.audited(map[string]string{"door": "no"}, asked("door", "Door closed", "")))
	k.plan(func(c *model.ScheduleChange) { c.WarnNumber = 6 })
	actions := k.given(false, outside, outside)
	k.run()
	k.remind(actions...)
	k.must(k.db.Tx(t.Context(), func(tx *sql.Tx) error {
		return errors.Join(auth.SendLink(t.Context(), tx, testkit.NewID(), model.LinkKindWelcome, priya, "priya@northside.example", k.clock()),
			auth.SendLink(t.Context(), tx, testkit.NewID(), model.LinkKindForgotten, k.person("Joel").ID, "joel@northside.example", k.clock()))
	}))
	k.must(jobs.Add(t.Context(), k.db.Write, schedule.WatchJob, schedule.WatchJob, nil, k.clock()))
	k.run()
	k.on("2027-01-12 09:30")
	k.remindOf(k.announce(true, "Joel"), "Joel")
	k.run() // the look at what is due asks for its email

	want := []string{
		"action: An action was given to this person: Fill in the log, Harbour Street:  <contractor@outside.example>, again",
		"action: An action was given to this person: Fill in the log, Harbour Street:  <contractor@outside.example>, again",
		"approval: Question to approve an audit: Doors <b>&, Harbour Street: Tom Lindqvist <tom@northside.example>, again",
		"approval: Question to approve an audit: Fire safety, Harbour Street: Tom Lindqvist <tom@northside.example>, again",
		"message: Reminder of a message: Fridge doors <b>& more: Joel Marsh <joel@northside.example>, again",
		"person: Link for a new password: : Joel Marsh <joel@northside.example>",
		"person: Welcome email: : Priya Nair <priya@northside.example>, again",
		"reminder: Reminder of open actions: Fill in the log, Harbour Street and 1 more:  <contractor@outside.example>, again",
		"schedule: Reminder of an audit that is due soon: Doors <b>&, Harbour Street, Tuesday 12 January 2027: Tom Lindqvist <tom@northside.example>, again",
	}
	list, keys := k.failed(k.me())
	if !slices.Equal(list, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(list, "\n"), strings.Join(want, "\n"))
	}

	// Who sees them: an auditor nothing at all, an admin of another site nothing of this one, and nobody the emails of
	// somebody whose access they may not change.
	if _, err := k.mail.Undelivered(t.Context(), k.person("Joel").Person); !errors.Is(err, access.ErrNotAllowed) {
		t.Error(err)
	}
	if _, err := k.mail.SendAgain(t.Context(), k.person("Joel").Person, keys); !errors.Is(err, access.ErrNotAllowed) {
		t.Error(err)
	}
	if got, _ := k.failed(testkit.Who(t, k.db, tom)); !slices.Equal(got, want) {
		t.Errorf("an admin sees\n%s", strings.Join(got, "\n"))
	}
	k.do(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE code = 'MR'`, tom)
	mill := testkit.Who(t, k.db, tom)
	if got, _ := k.failed(mill); len(got) != 0 {
		t.Errorf("an admin of Mill Road sees\n%s", strings.Join(got, "\n"))
	}
	left, err := k.mail.SendAgain(t.Context(), mill, keys)
	if err != nil || len(left.Emails) != 0 {
		t.Errorf("%+v %v", left, err)
	}
	k.do(`DELETE FROM user_places WHERE user_id = ?`, tom)

	// Tried again while the mail server still says no, and then when it does not.
	k.took()
	for range 2 {
		left, err := k.mail.SendAgain(t.Context(), k.me(), keys)
		if err != nil || left.Total != 1 || left.Emails[0].Again {
			t.Fatalf("%+v %v", left, err)
		}
	}
	k.run()
	if list, _ := k.failed(k.me()); !slices.Equal(list, want) {
		t.Fatalf("after another try\n%s", strings.Join(list, "\n"))
	}
	k.refuse(false)
	k.took()
	_, err = k.mail.SendAgain(t.Context(), k.me(), keys)
	k.must(err)
	k.run()
	_, err = k.mail.SendAgain(t.Context(), k.me(), keys)
	k.must(err)
	if got := len(k.took()); got != 8 {
		t.Errorf("%d emails went out, want 8", got)
	}
	if list, _ := k.failed(k.me()); !slices.Equal(list, want[5:6]) {
		t.Errorf("left\n%s", strings.Join(list, "\n"))
	}
	k.wait(14*24*time.Hour + time.Minute)
	if list, _ := k.failed(k.me()); len(list) != 0 {
		t.Errorf("two weeks later\n%s", strings.Join(list, "\n"))
	}
}
