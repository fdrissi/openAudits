package mail_test

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

// on moves the clock to a time in UTC, such as "2027-01-12 09:00", and does what is due.
func (k *kit) on(at string) {
	k.t.Helper()
	now, err := time.Parse("2006-01-02 15:04", at)
	if err != nil {
		k.t.Fatal(err)
	}
	k.wait(now.Sub(k.clock()))
	k.run()
}

// plan saves a schedule of every day from 12 January at Harbour Street by 15:00, with an email two hours before that. It
// returns the audit of the first day.
func (k *kit) plan(set func(*model.ScheduleChange)) string {
	k.t.Helper()
	if k.one(`SELECT count(*) FROM checklists WHERE name = 'Doors <b>&'`) == "0" {
		if err := checklists.Add(k.t.Context(), k.db.Write, k.company, "Doors <b>&", model.Content{Sections: []model.Section{}}, testkit.Start); err != nil {
			k.t.Fatal(err)
		}
		if err := jobs.Add(k.t.Context(), k.db.Write, schedule.WatchJob, schedule.WatchJob, nil, k.clock()); err != nil {
			k.t.Fatal(err)
		}
	}
	c := model.ScheduleChange{Rev: 1, ScheduleDetails: model.ScheduleDetails{
		Title: "Every door", ChecklistID: k.one(`SELECT id FROM checklists WHERE name = 'Doors <b>&'`), SiteIDs: []string{k.one(`SELECT id FROM sites WHERE code = 'HS'`)},
		PeopleIDs: []string{k.person("Tom").ID}, FinishBy: "15:00", Warns: true, WarnNumber: 2, WarnUnit: model.WarnUnitHours,
		Rule: model.Rule{Frequency: model.FrequencyDaily, Every: 1, Unit: model.RuleUnitDays, Weekdays: []int{}, MonthDay: model.MonthDayLast, Day: 1, Week: 1, Weekday: 1, Start: "2027-01-12", Ends: model.EndsNever, Times: 1},
	}}
	if set != nil {
		set(&c)
	}
	id := testkit.NewID()
	if _, err := k.planned.Save(k.t.Context(), k.me(), id, c); err != nil {
		k.t.Fatal(err)
	}
	return k.one(`SELECT id FROM occurrences WHERE schedule_id = ? AND day = ?`, id, c.Rule.Start)
}

func (k *kit) hand(id, name string) {
	k.t.Helper()
	v, err := k.planned.Open(k.t.Context(), k.me(), id)
	if err == nil {
		_, err = k.planned.Hand(k.t.Context(), k.me(), id, model.OccurrencePerson{PersonID: k.person(name).ID, Rev: v.Rev + 1})
	}
	if err != nil {
		k.t.Fatal(err)
	}
}

// begin starts a planned audit as Tom at the time it is now.
func (k *kit) begin(id string) {
	k.t.Helper()
	k.audit = testkit.NewID()
	tom, now := k.person("Tom").ID, k.clock()
	if _, err := k.audits.Save(k.t.Context(), testkit.Who(k.t, k.db, tom), k.audit, model.AuditDetails{
		ChecklistVersionID: k.one(`SELECT current_version_id FROM checklists WHERE name = 'Doors <b>&'`), SiteID: k.one(`SELECT site_id FROM occurrences WHERE id = ?`, id),
		AuditorID: tom, Date: now.Format(time.DateOnly), StartedAt: db.Time(now), Rev: 1, OccurrenceID: id, SentAt: db.Time(now),
	}); err != nil {
		k.t.Fatal(err)
	}
}

// auditor is who started the audit.
func (k *kit) auditor() access.Person {
	k.t.Helper()
	return testkit.Who(k.t, k.db, k.one(`SELECT created_by FROM audits WHERE id = ?`, k.audit))
}

// done is what a phone sends that finished the audit some time ago.
func (k *kit) done(ago time.Duration) {
	k.t.Helper()
	at := db.Time(k.clock().Add(-ago))
	k.finish(model.Finish{Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at, Signature: model.Signature{Name: "Tom Lindqvist", SignedAt: at}})
}

// only expects one email to a person with this subject and text.
func (k *kit) only(to, subject, text string) message {
	k.t.Helper()
	took := k.took()
	if len(took) != 1 {
		k.t.Fatalf("%d emails, want the one %q", len(took), subject)
	}
	m := took[0]
	if got := m.words(k.t, "Subject"); m.Get("To") != "<"+to+">" || got != subject {
		k.t.Errorf("to %s: %q, want %q", m.Get("To"), got, subject)
	}
	if m.text != text {
		k.t.Errorf("got\n%s\nwant\n%s", m.text, text)
	}
	if strings.Contains(m.html, "<b>") || !strings.Contains(m.html, "Doors &lt;b&gt;&amp;") {
		k.t.Error("the page of the email does not escape what people typed")
	}
	return m
}

