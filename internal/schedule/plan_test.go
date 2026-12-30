package schedule_test

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

func TestPlansSixtyDays(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(func(c *model.ScheduleChange) { c.SiteIDs = []string{k.mill, k.kiosk} })
	if n := k.count(id); n != 2*60 {
		t.Errorf("%d planned audits, want 60 days at 2 sites", n)
	}
	if got := k.text(`SELECT min(day) || ' ' || max(day) || ' ' || min(opens_at) || ' ' || min(due_at) FROM occurrences WHERE company_id <> 'other'`); got != "2027-01-12 2027-03-12 2027-01-12T08:00:00.000Z 2027-01-12T15:00:00.000Z" {
		t.Error(got)
	}
	ids := k.text(`SELECT group_concat(id, ',' ORDER BY id) FROM occurrences`)
	k.job()
	if again := k.text(`SELECT group_concat(id, ',' ORDER BY id) FROM occurrences`); again != ids {
		t.Error("the job made or changed something without a reason")
	}
	k.now = k.now.AddDate(0, 0, 1)
	k.job()
	if n := k.count(id); n != 2*61 {
		t.Errorf("%d planned audits a day later, want one day more", n)
	}
}

func TestJobAtTheSameTime(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.now = k.now.AddDate(0, 0, 20)
	var both sync.WaitGroup
	for range 4 {
		both.Go(k.job)
	}
	both.Wait()
	if n := k.count(id); n != 80 {
		t.Errorf("%d planned audits, want one for each of 80 days", n)
	}
}

// The days that passed while the app was off are planned already, so that they show as missed, and nothing is missing after them.
func TestAppWasOff(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(nil)
	k.now = k.now.AddDate(0, 0, 3)
	k.job()
	if got := k.text(`SELECT min(day) || ' ' || max(day) || ' ' || count(DISTINCT day) || ' ' || count(*) FROM occurrences WHERE schedule_id = '` + id + `'`); got != "2027-01-12 2027-03-15 63 63" {
		t.Error(got)
	}
	// After more than 60 days it goes on with today, and does not make up audits that nobody could do.
	k.on("2027-05-01 07:00")
	k.job()
	if got := k.text(`SELECT count(*) || ' ' || min(day) || ' ' || max(day) FROM occurrences WHERE day > '2027-03-15'`); got != "61 2027-05-01 2027-06-30" {
		t.Error(got)
	}
}

// A site in the far east begins its day first, and one in the far west ends it last.
func TestTimeZones(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Kiritimati' WHERE id = ?`, k.mill)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Pago_Pago' WHERE id = ?`, k.kiosk)
	k.on("2027-01-11 10:30") // the 12th at Mill Road, and the 10th at the kiosk
	early := k.daily(func(c *model.ScheduleChange) { c.Rule.Start = "2027-01-11" })
	var refusal *audits.Refusal
	if _, err := k.schedule.Save(t.Context(), k.who(k.amara), testkit.NewID(), early); !errors.As(err, &refusal) || refusal.Fields["start"] == "" {
		t.Errorf("a start of yesterday at the site: %v", err)
	}
	id := k.add(func(c *model.ScheduleChange) { c.SiteIDs, c.Rule.Start = []string{k.mill, k.kiosk}, "2027-01-10" })
	first := `SELECT min(day) || ' ' || min(due_at) FROM occurrences WHERE site_id = '`
	if got := k.text(first + k.mill + `'`); got != "2027-01-12 2027-01-12T01:00:00.000Z" {
		t.Error("in the east:", got)
	}
	if got := k.text(first + k.kiosk + `'`); got != "2027-01-11 2027-01-12T02:00:00.000Z" { // it was too late for the 10th
		t.Error("in the west:", got)
	}

	// The site turns out to be in Paris: what is to come moves, over the change of the clocks too, and what is done stays.
	k.on("2027-01-12 00:30")
	done, _ := k.start(k.text(`SELECT id FROM occurrences WHERE day = '2027-01-12' AND site_id = '`+k.mill+`'`), k.amara)
	k.exec(`UPDATE sites SET time_zone = 'Europe/Paris' WHERE id = ?`, k.mill)
	k.on("2027-02-10 07:00")
	k.job()
	for day, due := range map[string]string{"2027-02-11": "2027-02-11T14:00:00.000Z", "2027-03-27": "2027-03-27T14:00:00.000Z", "2027-03-28": "2027-03-28T13:00:00.000Z"} {
		if got := k.text(`SELECT due_at FROM occurrences WHERE site_id = '` + k.mill + `' AND day = '` + day + `'`); got != due {
			t.Errorf("%s is due at %s, want %s", day, got, due)
		}
	}
	if got := k.text(`SELECT due_at FROM occurrences WHERE audit_id = '` + done + `'`); got != "2027-01-12T01:00:00.000Z" {
		t.Error("the one that was started moved:", got)
	}
	if n := k.text(`SELECT count(*) - count(DISTINCT site_id || day) FROM occurrences WHERE schedule_id = '` + id + `'`); n != "0" {
		t.Error("doubles after the change of the time zone")
	}
}

