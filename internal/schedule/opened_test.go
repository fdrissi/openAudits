package schedule_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

func (k *kit) open(who access.Person, id string) model.OccurrenceView {
	k.t.Helper()
	v, err := k.schedule.Open(k.t.Context(), who, id)
	if err != nil {
		k.t.Fatal(err)
	}
	return v
}

// owner is Amara as the one who set the schedule up, and other people have only their own.
func (k *kit) owner() access.Person { return k.who(k.amara) }

// hand gives one to a person, from the state it is in now, and says what went wrong.
func (k *kit) hand(who access.Person, id, person string) error {
	k.t.Helper()
	var rev int
	k.scan(`SELECT rev FROM occurrences WHERE id = '`+id+`'`, &rev)
	_, err := k.schedule.Hand(k.t.Context(), who, id, model.OccurrencePerson{PersonID: person, Rev: rev + 1})
	return err
}

// skip skips one for a reason, or takes that back without a reason.
func (k *kit) skip(id, reason string) error {
	k.t.Helper()
	var rev int
	k.scan(`SELECT rev FROM occurrences WHERE id = '`+id+`'`, &rev)
	_, err := k.schedule.Skip(k.t.Context(), k.owner(), id, model.OccurrenceSkip{Skipped: reason != "", Reason: reason, Rev: rev + 1})
	return err
}

func (k *kit) must(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) is(err, want error) {
	k.t.Helper()
	if !errors.Is(err, want) {
		k.t.Errorf("%v, want %v", err, want)
	}
}

func (k *kit) refused(err error, field string) {
	k.t.Helper()
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) || refusal.Fields[field] == "" {
		k.t.Errorf("%v, want field %s refused", err, field)
	}
}

func (k *kit) may(who access.Person, id, want string) {
	k.t.Helper()
	var may []string
	for _, one := range k.open(who, id).May {
		may = append(may, string(one))
	}
	if got := strings.Join(may, " "); got != want {
		k.t.Errorf("may %q, want %q", got, want)
	}
}

// has says whether one is among the planned audits on the phone of a person.
func (k *kit) has(person, id string) bool {
	k.t.Helper()
	return slices.ContainsFunc(k.mine(person), func(o model.Occurrence) bool { return o.ID == id })
}

func TestHandOver(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.at(k.add(func(c *model.ScheduleChange) { c.Swaps, c.PeopleIDs = true, []string{k.amara, k.tom, k.priya} }), "2027-01-12")
	tom, priya, joel := k.who(k.tom), k.who(k.priya), k.who(k.joel)
	k.may(tom, id, "hand")
	k.may(k.owner(), id, "cover skip")
	if _, err := k.schedule.Open(t.Context(), joel, id); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("Joel opens it: %v", err)
	}
	k.is(k.hand(joel, id, k.joel), audits.ErrNotFound)
	k.refused(k.hand(tom, id, k.joel), "personId") // not of the schedule
	k.refused(k.hand(tom, id, k.other.Person), "personId")

	k.must(k.hand(tom, id, k.priya))
	if k.has(k.tom, id) || k.has(k.amara, id) || !k.has(k.priya, id) {
		t.Error("it is on the wrong phones")
	}
	k.is(k.hand(tom, id, ""), schedule.ErrNotAllowed)
	v := k.open(tom, id)
	if v.AssignedTo == nil || v.AssignedTo.Name != k.name(k.priya) || v.AssignedBy != k.name(k.tom) || v.Rev != 1 {
		t.Errorf("%+v", v)
	}
	k.may(tom, id, "take_back")
	k.may(access.Person{CompanyID: k.company, ID: k.amara, Access: tom.Access}, id, "") // can see who has it
	k.may(k.owner(), id, "cover free skip")
	if week := k.week(tom, schedule.Asked{}); !slices.Equal(week.Sites[0].Entries[0].Who, []string{k.name(k.priya)}) {
		t.Errorf("his week says %+v", week.Sites[0].Entries[0])
	}

	// Started without a signal by the one who gave it away.
	k.on("2027-01-12 09:00")
	if _, plan := k.start(id, k.tom); plan.Apart != model.ApartNotYours || plan.AssignedTo != k.name(k.priya) {
		t.Errorf("%+v", plan)
	}
	// Back again, and on to somebody else.
	k.must(k.hand(tom, id, k.tom))
	k.must(k.hand(tom, id, k.amara))
	if !k.has(k.amara, id) || k.has(k.tom, id) {
		t.Error("it did not go on to Amara")
	}
	k.must(k.hand(tom, id, k.tom))
	k.must(k.hand(tom, id, k.priya))
	k.must(k.hand(priya, id, k.amara))
	k.is(k.hand(tom, id, k.tom), schedule.ErrNotAllowed) // it was Priya who gave it to Amara
	k.must(k.hand(k.owner(), id, ""))
	k.may(tom, id, "start hand")
	if !k.has(k.tom, id) || !k.has(k.priya, id) {
		t.Error("it is not back with all")
	}

	// The report is of who did it.
	k.must(k.hand(tom, id, k.priya))
	audit, plan := k.start(id, k.priya)
	if plan.Apart != "" || k.state(id) != "started" {
		t.Errorf("%+v, %s", plan, k.state(id))
	}
	if v := k.open(tom, id); v.StartedBy != k.name(k.priya) || len(v.May) != 0 {
		t.Errorf("%+v", v)
	}
	k.is(k.hand(k.owner(), id, k.tom), schedule.ErrMoved)
	k.is(k.skip(id, "Closed"), schedule.ErrMoved)
	// Somebody who no longer has it does not take over when hers goes away, and it stays hers.
	k.start(id, k.tom)
	k.remove(audit)
	if k.state(id) != "planned" || !k.has(k.priya, id) || k.has(k.tom, id) {
		t.Errorf("%s after hers was removed", k.state(id))
	}
}