func TestMailBeforeItIsDue(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := k.plan(func(c *model.ScheduleChange) { c.Locks, c.Description = true, "Take the key.\nMind <b>the step</b>." })
	k.on("2027-01-12 12:59")
	if n := len(k.took()); n != 0 {
		t.Fatalf("%d emails too early", n)
	}
	k.on("2027-01-12 13:00")
	link := origin + "/start/" + id
	m := k.only("tom@northside.example", "Due Tuesday 12 January 2027, 15:00: Doors <b>&, Harbour Street", "Hello,\nNorthside reminds you of an audit that is due soon.\n\n"+
		"Doors <b>&, Harbour Street\nSchedule: Every door\nDue: Tuesday 12 January 2027, 15:00\nNobody can start it after that.\nTake the key.\nMind <b>the step</b>.\n"+link+"\n\n"+
		"The app asks you to sign in when you open the link.\n")
	if strings.Count(m.html, `<a href="`+link+`"`) != 1 || !strings.Contains(m.html, ">Open this audit</a>") || strings.Count(m.html, "<a ") != 1 {
		t.Error("the page of the email has another link:\n" + m.html)
	}

	// The site is where the clocks are an hour ahead, and one that can be started only from some time on says so.
	k.do(`UPDATE sites SET time_zone = 'Europe/Paris' WHERE code = 'HS'`)
	id = k.plan(func(c *model.ScheduleChange) {
		c.Title, c.Rule.Start, c.StartTime, c.WarnNumber = "Doors <b>&", "2027-01-20", "14:00", 6
	})
	k.do(`UPDATE occurrences SET warned_at = 'x' WHERE id <> ?`, id)
	k.on("2027-01-20 08:00")
	k.only("tom@northside.example", "Due Wednesday 20 January 2027, 15:00: Doors <b>&, Harbour Street", "Hello,\nNorthside reminds you of an audit that is due soon.\n\n"+
		"Doors <b>&, Harbour Street\nStart: from Wednesday 20 January 2027, 14:00\nDue: Wednesday 20 January 2027, 15:00, on the clocks at the site\n"+origin+"/start/"+id+"\n\n"+
		"The app asks you to sign in when you open the link.\n")
}

func TestMailBeforeManyAreDue(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	var ids []string
	for i := range 23 {
		ids = append(ids, k.plan(func(c *model.ScheduleChange) {
			c.Title = fmt.Sprintf("Round %02d", i)
			c.Description = strings.Repeat("Look at each door. ", 20)
			if i > 2 {
				c.PeopleIDs = append(c.PeopleIDs, k.person("Priya").ID)
			}
		}))
	}
	k.on("2027-01-12 13:00")
	took := map[string]message{}
	for _, m := range k.took() {
		took[m.Get("To")] = m
	}
	tom, priya := took["<tom@northside.example>"], took["<priya@northside.example>"]
	if len(took) != 2 || tom.words(t, "Subject") != "23 audits due soon" || priya.words(t, "Subject") != "20 audits due soon" {
		t.Fatalf("%d emails, %q and %q", len(took), tom.words(t, "Subject"), priya.words(t, "Subject"))
	}
	if !strings.Contains(tom.text, "Northside reminds you of 23 audits that are due soon. These are the 20 that are due first.\n") ||
		!strings.HasSuffix(tom.text, "\n\nThere are 3 more.\n\nAll of them are here, after signing in:\n"+origin+"/schedule\n") {
		t.Error(tom.text)
	}
	if strings.Contains(priya.text, "more") || strings.Contains(priya.text, ids[2]) || strings.Count(priya.text, origin+"/start/") != 20 || strings.Count(priya.text, "...\n") != 20 {
		t.Error(priya.text)
	}
}