func TestChangeFromADay(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(func(c *model.ScheduleChange) { c.Rule.Start = "2027-01-11" })
	k.on("2027-01-11 09:00")
	first, _ := k.start(k.at(id, "2027-01-11"), k.tom)
	k.on("2027-01-12 09:00") // the first one is still under way
	k.start(k.at(id, "2027-01-12"), k.amara)
	k.exec(`UPDATE occurrences SET state = 'skipped', reason = 'Closed' WHERE id = ?`, k.at(id, "2027-01-15"))

	change := k.daily(func(c *model.ScheduleChange) {
		c.Rule.Start = "2027-01-11"
		c.Rev, c.From, c.FinishBy, c.PeopleIDs = 2, "2027-01-12", "12:00", []string{k.priya}
		c.Rule.Frequency, c.Rule.Weekdays = model.FrequencyWeekly, []int{2, 4} // Tuesday and Thursday
	})
	look, err := k.schedule.Look(t.Context(), k.owner(), id, change)
	if want := []model.ScheduleKept{{SiteName: "Mill Road", Day: "2027-01-12", State: "started"}, {SiteName: "Mill Road", Day: "2027-01-15", State: "skipped"}}; err != nil || !reflect.DeepEqual(look.Kept, want) {
		t.Errorf("kept %+v, %v", look.Kept, err)
	}
	k.save(id, change)
	want := "11 started, 12 started, 14 planned, 15 skipped, 19 planned, 21 planned"
	if got := k.days(id, "2027-01-22"); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got := k.text(`SELECT due_at FROM occurrences WHERE day = '2027-01-14'`); got != "2027-01-14T12:00:00.000Z" {
		t.Error("the new one is due at", got)
	}
	// The one from before can still be finished by who started it, and its days stay with the people they had.
	k.finish(first)
	if got := k.days(id, "2027-01-12"); got != "11 done, 12 started" {
		t.Error(got)
	}
	if mine := k.mine(k.priya); len(mine) != 4 || mine[0].Day != "2027-01-14" { // 14, 19, 21 and 26
		t.Errorf("Priya has %+v", mine)
	}
	if mine := k.mine(k.tom); len(mine) != 2 || mine[0].State != model.OccurrenceDone || mine[1].State != model.OccurrenceStarted {
		t.Errorf("Tom has %+v", mine)
	}

	// The same change twice is one, and one from an older state is refused.
	if got := k.save(id, change); got.Rev != 2 {
		t.Error("the same change counted twice")
	}
	change.Title = "Something else"
	if _, err := k.schedule.Save(t.Context(), k.who(k.amara), id, change); !errors.Is(err, schedule.ErrChanged) {
		t.Errorf("a second change to the same state: %v", err)
	}
	if n := k.text(`SELECT count(*) FROM schedule_versions WHERE schedule_id = '` + id + `'`); n != "2" {
		t.Errorf("%s versions, want 2", n)
	}
}

