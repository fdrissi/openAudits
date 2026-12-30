package schedule_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

// finish answers every question of an audit and finishes it.
func (k *kit) finish(id string) {
	k.t.Helper()
	var content model.Content
	if err := json.Unmarshal([]byte(k.text(`SELECT content FROM checklist_versions WHERE id = '`+k.version+`'`)), &content); err != nil {
		k.t.Fatal(err)
	}
	who := k.auditor(id)
	finish := model.Finish{Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: db.Time(k.now), Result: model.ResultPassed, Signature: model.Signature{Name: "Tom", SignedAt: db.Time(k.now)}}
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if _, err := k.audits.SaveAnswer(k.t.Context(), who, id, q.ID, model.AnswerChange{Value: q.Answers[0].ID, Rev: 1}); err != nil {
					k.t.Fatal(err)
				}
				finish.Answers[q.ID] = 1
			}
		}
	}
	for range 2 {
		if _, err := k.audits.Finish(k.t.Context(), who, id, finish); err != nil {
			k.t.Fatal(err)
		}
	}
}

func TestStartFinishAndRemove(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.on("2027-01-12 09:00")
	one := k.at(id, "2027-01-12")
	audit, plan := k.start(one, k.tom)
	if want := (model.AuditPlan{OccurrenceID: one, Title: "Food safety", Day: "2027-01-12", AlsoStarted: []string{}}); !reflect.DeepEqual(plan, want) {
		t.Errorf("%+v", plan)
	}
	// The phone did not get the answer and sends it again.
	again := k.begin(audit, k.tom, k.details(one, k.tom, k.now))
	if k.state(one) != "started" || !reflect.DeepEqual(again, plan) {
		t.Errorf("sent twice: %s, %+v", k.state(one), again)
	}
	if mine := k.mine(k.amara)[0]; mine.State != model.OccurrenceStarted || mine.AuditID != audit || mine.StartedBy != "Tom Lindqvist" {
		t.Errorf("Amara sees %+v", mine)
	}

	remove := func(want error) {
		t.Helper()
		if err := k.audits.Delete(t.Context(), k.who(k.tom), audit); !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	remove(nil)
	if k.state(one) != "planned" {
		t.Error("after it was removed it is", k.state(one))
	}
	second, _ := k.start(one, k.amara)
	remove(audits.ErrNotFound) // the first one again
	if k.state(one) != "started" {
		t.Error("removing it twice gave it back twice")
	}
	k.finish(second)
	if k.state(one) != "done" {
		t.Error("after it was finished it is", k.state(one))
	}
}

// Removing one that never arrived keeps it away and changes nothing.
func TestRemoveBeforeItArrives(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one := k.at(k.add(nil), "2027-01-12")
	k.on("2027-01-12 09:00")
	audit := testkit.NewID()
	if err := k.audits.Delete(t.Context(), k.who(k.tom), audit); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := k.audits.Save(t.Context(), k.who(k.tom), audit, k.details(one, k.tom, k.now)); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal(err)
	}
	if k.state(one) != "planned" {
		t.Error("it is", k.state(one))
	}
}

// What a removed audit gives back is what the schedule says now.
func TestRemoveAfterAChange(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.on("2027-01-12 09:00")
	var held []string
	for _, day := range []string{"2027-01-12", "2027-01-13"} {
		k.on(day + " 09:00")
		audit, _ := k.start(k.at(id, day), k.tom)
		held = append(held, audit)
	}
	k.on("2027-01-13 10:00")
	k.save(id, k.daily(func(c *model.ScheduleChange) { c.Rev, c.From, c.FinishBy = 2, "2027-01-13", "18:00" }))
	k.on("2027-01-13 16:00")
	for _, audit := range held {
		if err := k.audits.Delete(t.Context(), k.who(k.tom), audit); err != nil {
			t.Fatal(err)
		}
	}
	if got := k.text(`SELECT group_concat(state || ' ' || due_at, ', ' ORDER BY day) FROM occurrences WHERE day <= '2027-01-13' AND company_id <> 'other'`); got != "planned 2027-01-12T15:00:00.000Z, planned 2027-01-13T18:00:00.000Z" {
		t.Error(got)
	}
	audit, _ := k.start(k.at(id, "2027-01-13"), k.tom)
	if _, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-01-13", Rev: 3}); err != nil {
		t.Fatal(err)
	}
	if err := k.audits.Delete(t.Context(), k.who(k.tom), audit); err != nil {
		t.Fatal(err)
	}
	k.job()
	if got := k.days(id, "2027-12-31"); got != "12 planned" {
		t.Error("after it was stopped:", got)
	}
}