// Without the switch only who sets up can give one to somebody, and to anybody of the company.
func TestCover(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.at(k.add(nil), "2027-01-12")
	tom, joel := k.who(k.tom), k.who(k.joel)
	k.may(tom, id, "")
	k.is(k.hand(tom, id, k.amara), schedule.ErrNotAllowed)
	k.is(k.hand(tom, id, k.tom), schedule.ErrNotAllowed)
	k.refused(k.hand(k.owner(), id, k.other.Person), "personId")
	k.refused(k.hand(k.owner(), id, "nobody"), "personId")
	k.exec(`UPDATE users SET disabled_at = '2027-01-01T00:00:00.000Z' WHERE id = ?`, k.priya)
	k.refused(k.hand(k.owner(), id, k.priya), "personId")
	k.must(k.hand(k.owner(), id, k.joel))
	if !k.has(k.joel, id) || k.has(k.tom, id) || k.has(k.amara, id) || len(k.mine(k.joel)) != 1 {
		t.Error("it is on the wrong phones")
	}
	k.on("2027-01-12 09:00")
	k.may(joel, id, "start")
	if _, plan := k.start(id, k.joel); plan.Apart != "" {
		t.Errorf("%+v", plan)
	}
	// The day after has nothing of it.
	k.shows(k.owner(), schedule.Asked{PersonID: k.joel}, "Mill Road: 12 started "+k.name(k.joel)+" 1")
}

// Two people change the same one from the same state. The second learns that, and the same change twice is one.
func TestTwoChangeTheSame(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.at(k.add(func(c *model.ScheduleChange) { c.Swaps = true }), "2027-01-12")
	ctx, wait := t.Context(), sync.WaitGroup{}
	got := make([]error, 2)
	for i, person := range []string{k.joel, k.priya} {
		wait.Go(func() {
			for range 2 {
				_, got[i] = k.schedule.Hand(ctx, k.owner(), id, model.OccurrencePerson{PersonID: person, Rev: 1})
			}
		})
	}
	wait.Wait()
	if (got[0] == nil) == (got[1] == nil) || !errors.Is(errors.Join(got...), schedule.ErrMoved) {
		t.Errorf("%v", got)
	}
	_, err := k.schedule.Skip(ctx, k.owner(), id, model.OccurrenceSkip{Skipped: true, Reason: "Closed", Rev: 1})
	k.is(err, schedule.ErrMoved)
	for range 2 {
		v, err := k.schedule.Skip(ctx, k.owner(), id, model.OccurrenceSkip{Skipped: true, Reason: " Closed ", Rev: 2})
		if err != nil || v.State != model.OccurrenceSkipped || v.Rev != 2 || v.Reason != "Closed" || v.SkippedBy != k.name(k.amara) {
			t.Errorf("%+v, %v", v, err)
		}
	}
	_, err = k.schedule.Hand(ctx, k.owner(), id, model.OccurrencePerson{PersonID: k.tom, Rev: 2})
	k.is(err, schedule.ErrMoved)
}