// A change from today does not make a day vanish whose time is over already, and it does not bring one that is late at once.
func TestChangeLateInTheDay(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(func(c *model.ScheduleChange) { c.Rule.Start = "2027-01-11" })
	k.on("2027-01-11 16:00")
	change := k.daily(func(c *model.ScheduleChange) {
		c.Rule.Start, c.Rev, c.From, c.FinishBy = "2027-01-11", 2, "2027-01-11", "18:00"
	})
	k.save(id, change)
	if got := k.text(`SELECT group_concat(due_at, ' ' ORDER BY day) FROM occurrences WHERE day <= '2027-01-12' AND company_id <> 'other'`); got != "2027-01-11T15:00:00.000Z 2027-01-12T18:00:00.000Z" {
		t.Error(got)
	}
	// From a day in between, the days before it stay as they are.
	change = k.daily(func(c *model.ScheduleChange) {
		c.Rule.Start, c.Rev, c.From, c.SiteIDs = "2027-01-11", 3, "2027-01-14", []string{k.kiosk}
	})
	k.save(id, change)
	if got := k.text(`SELECT group_concat(substr(day, 9) || ' ' || s.code || ' ' || substr(due_at, 12, 5), ', ' ORDER BY day) FROM occurrences o JOIN sites s ON s.id = o.site_id WHERE state = 'planned' AND day < '2027-01-16' AND o.company_id <> 'other'`); got != "11 MR 15:00, 12 MR 18:00, 13 MR 18:00, 14 SK 15:00, 15 SK 15:00" {
		t.Error(got)
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(func(c *model.ScheduleChange) { c.Rule.Start = "2027-01-11" })
	k.on("2027-01-11 09:00")
	k.start(k.at(id, "2027-01-11"), k.tom)
	held, _ := k.start(k.at(id, "2027-01-13"), k.tom) // too early, so it does not hold it
	if _, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-01-10", Rev: 2}); !refusedField(err, "from") {
		t.Errorf("stopped from yesterday: %v", err)
	}
	for range 2 {
		got, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-01-13", Rev: 2})
		if err != nil || got.StoppedFrom != "2027-01-13" || got.Rev != 2 || got.Title != "Food safety" {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	k.now = k.now.AddDate(0, 0, 1)
	k.job()
	if got := k.days(id, "2027-12-31"); got != "11 started, 12 planned" {
		t.Error(got)
	}
	if got := k.of(held).Apart; got != model.ApartEarly {
		t.Error("the audit that did not hold it is now", got)
	}
	if _, err := k.schedule.Save(t.Context(), k.who(k.amara), id, k.daily(func(c *model.ScheduleChange) { c.Rev, c.From = 3, "2027-01-20" })); !errors.Is(err, schedule.ErrStopped) {
		t.Errorf("a change of a stopped one: %v", err)
	}
	list, err := k.schedule.List(t.Context(), k.owner(), "", true, 0)
	if err != nil || list.Total != 1 || list.Schedules[0].StoppedFrom != "2027-01-13" || list.Schedules[0].Next != "2027-01-12" {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestBlocked(t *testing.T) {
	t.Parallel()
	at := db.Time(testkit.Start)
	for _, c := range []struct {
		name, block, id, free string
		problem, stops        model.ScheduleProblem
	}{
		{"an archived checklist", `UPDATE checklists SET archived_at = ? WHERE id = ?`, "list", `UPDATE checklists SET archived_at = NULL`, model.ScheduleProblemChecklist, model.ScheduleProblemChecklist},
		{"the only site is archived", `UPDATE sites SET archived_at = ? WHERE id = ?`, "mill", `UPDATE sites SET archived_at = NULL`, model.ScheduleProblemSites, model.ScheduleProblemSite},
		{"nobody can sign in", `UPDATE users SET disabled_at = ? WHERE id = ?`, "tom", `UPDATE users SET disabled_at = NULL`, model.ScheduleProblemPeople, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t)
			id := k.add(func(c *model.ScheduleChange) { c.PeopleIDs = []string{k.tom} })
			tom := k.who(k.tom)
			k.exec(c.block, at, map[string]string{"list": k.list, "mill": k.mill, "tom": k.tom}[c.id])
			k.now = k.now.AddDate(0, 0, 5)
			k.job()
			if n := k.count(id); n != 60 {
				t.Errorf("%d planned audits, want no new ones and all from before", n)
			}
			list, err := k.schedule.List(t.Context(), k.owner(), "", false, 0)
			if err != nil || len(list.Schedules) != 1 || list.Schedules[0].Problem != c.problem {
				t.Errorf("%+v, %v", list, err)
			}
			mine, err := schedule.Mine(t.Context(), k.db.Read, tom, k.now)
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range mine {
				if one.Problem != c.stops {
					t.Fatalf("a planned one says %q, want %q", one.Problem, c.stops)
				}
			}
			view, err := k.schedule.Get(t.Context(), k.owner(), id)
			if err != nil || len(view.Gone) != 1 {
				t.Errorf("gone %v, %v", view.Gone, err)
			}
			k.exec(c.free)
			k.job()
			if n := k.count(id); n != 65 {
				t.Errorf("%d planned audits when it is back, want 65", n)
			}
		})
	}

	t.Run("some of them", func(t *testing.T) {
		t.Parallel()
		k := newKit(t)
		id := k.add(func(c *model.ScheduleChange) { c.SiteIDs = []string{k.mill, k.kiosk} })
		k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, at, k.tom)
		problem := func() model.ScheduleProblem {
			list, err := k.schedule.List(t.Context(), k.owner(), "", false, 0)
			if err != nil {
				t.Fatal(err)
			}
			return list.Schedules[0].Problem
		}
		if got := problem(); got != model.ScheduleProblemPerson {
			t.Errorf("one person cannot sign in: %q", got)
		}
		k.exec(`UPDATE sites SET archived_at = ? WHERE id = ?`, at, k.kiosk)
		if got := problem(); got != model.ScheduleProblemSite {
			t.Errorf("one site is archived: %q", got)
		}
		k.now = k.now.AddDate(0, 0, 5)
		k.job()
		if n := k.count(id); n != 60+65 {
			t.Errorf("%d planned audits, want new ones at one site only", n)
		}
		// What is gone can stay in a change, and cannot be chosen anew.
		change := k.daily(func(c *model.ScheduleChange) {
			c.Rev, c.From, c.SiteIDs = 2, "2027-01-20", []string{k.mill, k.kiosk}
		})
		k.save(id, change)
		if _, err := k.schedule.Save(t.Context(), k.who(k.amara), testkit.NewID(), k.daily(func(c *model.ScheduleChange) { c.SiteIDs, c.Rule.Start = []string{k.kiosk}, "2027-02-01" })); !refusedField(err, "siteIds") {
			t.Errorf("an archived site for a new one: %v", err)
		}
	})
}

func TestSaveIsChecked(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	for _, c := range []struct {
		field string
		set   func(*model.ScheduleChange)
	}{
		{"checklistId", func(c *model.ScheduleChange) { c.ChecklistID = "other-list" }},
		{"siteIds", func(c *model.ScheduleChange) { c.SiteIDs = append(c.SiteIDs, k.other.Site) }},
		{"peopleIds", func(c *model.ScheduleChange) { c.PeopleIDs = []string{k.other.Person} }},
		{"siteIds", func(c *model.ScheduleChange) {
			for range 50 {
				c.SiteIDs = append(c.SiteIDs, testkit.NewID())
			}
		}},
		{"rule", func(c *model.ScheduleChange) {
			c.Rule.Frequency, c.Rule.Weekdays, c.Rule.Ends, c.Rule.Until = model.FrequencyWeekly, []int{1}, model.EndsDate, "2027-01-17"
		}},
	} {
		if _, err := k.schedule.Save(t.Context(), k.who(k.amara), testkit.NewID(), k.daily(c.set)); !refusedField(err, c.field) {
			t.Errorf("%s: %v", c.field, err)
		}
	}
	id := testkit.NewID()
	change := k.daily(func(c *model.ScheduleChange) {
		c.Title, c.Category = "  Food   safety ", " Routine "
		c.SiteIDs, c.WarnNumber, c.Notify, c.EarlyDays = []string{k.mill, k.mill}, 7, "nobody", 3
	})
	for range 2 {
		got := k.save(id, change)
		if got.Title != "Food safety" || got.Category != "Routine" || len(got.SiteIDs) != 1 || got.WarnNumber != 0 || got.Notify != "" || got.EarlyDays != 0 || got.Rev != 1 {
			t.Errorf("%+v", got)
		}
	}
	if _, err := k.schedule.Save(t.Context(), stranger(), id, change); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("another company: %v", err)
	}
	if n := k.text(`SELECT count(*) || ' ' || (SELECT count(*) FROM schedule_versions) FROM schedules`); n != "2 2" { // with the one of the other company
		t.Error(n)
	}
}