func TestMailHandedOver(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := k.plan(nil)
	k.hand(id, "Joel")
	k.only("joel@northside.example", "Audit for you: Doors <b>&, Harbour Street", "Hello,\nAmara Osei gave you this audit. It is for this day only.\n\n"+
		"Doors <b>&, Harbour Street\nSchedule: Every door\nStart: from Tuesday 12 January 2027, 00:00\nDue: Tuesday 12 January 2027, 15:00\n"+origin+"/start/"+id+"\n\n"+
		"The app asks you to sign in when you open the link.\n")

	// It is somebody else's before the email went, or nobody has to do it any more.
	k.hand(id, "Priya")
	k.do(`UPDATE users SET disabled_at = 'x' WHERE first_name = 'Priya'`)
	if n := len(k.took()); n != 0 {
		t.Errorf("%d emails to who cannot sign in", n)
	}
	k.hand(id, "Tom")
	if _, err := k.planned.Skip(t.Context(), k.me(), id, model.OccurrenceSkip{Skipped: true, Reason: "Closed", Rev: 4}); err != nil {
		t.Fatal(err)
	}
	if n := len(k.took()); n != 0 {
		t.Errorf("%d emails about one that is skipped", n)
	}
	if got := k.one(`SELECT group_concat(status, ' ' ORDER BY id) FROM schedule_mails`); got != "sent dropped dropped" {
		t.Error(got)
	}
}

func TestMailLateAndDone(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	const outside = "Boss@Outside.Example"
	tell := func(to string, day int, locks bool) string {
		return k.plan(func(c *model.ScheduleChange) {
			c.Warns, c.Notifies, c.Notify, c.Locks = false, true, to, locks
			c.Rule.Start, c.Rule.Ends, c.Rule.Times = fmt.Sprintf("2027-01-%d", day), model.EndsCount, 1
		})
	}
	const why = "You get this because your address is in the schedule of this audit.\n"
	const title = "Doors <b>&, Harbour Street\nSchedule: Every door\n"

	// The owner can open it in the schedule. Then Tom sends one that he finished in time without a signal.
	id := tell("owner@northside.example", 12, true)
	k.on("2027-01-12 14:30")
	k.begin(id)
	k.on("2027-01-12 15:01")
	k.only("owner@northside.example", "Late: Doors <b>&, Harbour Street", "Hello,\nThis audit was not finished in time.\n\n"+title+
		"It was due: Tuesday 12 January 2027, 15:00\nTom Lindqvist started it and has not finished it.\n"+origin+"/schedule?week=2027-01-11&open="+id+"\n\n"+
		"The app asks you to sign in when you open the link.\n"+why)
	k.on("2027-01-12 16:20")
	k.done(90 * time.Minute)
	k.only("owner@northside.example", "Done: Doors <b>&, Harbour Street", "Hello,\nTom Lindqvist finished this audit in time.\n\n"+title+
		"Finished: Tuesday 12 January 2027, 14:50\nIt was due: Tuesday 12 January 2027, 15:00\n"+
		"The phone sent it only at Tuesday 12 January 2027, 16:20. That is why an email said before that it was late.\n"+origin+"/audits/"+k.audit+"/report\n\n"+
		"The app asks you to sign in when you open the link.\n"+why)

	// Somebody outside gets no links. One that is late can still be done.
	id = tell(outside, 13, false)
	k.on("2027-01-13 15:01")
	k.only(outside, "Late: Doors <b>&, Harbour Street", "Hello,\nThis audit was not finished in time.\n\n"+title+
		"It was due: Wednesday 13 January 2027, 15:00\nNobody has started it yet.\n\n"+why)
	k.begin(id)
	k.done(0)
	k.only(outside, "Done late: Doors <b>&, Harbour Street", "Hello,\nTom Lindqvist finished this audit, but late.\n\n"+title+
		"Finished: Wednesday 13 January 2027, 15:01\nIt was due: Wednesday 13 January 2027, 15:00\n\n"+why)

	// Priya may not set up, so she has no link to the week of everybody. Two at once are one email.
	tell("priya@northside.example", 14, true)
	tell("priya@northside.example", 14, false)
	k.on("2027-01-14 15:01")
	took := k.took()
	if len(took) != 1 || took[0].words(t, "Subject") != "Late: 2 audits" || strings.Contains(took[0].text, "http") ||
		!strings.Contains(took[0].text, "2 audits were not finished in time.") || !strings.Contains(took[0].text, "Nobody started it, and it cannot be started any more.\n") {
		t.Errorf("%d emails: %+v", len(took), took)
	}

	// Done while the email that it is late still waits: only the one that it is done goes.
	id = tell("joel@northside.example", 15, false)
	k.on("2027-01-15 14:50")
	k.begin(id)
	k.wait(11 * time.Minute)
	if err := k.planned.Watch(t.Context(), nil); err == nil {
		t.Error("the look does not come back")
	}
	k.done(5 * time.Minute)
	k.only("joel@northside.example", "Done: Doors <b>&, Harbour Street", "Hello,\nTom Lindqvist finished this audit in time.\n\n"+title+
		"Finished: Friday 15 January 2027, 14:56\nIt was due: Friday 15 January 2027, 15:00\n"+origin+"/audits/"+k.audit+"/report\n\nThe app asks you to sign in when you open the link.\n"+why)

	// Somebody who cannot sign in any more learns nothing.
	k.do(`UPDATE users SET disabled_at = 'x' WHERE first_name = 'Joel'`)
	tell("joel@northside.example", 16, false)
	k.on("2027-01-16 15:01")
	if n := len(k.took()); n != 0 {
		t.Errorf("%d emails to who cannot sign in", n)
	}
}

