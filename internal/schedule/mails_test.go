package schedule_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/testkit"
)

// watch does the job that looks what is due, which always wants to come back at the next full minute.
func (k *kit) watch() {
	k.t.Helper()
	var again jobs.Again
	if err := k.schedule.Watch(k.t.Context(), nil); !errors.As(err, &again) || !again.At.Equal(k.now.Truncate(time.Minute).Add(time.Minute)) {
		k.t.Fatal(err)
	}
}

// mails are the emails so far by kind and address, each with its days, and forgets them. Amara has the address owner@.
func (k *kit) mails() []string {
	k.t.Helper()
	got := strings.Split(k.text(`SELECT coalesce(group_concat(line, ';' ORDER BY line), '') FROM (
		SELECT m.kind || ' ' || substr(m.email, 1, instr(m.email, '@') - 1) || ' ' || (SELECT group_concat(substr(o.day, 9), ' ' ORDER BY o.day) FROM schedule_mail_items i JOIN occurrences o ON o.id = i.occurrence_id WHERE i.mail_id = m.id) || iif(m.status = 'waiting', '', ' ' || m.status) AS line
		FROM schedule_mails m WHERE EXISTS (SELECT 1 FROM jobs WHERE key = 'schedule-mail:' || m.id))`), ";")
	k.exec(`DELETE FROM jobs WHERE kind = 'schedule-mail'`)
	return slices.DeleteFunc(got, func(line string) bool { return line == "" })
}

// sends looks and expects these emails, and none of them a second time.
func (k *kit) sends(want ...string) {
	k.t.Helper()
	for range 2 {
		k.watch()
		if got := k.mails(); !slices.Equal(got, want) {
			k.t.Errorf("at %s: %q, want %q", k.now.Format("2 Jan 15:04"), got, want)
		}
		want = nil
	}
}

// warns is a schedule of every day by 15:00 with an email two hours before that, and one to Joel about what became of it.
func warns(c *model.ScheduleChange) {
	c.Warns, c.WarnNumber = true, 2
	c.Notifies, c.Notify = true, "joel@northside.example"
}

func TestReminders(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.add(warns)
	k.on("2027-01-12 12:59")
	k.sends()
	k.on("2027-01-12 13:00")
	// Two at once are one.
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() { _ = k.schedule.Watch(t.Context(), nil) })
	}
	both.Wait()
	if got := k.mails(); !slices.Equal(got, []string{"before owner 12", "before tom 12"}) {
		t.Errorf("two at once: %q", got)
	}
	k.sends()

	for _, step := range []struct {
		name, at string
		want     []string
	}{
		{"off for ten minutes", "2027-01-13 13:10", []string{"before owner 13", "before tom 13"}},
		{"off for two hours", "2027-01-14 14:59", nil},
		{"off over a night, late for longer than an hour too", "2027-01-15 08:00", nil},
		{"back in time", "2027-01-15 13:00", []string{"before owner 15", "before tom 15"}},
	} {
		t.Log(step.name)
		k.on(step.at)
		k.sends(step.want...)
	}
}

func TestManyRemindersAtOnce(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	for i := range 10 {
		k.add(func(c *model.ScheduleChange) {
			warns(c)
			c.Title = strings.Repeat("x", i+1)
			if i == 0 {
				c.PeopleIDs = []string{k.priya}
			}
		})
	}
	k.on("2027-01-12 13:00")
	k.sends("before owner"+strings.Repeat(" 12", 9), "before priya 12", "before tom"+strings.Repeat(" 12", 9))
	k.on("2027-01-12 15:01")
	k.sends("late joel" + strings.Repeat(" 12", 10))
}

// Nobody is reminded of what is not theirs to do any more.
func TestWhoIsReminded(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(warns)
	on := func(day string) string { return k.at(id, "2027-01-"+day) }
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.tom)
	k.on("2027-01-12 13:00")
	k.sends("before owner 12")
	k.exec(`UPDATE users SET disabled_at = NULL, email = '' WHERE id = ?`, k.tom)
	k.on("2027-01-13 13:00")
	k.sends("before owner 13")
	k.exec(`UPDATE users SET email = 'tom@northside.example' WHERE id = ?`, k.tom)

	// Handed over, skipped, started early and a site that is archived.
	k.must(k.hand(k.owner(), on("14"), k.priya))
	k.must(k.skip(on("15"), "Closed"))
	k.mails()
	k.on("2027-01-14 13:00")
	k.sends("before priya 14")
	k.on("2027-01-15 13:00")
	k.sends()
	k.on("2027-01-16 12:30")
	k.start(on("16"), k.tom)
	k.on("2027-01-16 13:00")
	k.sends()
	k.exec(`UPDATE sites SET archived_at = ? WHERE id = ?`, db.Time(k.now), k.mill)
	k.on("2027-01-17 13:00")
	k.sends()
	k.exec(`UPDATE sites SET archived_at = NULL WHERE id = ?`, k.mill)

	// Tom is out of the schedule from the 18th on.
	k.save(id, k.daily(func(c *model.ScheduleChange) {
		warns(c)
		c.Rev, c.From, c.PeopleIDs = 2, "2027-01-18", []string{k.amara}
	}))
	k.on("2027-01-18 13:00")
	k.sends("before owner 18")

	// One that was started without a signal and is not here yet: the reminder goes, and what comes later counts.
	k.on("2027-01-19 13:00")
	k.sends("before owner 19")
	if plan := k.begin(testkit.NewID(), k.amara, k.details(on("19"), k.amara, k.now.Add(-time.Hour))); plan.Apart != "" {
		t.Errorf("it does not count: %+v", plan)
	}
}