func TestTwoStartTheSame(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one := k.at(k.add(nil), "2027-01-12")
	k.on("2027-01-12 13:00")
	first, second := testkit.NewID(), testkit.NewID()
	// Tom started an hour before Amara, but his phone had no signal.
	k.begin(first, k.amara, k.details(one, k.amara, k.now.Add(-time.Hour)))
	plan := k.begin(second, k.tom, k.details(one, k.tom, k.now.Add(-2*time.Hour)))
	if plan.Apart != model.ApartTaken || plan.StartedBy != "Amara Osei" {
		t.Errorf("Tom learns %+v", plan)
	}
	if got := k.of(first); got.Apart != "" || !reflect.DeepEqual(got.AlsoStarted, []string{"Tom Lindqvist"}) {
		t.Errorf("Amara learns %+v", got)
	}
	if mine := k.mine(k.amara)[0]; mine.AuditID != first || !reflect.DeepEqual(mine.AlsoStarted, []string{"Tom Lindqvist"}) {
		t.Errorf("Amara has %+v", mine)
	}
	k.finish(second)
	if k.state(one) != "started" {
		t.Error("the audit that does not count marked it", k.state(one))
	}
	k.finish(first)
	if k.state(one) != "done" {
		t.Error("it is", k.state(one))
	}
}

// Whoever started next has it, when the one that came first is removed.
func TestRemovedForTheNext(t *testing.T) {
	t.Parallel()
	for _, finished := range []bool{false, true} {
		k := newKit(t)
		one := k.at(k.add(nil), "2027-01-12")
		k.on("2027-01-12 09:00")
		first, _ := k.start(one, k.amara)
		second, plan := k.start(one, k.tom)
		if plan.Apart != model.ApartTaken {
			t.Fatalf("Tom learns %+v", plan)
		}
		want := "started"
		if finished {
			k.finish(second)
			want = "done"
		}
		k.remove(first)
		if got := k.state(one); got != want {
			t.Errorf("finished %v: it is %s", finished, got)
		}
		if got := k.of(second); !reflect.DeepEqual(got, model.AuditPlan{OccurrenceID: one, Title: "Food safety", Day: "2027-01-12", AlsoStarted: []string{}}) {
			t.Errorf("finished %v: Tom learns %+v", finished, got)
		}
		if mine := k.mine(k.amara)[0]; mine.State != model.OccurrenceState(want) || mine.AuditID != second || mine.StartedBy != "Tom Lindqvist" || len(mine.AlsoStarted) > 0 {
			t.Errorf("finished %v: Amara has %+v", finished, mine)
		}
		if !finished {
			k.finish(second)
			if got := k.state(one); got != "done" {
				t.Error("after it was finished it is", got)
			}
		}
	}
}

func TestRemovedForTheNextOfThree(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one := k.at(k.add(func(c *model.ScheduleChange) { c.PeopleIDs = append(c.PeopleIDs, k.priya) }), "2027-01-12")
	k.on("2027-01-12 13:00")
	begin := func(person string, ago time.Duration) string {
		id := testkit.NewID()
		k.begin(id, person, k.details(one, person, k.now.Add(-ago)))
		return id
	}
	// Priya started before Tom, and arrives after him.
	first, tom, priya := begin(k.amara, time.Minute), begin(k.tom, time.Hour), begin(k.priya, 2*time.Hour)

	k.remove(first)
	if got := k.of(priya); got.Apart != "" || !reflect.DeepEqual(got.AlsoStarted, []string{"Tom Lindqvist"}) {
		t.Errorf("Priya learns %+v", got)
	}
	if got := k.of(tom); got.Apart != model.ApartTaken || got.StartedBy != k.name(k.priya) {
		t.Errorf("Tom learns %+v", got)
	}
	k.remove(priya)
	if got := k.of(tom); got.Apart != "" || k.state(one) != "started" {
		t.Errorf("Tom learns %+v of one that is %s", got, k.state(one))
	}
	k.remove(tom)
	if got := k.state(one); got != "planned" {
		t.Error("with nobody left it is", got)
	}
}