func TestListAndClashes(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	food := k.add(func(c *model.ScheduleChange) { c.Category = "Routine"; c.SiteIDs = []string{k.mill, k.kiosk} })
	fire := k.add(func(c *model.ScheduleChange) {
		c.Title, c.PeopleIDs = "Alarms", []string{k.priya}
		c.Rule.Frequency, c.Rule.Weekdays = model.FrequencyWeekly, []int{4}
	})
	for search, want := range map[string][]string{"": {fire, food}, "food": {food}, "ROUTINE kiosk": {food}, "mill": {fire, food}, "nothing": {}, "%": {}} {
		list, err := k.schedule.List(t.Context(), k.owner(), search, false, 0)
		got := []string{}
		for _, row := range list.Schedules {
			got = append(got, row.ID)
		}
		if err != nil || !reflect.DeepEqual(got, want) || list.Total != len(want) {
			t.Errorf("%q: got %v and %d, want %v, %v", search, got, list.Total, want, err)
		}
	}
	list, _ := k.schedule.List(t.Context(), k.owner(), "", false, 0)
	if row := list.Schedules[1]; row.SiteName != "Mill Road" || row.Sites != 2 || row.PersonName != "Amara Osei" || row.People != 2 || row.Next != "2027-01-12" || row.Rule.Start != "2027-01-12" || row.FinishBy != "15:00" {
		t.Errorf("%+v", row)
	}
	if list.Schedules[0].Next != "2027-01-14" {
		t.Errorf("the next Thursday is %s", list.Schedules[0].Next)
	}
	look, err := k.schedule.Look(t.Context(), k.owner(), fire, k.daily(func(c *model.ScheduleChange) { c.Rule.Ends, c.Rule.Times = model.EndsCount, 2 }))
	want := model.ScheduleLook{Clashes: []model.ScheduleClash{{SiteName: "Mill Road", Day: "2027-01-12", Title: "Food safety"}, {SiteName: "Mill Road", Day: "2027-01-13", Title: "Food safety"}}, Kept: []model.ScheduleKept{}}
	if err != nil || !reflect.DeepEqual(look, want) {
		t.Errorf("%+v, %v", look, err)
	}
	if look, err := k.schedule.Look(t.Context(), stranger(), testkit.NewID(), k.daily(nil)); err != nil || len(look.Clashes) != 0 {
		t.Errorf("another company learns about %+v, %v", look, err)
	}
	choices, err := k.schedule.Choices(t.Context(), k.owner())
	if err != nil || !reflect.DeepEqual(choices.Titles, []string{"Alarms", "Food safety"}) || !reflect.DeepEqual(choices.Categories, []string{"Routine"}) {
		t.Errorf("%+v, %v", choices, err)
	}
}