// The app stops after the look and before the sending, and the mail server does not answer at first.
func TestScheduleMailIsSentOnce(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.plan(nil)
	k.wait(30 * time.Hour) // 13:00 on the 12th
	if err := k.planned.Watch(t.Context(), nil); err == nil {
		t.Error("the look does not come back")
	}
	k.start()
	var tries atomic.Int32
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "." && tries.Add(1) == 1 {
			return "451 4.3.0 Try again later"
		}
		return ""
	}
	k.server.Unlock()
	if n := len(k.took()); n != 0 {
		t.Errorf("%d emails through a server that says no", n)
	}
	k.wait(time.Minute)
	if n := len(k.took()); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}
	k.start()
	k.wait(time.Minute)
	if n := len(k.took()); n != 0 {
		t.Errorf("%d emails after another start", n)
	}
}

func TestWeeklyReminder(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	const second = "second@outside.example"
	k.given(false, "Tom", "Tom", outside, second)
	k.took()
	if err := actions.BeginWeekly(t.Context(), k.db.Write, k.clock()); err != nil {
		t.Fatal(err)
	}
	reminded := func(want ...string) {
		t.Helper()
		var got []string
		for _, m := range k.took() {
			got = append(got, strings.Trim(m.Get("To"), "<>")+" "+m.words(t, "Subject"))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("at %s: %q, want %q", k.clock().Format("Mon 2 Jan 15:04"), got, want)
		}
	}
	const one = "Reminder: Fire log up to date, Harbour Street"
	all := []string{outside + " " + one, second + " " + one, "tom@northside.example Reminder: 2 open actions"}
	k.on("2027-01-18 08:00") // a Monday, and it is off
	reminded()
	k.on("2027-01-18 08:10")
	k.do(`UPDATE companies SET weekly_after = ?`, db.Time(k.clock()))
	k.on("2027-01-18 08:30") // switched on after this Monday
	reminded()
	k.on("2027-01-25 07:59")
	reminded()
	k.on("2027-01-25 08:00")
	reminded(all...)
	k.start()
	k.on("2027-01-25 08:15")
	reminded()

	// Off for half an hour, for two hours, and stopped before the Monday was written down.
	k.on("2027-02-01 08:30")
	after := k.one(`SELECT weekly_after FROM companies WHERE weekly_after IS NOT NULL`)
	reminded(all...)
	k.do(`UPDATE companies SET weekly_after = '2027-01-26T00:00:00.000Z'`)
	k.start()
	k.on("2027-02-01 08:45")
	reminded()
	if now := k.one(`SELECT weekly_after FROM companies WHERE weekly_after IS NOT NULL`); now <= after {
		t.Errorf("the Monday is written down as %s after %s", now, after)
	}
	k.on("2027-02-08 09:00")
	reminded()

	// 08:00 is on the clocks of the owner, and in summer the clocks there are ahead.
	k.do(`UPDATE users SET time_zone = 'America/St_Johns' WHERE is_owner`)
	k.on("2027-02-15 11:15")
	reminded()
	k.on("2027-02-15 11:30")
	reminded(all...)
	k.do(`UPDATE users SET time_zone = 'Europe/London' WHERE is_owner`)
	k.on("2027-03-29 07:00")
	reminded(all...)
	k.do(`UPDATE users SET time_zone = '' WHERE is_owner`) // UTC then
	k.on("2027-04-05 07:59")
	reminded()
	k.on("2027-04-05 08:00")
	reminded(all...)

	// Who was reminded by hand this morning gets no second one, and nobody gets one when all is closed.
	k.on("2027-04-12 07:30")
	k.remind(strings.Split(k.one(`SELECT group_concat(id) FROM actions WHERE fixer_user_id IS NOT NULL`), ",")...)
	k.took()
	k.on("2027-04-12 08:00")
	reminded(all[:2]...)
	k.do(`UPDATE actions SET status = 'closed'`)
	k.on("2027-04-19 08:00")
	reminded()
}