func TestSkipAndUndo(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	schedules := k.add(func(c *model.ScheduleChange) { c.Locks = true })
	id := k.at(schedules, "2027-01-12")
	k.refused(k.skip(id, " "), "reason")
	k.refused(k.skip(id, strings.Repeat("x", 501)), "reason")
	if _, err := k.schedule.Skip(t.Context(), k.who(k.tom), id, model.OccurrenceSkip{Skipped: true, Reason: "No", Rev: 1}); !errors.Is(err, schedule.ErrNotAllowed) {
		t.Errorf("Tom skips it: %v", err)
	}
	k.must(k.skip(id, "Closed for repairs"))
	k.job()
	if k.state(id) != "skipped" || k.has(k.tom, id) {
		t.Error("the job brought it back")
	}
	// Somebody started it without a signal meanwhile.
	k.on("2027-01-12 09:00")
	if _, plan := k.start(id, k.tom); plan.Apart != model.ApartSkipped || plan.Reason != "Closed for repairs" {
		t.Errorf("%+v", plan)
	}
	k.may(k.owner(), id, "undo")
	k.may(k.who(k.tom), id, "")
	k.must(k.skip(id, ""))
	if v := k.open(k.owner(), id); v.State != model.OccurrencePlanned || v.Reason != "" || v.SkippedBy != "" {
		t.Errorf("%+v", v)
	}

	// After the time that locks it, on the same day, it can still come back, and is missed then.
	k.must(k.skip(id, "Closed"))
	k.on("2027-01-12 16:00")
	k.must(k.skip(id, ""))
	k.may(k.owner(), id, "")
	k.is(k.skip(id, "Closed"), schedule.ErrOver)
	k.is(k.hand(k.owner(), id, k.joel), schedule.ErrOver)
	k.shows(k.owner(), schedule.Asked{State: model.WeekStateLate}, "Mill Road: 12 planned late "+k.name(k.amara)+"/"+k.name(k.tom)+" 2")

	next := k.at(schedules, "2027-01-13")
	k.must(k.skip(next, "Closed"))
	k.on("2027-01-13 23:59")
	k.may(k.owner(), next, "undo")
	k.on("2027-01-14 00:00")
	k.may(k.owner(), next, "")
	k.is(k.skip(next, ""), schedule.ErrNotAllowed)
}

// What was given to somebody stays when the schedule changes or stops, and a day that is not in it any more cannot come back.
func TestChangeAfterHandingOver(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	given, back, skipped, moved := k.at(id, "2027-01-13"), k.at(id, "2027-01-14"), k.at(id, "2027-01-15"), k.at(id, "2027-01-16")
	for _, one := range []string{given, back, moved} {
		k.must(k.hand(k.owner(), one, k.joel))
	}
	k.must(k.skip(skipped, "Closed"))
	k.must(k.skip(moved, "Closed"))
	change := k.daily(func(c *model.ScheduleChange) {
		c.Rev, c.From, c.SiteIDs, c.FinishBy, c.Title = 2, "2027-01-12", []string{k.harbour}, "17:00", "Other"
	})
	look, err := k.schedule.Look(t.Context(), k.owner(), id, change)
	if err != nil || len(look.Kept) != 4 || look.Kept[0].Day != "2027-01-13" || look.Kept[0].AssignedTo != k.name(k.joel) || look.Kept[2].AssignedTo != "" {
		t.Errorf("%+v, %v", look.Kept, err)
	}
	k.save(id, change)
	k.job()
	for _, one := range []string{given, back} {
		if v := k.open(k.owner(), one); v.State != model.OccurrencePlanned || v.FinishBy != "15:00" || v.AssignedTo == nil {
			t.Errorf("%+v", v)
		}
	}
	k.is(k.hand(k.owner(), back, ""), schedule.ErrGone)
	k.is(k.skip(skipped, ""), schedule.ErrGone)
	if v := k.open(k.owner(), skipped); v.State != model.OccurrenceSkipped || v.Rev != 1 {
		t.Errorf("%+v", v)
	}
	k.must(k.skip(moved, "")) // it was Joel's, and still is
	if !k.has(k.joel, moved) {
		t.Error("the one that was skipped is not with Joel again")
	}

	// The time of the site is put right, also for these, and the end of the schedule leaves them.
	k.exec(`UPDATE sites SET time_zone = 'Europe/Berlin' WHERE id = ?`, k.mill)
	k.job()
	if v := k.open(k.owner(), given); v.DueAt != "2027-01-13T14:00:00.000Z" {
		t.Errorf("due at %s", v.DueAt)
	}
	if _, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-01-12", Rev: 3}); err != nil {
		t.Fatal(err)
	}
	k.job()
	if got := k.days(id, "2027-01-31"); got != "13 planned, 14 planned, 15 skipped, 16 planned" {
		t.Error(got)
	}
	// Started, taken away again, and still Joel's.
	k.on("2027-01-13 09:00")
	audit, _ := k.start(given, k.joel)
	k.remove(audit)
	if k.state(given) != "planned" || !k.has(k.joel, given) {
		t.Error("it is not Joel's any more")
	}
	// Archived: it can be skipped, but not given away or started.
	k.exec(`UPDATE sites SET archived_at = '2027-01-12T00:00:00.000Z' WHERE id = ?`, k.mill)
	k.may(k.owner(), given, "free skip")
	k.is(k.hand(k.owner(), given, k.tom), schedule.ErrArchived)
}