func refusedField(err error, field string) bool {
	var refusal *audits.Refusal
	return errors.As(err, &refusal) && refusal.Fields[field] != ""
}

// The most sites a schedule can have take more than one part to write, and a change in between starts it anew.
func TestPlanInParts(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	sites := []string{}
	for n := range 50 {
		id := testkit.NewID()
		sites = append(sites, id)
		k.exec(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES (?1, ?2, ?3, ?3, 'Europe/London', ?4, ?4)`, id, k.company, fmt.Sprintf("site %d", n), db.Time(k.now))
	}
	id := k.add(func(c *model.ScheduleChange) { c.SiteIDs = sites })
	if n := k.count(id); n != 50*60 {
		t.Errorf("%d planned audits, want 3000", n)
	}
	var both sync.WaitGroup
	both.Go(func() {
		k.save(id, k.daily(func(c *model.ScheduleChange) {
			c.Rev, c.From, c.SiteIDs, c.FinishBy = 2, "2027-01-20", sites[:40], "12:00"
		}))
	})
	both.Go(k.job)
	both.Wait()
	if got := k.text(`SELECT count(*) || ' ' || sum(due_at LIKE '%T12:%') FROM occurrences WHERE state = 'planned' AND company_id <> 'other'`); got != "2480 2080" { // 8 days at 50 sites and 52 at 40
		t.Error(got)
	}
}
