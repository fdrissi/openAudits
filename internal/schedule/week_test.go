package schedule_test

import (
	"fmt"
	"strings"
	"testing"

	"audit/internal/access"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

func (k *kit) week(who access.Person, in schedule.Asked) model.ScheduleWeek {
	k.t.Helper()
	if who.ID == "" {
		who = k.owner()
	}
	week, err := k.schedule.Week(k.t.Context(), who, in)
	if err != nil {
		k.t.Fatal(err)
	}
	return week
}

// shown writes a week in one line for each site, such as "Mill Road: 12 planned Amara Osei".
func shown(week model.ScheduleWeek) string {
	var sites []string
	for _, site := range week.Sites {
		var entries []string
		for _, e := range site.Entries {
			text := e.Day[8:] + " " + string(e.State)
			if e.Late {
				text += " late"
			}
			entries = append(entries, fmt.Sprintf("%s %s %d", text, strings.Join(e.Who, "/"), e.People))
		}
		sites = append(sites, site.Name+": "+strings.Join(entries, ", "))
	}
	return strings.Join(sites, "\n")
}

// all stands for the owner.
var all access.Person

func (k *kit) shows(who access.Person, in schedule.Asked, want string) {
	k.t.Helper()
	if got := shown(k.week(who, in)); got != want {
		k.t.Errorf("%+v shows\n%s\nwant\n%s", in, got, want)
	}
}

func TestWeek(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.add(func(c *model.ScheduleChange) {
		c.SiteIDs = []string{k.mill, k.harbour}
		c.Rule.Frequency, c.Rule.Weekdays, c.Rule.Start = model.FrequencyWeekly, []int{2, 7}, "2027-01-12"
	})
	k.add(func(c *model.ScheduleChange) {
		c.Title, c.SiteIDs, c.PeopleIDs, c.Locks = "Kiosk round", []string{k.kiosk}, []string{k.priya, k.joel, k.tom}, true
		c.Rule.Frequency, c.Rule.Weekdays = model.FrequencyWeekly, []int{3}
	})
	const both = "Amara Osei/Tom Lindqvist 2"
	k.shows(all, schedule.Asked{}, "Harbour Street: 12 planned "+both+", 17 planned "+both+"\nMill Road: 12 planned "+both+", 17 planned "+both+"\nStation Kiosk: 13 planned Joel Marsh/Priya Nair 3")
	// Any day of the week is that week, and Sunday is its last one.
	for day, from := range map[string]string{"2027-01-17": "2027-01-11", "2027-01-18": "2027-01-18", "2027-01-11": "2027-01-11", "nonsense": "2027-01-11"} {
		if got := k.week(all, schedule.Asked{Day: day}); got.From != from || len(got.Sites) != 3 || got.Until != "2027-03-12" {
			t.Errorf("%s: %s with %d sites, until %s", day, got.From, len(got.Sites), got.Until)
		}
	}
	k.shows(all, schedule.Asked{Day: "2027-01-04"}, "")

	// Somebody else starts one, one is done late, one is skipped, one is missed and one is late.
	k.on("2027-01-12 10:00")
	k.start(k.text(`SELECT id FROM occurrences WHERE day = '2027-01-12' AND site_id = '`+k.mill+`'`), k.tom)
	harbour := k.text(`SELECT id FROM occurrences WHERE day = '2027-01-12' AND site_id = '` + k.harbour + `'`)
	k.shows(all, schedule.Asked{State: model.WeekStateLate}, "")
	k.on("2027-01-14 09:00")
	k.exec(`UPDATE occurrences SET state = 'skipped' WHERE schedule_id = ? AND day = '2027-01-17' AND site_id = ?`, id, k.mill)
	k.shows(all, schedule.Asked{}, "Harbour Street: 12 planned late "+both+", 17 planned "+both+"\nMill Road: 12 started late Tom Lindqvist 1, 17 skipped "+both+"\nStation Kiosk: 13 planned late Joel Marsh/Priya Nair 3")
	audit, _ := k.start(harbour, k.amara)
	k.finish(audit)
	k.shows(all, schedule.Asked{State: model.WeekStateDone}, "Harbour Street: 12 done late Amara Osei 1")
	k.shows(all, schedule.Asked{State: model.WeekStateLate}, "Mill Road: 12 started late Tom Lindqvist 1\nStation Kiosk: 13 planned late Joel Marsh/Priya Nair 3")

	// By person it is who did it, and before that who can.
	k.shows(all, schedule.Asked{PersonID: k.tom}, "Harbour Street: 17 planned "+both+"\nMill Road: 12 started late Tom Lindqvist 1, 17 skipped "+both+"\nStation Kiosk: 13 planned late Joel Marsh/Priya Nair 3")
	k.shows(all, schedule.Asked{PersonID: k.amara, State: model.WeekStateLate}, "")
	k.shows(all, schedule.Asked{Search: "kiosk"}, "Station Kiosk: 13 planned late Joel Marsh/Priya Nair 3")
	k.shows(all, schedule.Asked{Search: "MILL food"}, "Mill Road: 12 started late Tom Lindqvist 1, 17 skipped "+both)
	k.shows(all, schedule.Asked{Search: "%"}, "")

	// Who does not set things up sees what is theirs only.
	k.shows(k.who(k.priya), schedule.Asked{}, "Station Kiosk: 13 planned late Joel Marsh/Priya Nair 3")
	k.shows(k.who(k.priya), schedule.Asked{PersonID: k.amara}, "")
	k.exec(`UPDATE users SET disabled_at = 'x' WHERE id IN (?, ?)`, k.joel, k.priya)
	k.shows(all, schedule.Asked{Search: "kiosk"}, "Station Kiosk: 13 planned late Tom Lindqvist 1")
}

// The next ones are what is due from now on, by the time it is due and not by the day at the site.
func TestNextPlanned(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Auckland' WHERE id = ?`, k.harbour)
	k.add(func(c *model.ScheduleChange) { c.SiteIDs = []string{k.mill, k.harbour} })
	k.add(func(c *model.ScheduleChange) {
		c.Title, c.SiteIDs, c.PeopleIDs = "Kiosk round", []string{k.kiosk}, []string{k.priya}
		c.Rule.Frequency, c.Rule.Weekdays = model.FrequencyWeekly, []int{3}
	})
	next := func(who access.Person, count int, want string) {
		t.Helper()
		got, err := k.schedule.Next(t.Context(), who, count)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, n := range got {
			lines = append(lines, fmt.Sprintf("%s %s, today %s, %s %s %d", n.SiteName, n.Day[8:], n.Today[8:], n.State, strings.Join(n.Who, "/"), n.People))
		}
		if shown := strings.Join(lines, "\n"); shown != want {
			t.Errorf("next is\n%s\nwant\n%s", shown, want)
		}
	}
	const both = "Amara Osei/Tom Lindqvist 2"
	k.on("2027-01-12 12:30") // it is the 13th in Auckland, where the one of the 12th is over
	k.start(k.text(`SELECT id FROM occurrences WHERE day = '2027-01-12' AND site_id = '`+k.mill+`'`), k.tom)
	next(k.owner(), 4, "Mill Road 12, today 12, started Tom Lindqvist 1\nHarbour Street 13, today 13, planned "+both+"\nMill Road 13, today 12, planned "+both+"\nStation Kiosk 13, today 12, planned Priya Nair 1")
	k.exec(`UPDATE occurrences SET state = 'skipped' WHERE day = '2027-01-13' AND site_id = ?`, k.harbour)
	next(k.owner(), 2, "Mill Road 12, today 12, started Tom Lindqvist 1\nMill Road 13, today 12, planned "+both)
	// Who does not set things up sees what is theirs only.
	next(k.who(k.priya), 2, "Station Kiosk 13, today 12, planned Priya Nair 1\nStation Kiosk 20, today 12, planned Priya Nair 1")
	next(stranger(), 5, "")
}

func TestWeekPages(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	var sites []string
	for i := range 120 {
		id := testkit.NewID()
		k.exec(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) SELECT ?, company_id, ?2, fold(?2), time_zone, created_at, updated_at FROM sites WHERE id = ?3`, id, fmt.Sprintf("Site %03d", i), k.mill)
		sites = append(sites, id)
	}
	for i := 0; i < len(sites); i += 50 {
		k.add(func(c *model.ScheduleChange) { c.SiteIDs = sites[i:min(i+50, len(sites))] })
	}
	for page, want := range []struct {
		sites int
		first string
	}{{50, "Site 000"}, {50, "Site 050"}, {20, "Site 100"}, {0, ""}} {
		got := k.week(all, schedule.Asked{Page: page})
		if got.Total != 120 || len(got.Sites) != want.sites || want.sites > 0 && (got.Sites[0].Name != want.first || len(got.Sites[0].Entries) != 6) {
			t.Errorf("page %d has %d of %d sites", page, len(got.Sites), got.Total)
		}
	}
}

// The days are those of each site, over the end of a year and when the clocks change.
func TestWeekFarApart(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Auckland' WHERE id = ?`, k.harbour)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Honolulu' WHERE id = ?`, k.mill)
	for _, week := range []struct{ now, start, days string }{
		{"2026-12-27 09:00", "2026-12-28", "28 29 30 31 01 02 03"},
		{"2027-03-27 09:00", "2027-03-29", "29 30 31 01 02 03 04"}, // the clocks in Auckland go back on 4 April
		{"2027-09-18 09:00", "2027-09-20", "20 21 22 23 24 25 26"}, // and forward on 26 September
	} {
		k.on(week.now)
		k.exec(`UPDATE occurrences SET state = 'dropped' WHERE state = 'planned'`)
		k.add(func(c *model.ScheduleChange) { c.SiteIDs, c.Rule.Start = []string{k.harbour, k.mill}, week.start })
		got := k.week(all, schedule.Asked{Day: week.start})
		if len(got.Sites) != 2 || got.From != week.start {
			t.Fatalf("%s has %d sites", got.From, len(got.Sites))
		}
		for _, site := range got.Sites {
			var days []string
			for _, e := range site.Entries {
				days = append(days, e.Day[8:])
			}
			if strings.Join(days, " ") != week.days {
				t.Errorf("%s in the week of %s: %v", site.Name, week.start, days)
			}
		}
	}
	k.on("2027-01-17 11:30") // Monday in Auckland, still Sunday in Honolulu
	k.exec(`UPDATE users SET time_zone = 'Pacific/Honolulu' WHERE id = ?`, k.amara)
	got := k.week(all, schedule.Asked{})
	if got.From != "2027-01-11" {
		t.Errorf("this week begins on %s", got.From)
	}
	k.exec(`UPDATE users SET time_zone = 'Pacific/Auckland' WHERE id = ?`, k.amara)
	if got := k.week(all, schedule.Asked{}); got.From != "2027-01-18" {
		t.Errorf("this week begins on %s", got.From)
	}
}

func TestWeekOfAnotherCompany(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.add(nil)
	k.exec(`UPDATE occurrences SET day = '2027-01-12' WHERE company_id = 'other'`)
	if got := shown(k.week(all, schedule.Asked{Search: "elsewhere"})); got != "" {
		t.Error(got)
	}
	if got := k.week(all, schedule.Asked{PersonID: k.other.Person}); got.Total != 0 {
		t.Errorf("%d sites", got.Total)
	}
}