// One that is apart for another reason never takes it over, and one that is apart can go without a trace.
func TestRemovedWithNoNext(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one := k.at(k.add(nil), "2027-01-12")
	k.on("2027-01-12 09:00")
	first, _ := k.start(one, k.amara)
	second, _ := k.start(one, k.tom)
	other, _ := k.start(one, k.joel)
	if got := k.of(other); got.Apart != model.ApartNotYours {
		t.Fatalf("Joel learns %+v", got)
	}
	k.remove(second)
	if mine := k.mine(k.amara)[0]; mine.AuditID != first {
		t.Errorf("after the second was removed: %+v", mine)
	}
	k.remove(first)
	if got := k.state(one); got != "planned" {
		t.Error("it is", got)
	}
}

// One that was started too early, or after the lock, does not count because somebody else's is removed.
func TestRemovedForOneOutsideItsTime(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		locks bool
		at    string
		want  model.Apart
	}{
		{"too early", true, "2027-01-12 07:59", model.ApartEarly},
		{"after the lock", true, "2027-01-12 15:01", model.ApartLate},
		{"late without a lock", false, "2027-01-12 15:01", ""},
	} {
		k := newKit(t)
		one := k.at(k.add(func(s *model.ScheduleChange) { s.Locks = c.locks }), "2027-01-12")
		k.on("2027-01-12 09:00")
		first, _ := k.start(one, k.amara)
		k.on(c.at)
		outside := k.now
		k.on("2027-01-12 18:00")
		tom := testkit.NewID()
		if plan := k.begin(tom, k.tom, k.details(one, k.tom, outside)); plan.Apart != model.ApartTaken {
			t.Fatalf("%s: it is apart as %q", c.name, plan.Apart)
		}
		k.remove(first)
		if got := k.of(tom); got.Apart != c.want {
			t.Errorf("%s: Tom learns %q, want %q", c.name, got.Apart, c.want)
		}
		if want := map[bool]string{true: "started", false: "planned"}[c.want == ""]; k.state(one) != want {
			t.Errorf("%s: it is %s, want %s", c.name, k.state(one), want)
		}
	}
}

// The next one that was started in its time has it, and not the one before it that was too early.
func TestRemovedPastOneOutsideItsTime(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one := k.at(k.add(func(s *model.ScheduleChange) { s.PeopleIDs = append(s.PeopleIDs, k.priya) }), "2027-01-12")
	k.on("2027-01-12 07:00")
	soon := k.now
	k.on("2027-01-12 09:00")
	first, _ := k.start(one, k.amara)
	tom, priya := testkit.NewID(), testkit.NewID()
	k.begin(tom, k.tom, k.details(one, k.tom, soon))
	k.begin(priya, k.priya, k.details(one, k.priya, k.now))
	k.remove(first)
	if got, next := k.of(tom), k.of(priya); got.Apart != model.ApartEarly || next.Apart != "" || k.state(one) != "started" {
		t.Errorf("Tom learns %q and Priya %q, of one that is %s", got.Apart, next.Apart, k.state(one))
	}
}