// A change of the schedule while somebody gives one of its audits away.
func TestHandWhileThePlanChanges(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	one := k.at(id, "2027-01-20")
	var wait sync.WaitGroup
	wait.Go(func() {
		for rev := range 8 {
			_, err := k.schedule.Save(t.Context(), k.who(k.amara), id, k.daily(func(c *model.ScheduleChange) {
				c.Rev, c.From, c.FinishBy = rev+2, "2027-01-12", time.Date(2027, 1, 1, 15, rev+1, 0, 0, time.UTC).Format("15:04")
			}))
			if err != nil {
				t.Error(err)
			}
		}
	})
	if err := k.hand(k.owner(), one, k.joel); err != nil {
		t.Error(err)
	}
	was := k.open(k.owner(), one).FinishBy
	wait.Wait()
	k.job()
	if v := k.open(k.owner(), one); v.FinishBy != was || v.AssignedTo == nil || v.DueAt != "2027-01-20T"+was+":00.000Z" {
		t.Errorf("%+v, was by %s", v, was)
	}
}

func TestOpenInAnotherCompany(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	for _, id := range []string{k.other.Occurrence, testkit.NewID(), "x"} {
		if _, err := k.schedule.Open(t.Context(), k.owner(), id); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
		_, err := k.schedule.Skip(t.Context(), k.owner(), id, model.OccurrenceSkip{Skipped: true, Reason: "No", Rev: 1})
		k.is(err, audits.ErrNotFound)
		_, err = k.schedule.Hand(t.Context(), k.owner(), id, model.OccurrencePerson{PersonID: k.tom, Rev: 1})
		k.is(err, audits.ErrNotFound)
	}
}

// Somebody who cannot do audits any more has nothing of the plan left, and it is there for the others.
func TestGiveBack(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	every := k.add(nil)
	past, first, second := k.at(every, "2027-01-12"), k.at(every, "2027-01-13"), k.at(every, "2027-01-14")
	alone := k.add(func(c *model.ScheduleChange) {
		c.Title, c.PeopleIDs, c.FinishBy, c.Rule.Ends, c.Rule.Times = "Alone", []string{k.tom}, "12:00", model.EndsCount, 3
	})
	for _, id := range []string{past, first} {
		k.must(k.hand(k.owner(), id, k.joel))
	}
	k.must(k.hand(k.owner(), second, k.tom))
	k.on("2027-01-13 07:00") // the first is over
	k.exec(`UPDATE schedule_versions SET locks = 1`)
	only := func(want int) {
		t.Helper()
		got, err := schedule.OnlyFor(t.Context(), k.db.Read, k.owner(), k.tom, k.now)
		if err != nil || got != want {
			t.Errorf("%d are for Tom alone (%v), want %d", got, err, want)
		}
	}
	back := func() {
		t.Helper()
		k.must(k.db.Tx(t.Context(), func(tx *sql.Tx) error { return k.schedule.GiveBack(t.Context(), tx, k.company) }))
	}
	only(2)
	has := func(id string) string {
		t.Helper()
		return k.text(`SELECT coalesce((SELECT first_name FROM users WHERE id = assigned_to), 'all') || ' ' || rev || ' ' || state FROM occurrences WHERE id = '` + id + `'`)
	}
	k.exec(`UPDATE users SET uses_app = 0 WHERE id = ?`, k.joel)
	back()
	back()
	if got := has(past) + ", " + has(first) + ", " + has(second); got != "Joel 1 planned, all 2 planned, Tom 1 planned" {
		t.Error(got)
	}
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.tom)
	back()
	if got := has(second); got != "all 2 planned" || !k.has(k.amara, second) {
		t.Error(got)
	}
	k.exec(`UPDATE users SET disabled_at = NULL WHERE id = ?`, k.tom)
	only(2)
	k.save(alone, k.daily(func(c *model.ScheduleChange) {
		c.Title, c.PeopleIDs, c.FinishBy, c.Rev, c.From = "Alone", []string{k.tom, k.priya}, "12:00", 2, "2027-01-14"
	}))
	only(1)
}