// What was sent is not sent again when the time of an audit moves, and what was not goes by the new time.
func TestReminderAfterAChange(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id, rev := k.add(warns), 1
	by := func(from, finish string) {
		rev++
		k.save(id, k.daily(func(c *model.ScheduleChange) {
			warns(c)
			c.Rev, c.From, c.FinishBy = rev, from, finish
		}))
	}
	k.on("2027-01-12 12:59")
	by("2027-01-12", "16:00")
	k.on("2027-01-12 13:00")
	k.sends()
	k.on("2027-01-12 14:00")
	k.sends("before owner 12", "before tom 12")
	by("2027-01-12", "17:00")
	k.on("2027-01-12 15:00")
	k.sends()
	k.exec(`UPDATE sites SET time_zone = 'Europe/Paris' WHERE id = ?`, k.mill)
	k.job()
	if due := k.text(`SELECT due_at FROM occurrences WHERE id = '` + k.at(id, "2027-01-12") + `'`); due != "2027-01-12T16:00:00.000Z" {
		t.Error("due at", due)
	}
	k.sends()
	k.on("2027-01-12 16:01") // 17:01 at the site
	k.sends("late joel 12")
	by("2027-01-12", "18:00")
	k.on("2027-01-12 17:01")
	k.sends()

	// A change from tomorrow on that brings the moment of the reminder closer than now, by less than an hour.
	k.on("2027-01-13 08:30")
	by("2027-01-13", "11:00")
	k.sends("before owner 13", "before tom 13")
}

// The clocks go forward at the site between the reminder and the time it is about.
func TestReminderOverAClockChange(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.add(func(c *model.ScheduleChange) {
		warns(c)
		c.Rule.Start, c.FinishBy, c.WarnNumber = "2027-03-28", "09:00", 12
	})
	k.on("2027-03-01 09:00")
	k.job()
	k.on("2027-03-27 19:59")
	k.sends()
	k.on("2027-03-27 20:00")
	k.sends("before owner 28", "before tom 28")
}

// A schedule that starts today does not write about times that were over before there was one.
func TestNoMailsAboutThePast(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.on("2027-01-12 14:00")
	id := k.add(warns)
	k.sends()
	k.on("2027-01-12 15:01")
	k.sends("late joel 12") // by then somebody could have done it

	k.on("2027-01-13 15:10")
	k.sends("late joel 13")
	other := k.add(func(c *model.ScheduleChange) { warns(c); c.Rule.Start = "2027-01-13" })
	k.sends()

	// One that was skipped and is planned again after its time.
	k.on("2027-01-14 12:00")
	k.must(k.skip(k.at(id, "2027-01-14"), "Closed"))
	k.on("2027-01-14 15:30")
	k.must(k.skip(k.at(id, "2027-01-14"), ""))
	k.sends("late joel 14") // the one of the second schedule
	if n := k.text(`SELECT count(*) FROM schedule_mail_items WHERE occurrence_id = '` + k.at(id, "2027-01-14") + `'`); n != "0" {
		t.Error("an email about the one that was planned again")
	}
	if n := k.text(`SELECT count(*) FROM occurrences WHERE schedule_id = '` + other + `' AND day < '2027-01-14'`); n != "0" {
		t.Error("days before the schedule")
	}
}

func TestLateAndDone(t *testing.T) {
	t.Parallel()
	for name, locks := range map[string]bool{"with the lock": true, "without the lock": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t)
			id := k.add(func(c *model.ScheduleChange) { warns(c); c.Warns, c.Locks = false, locks })
			at := func(day string) string { return k.at(id, "2027-01-"+day) }
			k.on("2027-01-12 15:00") // still in time
			k.sends()
			k.now = k.now.Add(time.Millisecond)
			k.sends("late joel 12")

			// Started and not finished in time: late, and done all the same once it is.
			k.on("2027-01-13 14:00")
			audit, _ := k.start(at("13"), k.tom)
			k.on("2027-01-13 15:01")
			k.sends("late joel 13")
			k.finish(audit)
			k.sends("done joel 13")

			// Done in time, and one that was finished late before anybody looked.
			k.on("2027-01-14 14:00")
			audit, _ = k.start(at("14"), k.tom)
			k.finish(audit)
			k.on("2027-01-14 15:01")
			k.sends("done joel 14")
			k.on("2027-01-15 14:59")
			audit, _ = k.start(at("15"), k.tom)
			k.on("2027-01-15 15:00")
			k.now = k.now.Add(30 * time.Second)
			k.finish(audit)
			k.on("2027-01-15 15:01")
			k.sends("done joel 15")

			k.must(k.skip(at("16"), "Closed"))
			k.on("2027-01-16 15:01")
			k.sends()
			k.on("2027-01-17 16:01") // off for too long
			k.sends()
		})
	}
}