func TestStartedOutsideItsTime(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		locks      bool
		early      int
		started    string
		arrives    string
		phoneAhead time.Duration
		want       model.Apart
		off        int
	}{
		{"in time", true, 0, "2027-01-12 08:00", "2027-01-12 08:00", 0, "", 0},
		{"in time, sent hours after the end", true, 0, "2027-01-12 14:59", "2027-01-12 20:00", 0, "", 0},
		{"at the last moment", true, 0, "2027-01-12 15:00", "2027-01-12 15:00", 0, "", 0},
		{"after the end, with a lock", true, 0, "2027-01-12 15:01", "2027-01-12 15:01", 0, model.ApartLate, 0},
		{"after the end, without a lock", false, 0, "2027-01-13 09:00", "2027-01-13 09:00", 0, "", 0},
		{"a minute too early", false, 0, "2027-01-12 07:59", "2027-01-12 07:59", 0, model.ApartEarly, 0},
		{"early, as it may be", false, 26, "2027-01-11 06:30", "2027-01-11 07:00", 0, "", 0},
		{"earlier than it may be", false, 26, "2027-01-11 05:59", "2027-01-11 07:00", 0, model.ApartEarly, 0},
		// The phone decides by its own clock, and so does the server, or a person would lose what the phone let them start.
		{"after the end on a clock that is behind", true, 0, "2027-01-12 14:30", "2027-01-12 17:30", -3 * time.Hour, "", -180},
		{"in time on a clock that is ahead", true, 0, "2027-01-12 17:00", "2027-01-12 14:00", 3 * time.Hour, model.ApartLate, 180},
		{"on a clock that is a few minutes off", true, 0, "2027-01-12 14:59", "2027-01-12 15:05", -6 * time.Minute, "", 0},
		{"on a clock that is two days ahead", false, 0, "2027-01-14 09:00", "2027-01-12 09:00", 48 * time.Hour, "", 2880},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t)
			one := k.at(k.add(func(s *model.ScheduleChange) {
				s.Locks, s.Early, s.EarlyDays, s.EarlyHours = c.locks, c.early > 0, c.early/24, c.early%24
			}), "2027-01-12")
			k.on(c.started)
			started := k.now
			k.on(c.arrives)
			d := k.details(one, k.tom, started)
			d.SentAt = db.Time(k.now.Add(c.phoneAhead))
			audit := testkit.NewID()
			plan := k.begin(audit, k.tom, d)
			if plan.Apart != c.want || plan.ClockOff != c.off {
				t.Errorf("apart %q and %d minutes off, want %q and %d", plan.Apart, plan.ClockOff, c.want, c.off)
			}
			if want := map[bool]string{true: "started", false: "planned"}[c.want == ""]; k.state(one) != want {
				t.Errorf("it is %s, want %s", k.state(one), want)
			}
			if k.text(`SELECT count(*) FROM audits WHERE id = '`+audit+`'`) != "1" {
				t.Error("the audit was not kept")
			}
		})
	}
}

func TestStartSomethingElse(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.on("2027-01-12 09:00")
	one, next := k.at(id, "2027-01-12"), k.at(id, "2027-01-13")
	apart := func(name string, person string, set func(*model.AuditDetails), want model.Apart) {
		t.Helper()
		d := k.details(one, person, k.now)
		if set != nil {
			set(&d)
		}
		if got := k.begin(testkit.NewID(), person, d).Apart; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	tom := k.tom
	apart("nobody of the schedule", k.joel, nil, model.ApartNotYours)
	apart("another site", tom, func(d *model.AuditDetails) { d.SiteID = k.kiosk }, model.ApartGone)
	apart("one that never was", tom, func(d *model.AuditDetails) { d.OccurrenceID = testkit.NewID() }, model.ApartGone)
	k.exec(`UPDATE occurrences SET state = 'skipped' WHERE id = ?`, next)
	apart("one that is skipped", tom, func(d *model.AuditDetails) { d.OccurrenceID, d.StartedAt = next, "2027-01-13T09:00:00.000Z" }, model.ApartSkipped)

	// The schedule is stopped at 10 o'clock. Whoever started before that without a signal still did it, and who comes after did not.
	k.on("2027-01-12 10:00")
	if _, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-01-12", Rev: 2}); err != nil {
		t.Fatal(err)
	}
	if k.state(one) != "dropped" || len(k.mine(k.tom)) != 0 {
		t.Fatalf("it is %s and Tom has %v", k.state(one), k.mine(k.tom))
	}
	k.on("2027-01-12 11:00")
	apart("after it was taken away", tom, nil, model.ApartGone)
	apart("before it was taken away", tom, func(d *model.AuditDetails) { d.StartedAt = "2027-01-12T09:30:00.000Z" }, "")
	k.job()
	if k.state(one) != "started" {
		t.Error("the job took it away again:", k.state(one))
	}
	// The owner can start one that is for others.
	k.on("2027-01-13 09:00")
	other := k.at(k.add(func(c *model.ScheduleChange) { c.PeopleIDs, c.Rule.Start = []string{k.priya}, "2027-01-13" }), "2027-01-13")
	apart("the owner", k.amara, func(d *model.AuditDetails) { d.OccurrenceID = other }, "")
	if n := k.text(`SELECT count(*) FROM pragma_foreign_key_check`); n != "0" {
		t.Error("a reference to nothing")
	}
}