// The first time that an audit is finished is what counts. Nothing about it changes while it has to be approved, and
// not when it is sent back and finished again after its time.
func TestDoneCountsTheFirstFinish(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE users SET needs_approval = 1 WHERE id = ?`, k.tom)
	id := k.at(k.add(func(c *model.ScheduleChange) { warns(c); c.Warns = false }), "2027-01-12")
	k.on("2027-01-12 14:00")
	audit, _ := k.start(id, k.tom)
	k.on("2027-01-12 14:30")
	k.finish(audit)
	k.sends("done joel 12")
	row := func() string {
		plan, err := k.schedule.Of(t.Context(), k.company, audit)
		if err != nil || plan == nil {
			t.Fatal(plan, err)
		}
		return k.text(`SELECT state||' '||state_at FROM occurrences WHERE id = '`+id+`'`) + fmt.Sprintf(" %+v", *plan)
	}
	before := row()

	k.on("2027-01-12 17:00")
	decide := func(round int, in model.Decide) {
		t.Helper()
		if _, err := k.audits.Decide(t.Context(), k.owner(), audit, round, in); err != nil {
			t.Fatal(err)
		}
	}
	decide(1, model.Decide{Decision: model.DecisionSentBack, Comment: "Look again."})
	k.sends()
	again := model.Finish{Round: 1, Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: db.Time(k.now), Result: model.ResultPassed, Signature: model.Signature{Name: "Tom", SignedAt: db.Time(k.now)}}
	var questions string
	k.scan(`SELECT group_concat(question_id) FROM answers WHERE audit_id = '`+audit+`'`, &questions)
	for _, question := range strings.Split(questions, ",") {
		again.Answers[question] = 1
	}
	if _, err := k.audits.Finish(t.Context(), k.who(k.tom), audit, again); err != nil {
		t.Fatal(err)
	}
	k.on("2027-01-12 18:00")
	decide(2, model.Decide{Decision: model.DecisionApproved})
	k.sends()
	if got := row(); got != before {
		t.Errorf("the planned audit is %q, was %q", got, before)
	}
}

// When the audit that counted is taken away and the next one is done already, that is told, as nothing was before.
func TestDoneByTheNext(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.at(k.add(warns), "2027-01-12")
	k.on("2027-01-12 09:00")
	first, _ := k.start(id, k.tom)
	second, _ := k.start(id, k.amara)
	k.finish(second)
	k.sends()
	k.remove(first)
	k.sends("done joel 12")
}

func TestHandedOverMail(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.at(k.add(func(c *model.ScheduleChange) { c.Swaps, c.PeopleIDs = true, []string{k.amara, k.tom, k.priya} }), "2027-01-12")
	tom, priya := k.who(k.tom), k.who(k.priya)
	k.must(k.hand(tom, id, k.priya))
	// The same press twice.
	if _, err := k.schedule.Hand(t.Context(), tom, id, model.OccurrencePerson{PersonID: k.priya, Rev: 1}); err != nil {
		t.Error(err)
	}
	// She hands it on before her email went, and then takes it back.
	k.must(k.hand(priya, id, k.amara))
	if got := k.mails(); !slices.Equal(got, []string{"handed owner 12", "handed priya 12 dropped"}) {
		t.Errorf("%q", got)
	}
	k.must(k.hand(priya, id, k.priya))
	k.must(k.hand(k.owner(), id, k.joel))
	k.must(k.hand(k.owner(), id, ""))
	if got := k.mails(); !slices.Equal(got, []string{"handed joel 12"}) {
		t.Errorf("%q", got)
	}
}

// The app stops between the mark and the email: neither is there, and the next look does both.
func TestStoppedBetweenMarkAndMail(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.add(warns)
	k.on("2027-01-12 13:00")
	k.exec(`CREATE TRIGGER stop BEFORE INSERT ON jobs WHEN NEW.kind = 'schedule-mail' BEGIN SELECT RAISE(ABORT, 'stopped'); END`)
	var again jobs.Again
	if err := k.schedule.Watch(t.Context(), nil); err == nil || errors.As(err, &again) {
		t.Errorf("%v", err)
	}
	if n := k.text(`SELECT count(warned_at) + (SELECT count(*) FROM schedule_mails) FROM occurrences`); n != "0" {
		t.Errorf("%s marks and emails", n)
	}
	k.exec(`DROP TRIGGER stop`)
	k.sends("before owner 12", "before tom 12")
}