// The phone has a week back and two ahead, each person their own.
func TestMine(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.add(nil)
	k.add(func(c *model.ScheduleChange) { c.PeopleIDs, c.Title = []string{k.priya}, "For Priya" })
	k.on("2027-01-25 09:00")
	k.job()
	mine := k.mine(k.tom)
	if len(mine) != 7+1+14 || mine[0].Day != "2027-01-18" || mine[len(mine)-1].Day != "2027-02-08" {
		t.Errorf("%d from %s to %s", len(mine), mine[0].Day, mine[len(mine)-1].Day)
	}
	want := mine[7]
	if want.Title != "Food safety" || want.Day != "2027-01-25" || want.StartTime != "08:00" || want.FinishBy != "15:00" || want.OpensAt != "2027-01-25T08:00:00.000Z" || want.DueAt != "2027-01-25T15:00:00.000Z" ||
		want.SiteName != "Mill Road" || want.ChecklistID != k.list || want.State != model.OccurrencePlanned {
		t.Errorf("%+v", want)
	}
	if n := len(k.mine(k.joel)); n != 0 {
		t.Errorf("Joel has %d", n)
	}
	audit, _ := k.start(want.ID, k.tom)
	k.finish(audit)
	k.on("2027-01-28 09:00")
	for _, one := range k.mine(k.tom) {
		if one.Day == "2027-01-25" {
			t.Error("one that was done days ago is still there")
		}
	}
}

// What was planned stays done, on time or late as it was, also when its audit goes to the archive or is deleted.
func TestArchivedAndDeleted(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.on("2027-01-12 09:00")
	onTime, late := k.at(id, "2027-01-12"), k.at(id, "2027-01-13")
	first, _ := k.start(onTime, k.tom)
	k.finish(first)
	k.on("2027-01-13 09:00")
	second, _ := k.start(late, k.tom)
	k.on("2027-01-14 09:00")
	k.finish(second)
	person := func() string { return k.week(all, schedule.Asked{}).Sites[0].Entries[0].AuditID }
	days := func() string {
		entries := []string{}
		for _, e := range k.week(all, schedule.Asked{State: model.WeekStateDone}).Sites[0].Entries {
			entries = append(entries, fmt.Sprintf("%s %s late %v %v", e.Day[8:], e.State, e.Late, e.Who))
		}
		return strings.Join(entries, ", ")
	}
	const was = "12 done late false [Tom Lindqvist], 13 done late true [Tom Lindqvist]"
	if days() != was || person() != first {
		t.Fatalf("%s, to %q", days(), person())
	}
	in := model.ArchiveAudits{IDs: []string{first, second}, Archived: true}
	if got, err := k.audits.Archive(t.Context(), k.owner(), in); err != nil || len(got.Done) != 2 {
		t.Fatal(got, err)
	}
	if days() != was || person() != "" || k.open(k.owner(), onTime).AuditID != "" {
		t.Errorf("archived: %s, to %q", days(), person())
	}
	name := k.text(`SELECT name FROM checklists WHERE id = '` + k.list + `'`)
	for _, id := range in.IDs {
		if err := k.audits.DeleteForGood(t.Context(), k.owner(), id, model.DeleteAudit{ChecklistName: name}); err != nil {
			t.Fatal(err)
		}
	}
	if want := "12 done late false [], 13 done late true []"; days() != want {
		t.Errorf("deleted: %s, want %s", days(), want)
	}
	for id, want := range map[string]bool{onTime: false, late: true} {
		if got := k.open(k.owner(), id); got.State != model.OccurrenceDone || got.Late != want || got.AuditID != "" {
			t.Errorf("%+v", got)
		}
	}
	// It is not planned again, and nobody can start it again.
	k.job()
	if k.state(onTime) != "done" || slices.ContainsFunc(k.mine(k.tom), func(o model.Occurrence) bool { return o.ID == onTime && o.State != model.OccurrenceDone }) {
		t.Errorf("it is %s", k.state(onTime))
	}
}
