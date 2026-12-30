package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// planned is a schedule for every day from today on at the first site, for the first person, by 15:00.
func (a *app) planned(cookie string, set func(*model.ScheduleChange)) (string, model.ScheduleChange) {
	a.t.Helper()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	c := model.ScheduleChange{Rev: 1, ScheduleDetails: model.ScheduleDetails{
		Title: "Morning round", ChecklistID: boot.Checklists[2].ID, SiteIDs: []string{boot.Sites[0].ID}, PeopleIDs: []string{boot.People[0].ID}, FinishBy: "15:00", WarnUnit: model.WarnUnitHours,
		Rule: model.Rule{Frequency: model.FrequencyDaily, Every: 1, Unit: model.RuleUnitDays, Weekdays: []int{}, MonthDay: model.MonthDayLast, Start: "2027-01-11", Ends: model.EndsNever},
	}}
	if set != nil {
		set(&c)
	}
	id := testkit.NewID()
	a.send(cookie, "PUT", "/api/schedules/"+id, c, &model.ScheduleView{})
	return id, c
}

func (a *app) occurrences(cookie string) []model.Occurrence {
	a.t.Helper()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	return boot.Occurrences
}

func TestScheduleOverHTTP(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	if mine := a.occurrences(cookie); mine == nil || len(mine) != 0 {
		t.Errorf("before there is a schedule: %v", mine)
	}
	id, c := a.planned(cookie, nil)
	mine := a.occurrences(cookie)
	if len(mine) != 15 || mine[0].Day != "2027-01-11" || mine[0].State != model.OccurrencePlanned {
		t.Fatalf("%d, first %+v", len(mine), mine[0])
	}

	// From the start to the finish, with every request sent twice.
	open := a.started(cookie)
	open.id = testkit.NewID()
	open.details.OccurrenceID, open.details.SentAt = mine[0].ID, db.Time(a.clock())
	for range 2 {
		var saved model.AuditSaved
		a.send(cookie, "PUT", "/api/audits/"+open.id, open.details, &saved)
		if saved.OccurrenceID != mine[0].ID || saved.SentAt != "" || saved.Plan == nil || saved.Plan.Apart != "" || saved.Plan.Title != "Morning round" {
			t.Errorf("%+v, %+v", saved, saved.Plan)
		}
	}
	if now := a.occurrences(cookie)[0]; now.State != model.OccurrenceStarted || now.AuditID != open.id {
		t.Errorf("after the start %+v", now)
	}
	for _, section := range open.content.Sections {
		for _, q := range section.Groups[0].Questions {
			a.send(cookie, "PUT", "/api/audits/"+open.id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[0].ID, Rev: 1}, &model.AnswerChange{})
		}
	}
	for range 2 {
		a.send(cookie, "PUT", "/api/audits/"+open.id+"/finish", open.finish, &model.AuditReport{})
	}
	if now := a.occurrences(cookie)[0]; now.State != model.OccurrenceDone {
		t.Errorf("after the finish %+v", now)
	}
	var report model.AuditReport
	a.send(cookie, "GET", "/api/audits/"+open.id, nil, &report)
	if report.Plan == nil || report.Plan.Day != "2027-01-11" {
		t.Errorf("the report says %+v", report.Plan)
	}

	// Two changes from the same state: the second one is refused in words.
	c.Rev, c.From, c.FinishBy = 2, "2027-01-12", "16:00"
	for range 2 {
		a.send(cookie, "PUT", "/api/schedules/"+id, c, &model.ScheduleView{})
	}
	c.FinishBy = "17:00"
	refused(t, a.send(cookie, "PUT", "/api/schedules/"+id, c, nil), http.StatusConflict, "schedule_changed")
	c.Title, c.Rev = "", 3
	if e := refused(t, a.send(cookie, "PUT", "/api/schedules/"+id, c, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["title"] != "Type a title." || len(e.Fields) != 1 {
		t.Errorf("%+v", e.Fields)
	}
	var look model.ScheduleLook
	c.From = "2027-01-11"
	a.send(cookie, "POST", "/api/schedules/"+id+"/look", c, &look)
	if len(look.Kept) != 1 || look.Kept[0].State != model.OccurrenceDone || len(look.Clashes) != 0 {
		t.Errorf("%+v", look)
	}
	for range 2 {
		a.send(cookie, "PUT", "/api/schedules/"+id+"/stopped", model.ScheduleStop{From: "2027-01-12", Rev: 3}, &model.ScheduleView{})
	}
	c.Title, c.Rev = "Again", 4
	refused(t, a.send(cookie, "PUT", "/api/schedules/"+id, c, nil), http.StatusConflict, "schedule_stopped")
	var going, stopped model.ScheduleList
	a.send(cookie, "GET", "/api/schedules", nil, &going)
	a.send(cookie, "GET", "/api/schedules?stopped=true&search=morning", nil, &stopped)
	if going.Total != 0 || stopped.Total != 1 || len(a.occurrences(cookie)) != 1 {
		t.Errorf("%+v and %+v", going, stopped)
	}
}

// A person who does not set the company up sees and starts their own planned audits only.
func TestPlannedAuditsOfOthers(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	other := testkit.Elsewhere(t, a.db)
	a.planned(cookie, func(c *model.ScheduleChange) { c.PeopleIDs = []string{boot.People[3].ID} })
	a.planned(cookie, func(c *model.ScheduleChange) { c.Title, c.FinishBy = "My own", "16:00" })
	if _, err := a.db.Write.ExecContext(t.Context(), `UPDATE users SET is_owner = 0, role_id = (SELECT id FROM roles WHERE type = 'auditor' AND company_id = users.company_id)`); err != nil {
		t.Fatal(err)
	}
	for _, one := range a.occurrences(cookie) {
		if one.Title != "My own" {
			t.Fatalf("%q is for somebody else", one.Title)
		}
	}
	// The week is only their own too, whatever they ask for.
	for _, ask := range []string{"", "&person=" + boot.People[3].ID, "&search=round", "&state=late"} {
		var week model.ScheduleWeek
		a.send(cookie, "GET", "/api/schedule/week?from=2027-01-11"+ask, nil, &week)
		for _, site := range week.Sites {
			for _, entry := range site.Entries {
				if ask != "" || entry.Title != "My own" || !slices.Equal(entry.Who, []string{boot.People[0].Name}) {
					t.Errorf("%q shows %+v", ask, entry)
				}
			}
		}
		if ask == "" && len(week.Sites) != 1 {
			t.Errorf("their own week has %d sites", len(week.Sites))
		}
	}
	var theirs string
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT id FROM occurrences WHERE company_id <> 'other' AND due_at LIKE '2027-01-11T15%'`).Scan(&theirs); err != nil {
		t.Fatal(err)
	}
	mine := a.occurrences(cookie)[0].ID
	for _, one := range []struct {
		id     string
		status int
		code   string
	}{{theirs, http.StatusNotFound, "not_found"}, {other.Occurrence, http.StatusNotFound, "not_found"}, {mine, http.StatusForbidden, "not_allowed"}} {
		if one.id != mine {
			refused(t, a.send(cookie, "GET", "/api/occurrences/"+one.id, nil, nil), one.status, one.code)
		}
		refused(t, a.send(cookie, "PUT", "/api/occurrences/"+one.id+"/skipped", model.OccurrenceSkip{Skipped: true, Reason: "No", Rev: 1}, nil), one.status, one.code)
		refused(t, a.send(cookie, "PUT", "/api/occurrences/"+one.id+"/person", model.OccurrencePerson{PersonID: boot.People[3].ID, Rev: 1}, nil), one.status, one.code)
	}
	if text := body(t, a.send(cookie, "GET", "/api/occurrences/"+mine, nil, nil)); strings.Contains(text, "@") || strings.Contains(text, "scheduleId") || !strings.Contains(text, `"may":["start"]`) {
		t.Errorf("their own one says %s", text)
	}
	for occurrence, want := range map[string]model.Apart{theirs: model.ApartNotYours, other.Occurrence: model.ApartGone} {
		audit := a.started(cookie)
		audit.id, audit.details.OccurrenceID = testkit.NewID(), occurrence
		r := a.send(cookie, "PUT", "/api/audits/"+audit.id, audit.details, nil)
		if text := body(t, r); r.StatusCode != http.StatusOK || !strings.Contains(text, `"apart":"`+string(want)+`"`) || strings.Contains(text, "lsewhere") {
			t.Errorf("%d %s, want %s", r.StatusCode, text, want)
		}
	}
	if n := a.count(`SELECT count(*) FROM occurrences WHERE state <> 'planned'`); n != 0 {
		t.Errorf("%d planned audits of others were started", n)
	}
}

func TestSchedulesOfAnotherCompany(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	other := testkit.Elsewhere(t, a.db)
	_, c := a.planned(cookie, nil)
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	refused(t, a.send(cookie, "PUT", "/api/schedules/"+other.Schedule, c, nil), http.StatusNotFound, "not_found")
	c.Rev, c.From = 2, "2027-01-12"
	refused(t, a.send(cookie, "PUT", "/api/schedules/"+other.Schedule, c, nil), http.StatusNotFound, "not_found")
	c.Rev = 1
	for field, set := range map[string]func(*model.ScheduleChange){
		"siteIds":     func(c *model.ScheduleChange) { c.SiteIDs = []string{other.Site} },
		"peopleIds":   func(c *model.ScheduleChange) { c.PeopleIDs = []string{other.Person} },
		"checklistId": func(c *model.ScheduleChange) { c.ChecklistID = "other-list" },
	} {
		wrong := c
		set(&wrong)
		if e := refused(t, a.send(cookie, "PUT", "/api/schedules/"+testkit.NewID(), wrong, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields[field] == "" {
			t.Errorf("%s: %v", field, e.Fields)
		}
	}
	c.SiteIDs, c.ChecklistID = []string{other.Site}, "other-list"
	for _, look := range []call{
		{method: "GET", path: "/api/schedules"}, {method: "GET", path: "/api/schedules/choices"}, {method: "GET", path: "/api/bootstrap"},
		{method: "GET", path: "/api/schedule/week?from=2027-01-11"}, {method: "GET", path: "/api/schedule/week?from=2027-01-11&person=" + other.Person}, {method: "GET", path: "/api/schedule/week?from=2027-01-11&search=else"},
	} {
		look.cookie = cookie
		if text := body(t, a.do(look)); strings.Contains(text, "lsewhere") {
			t.Errorf("%s shows another company", look.path)
		}
	}
	refused(t, a.send(cookie, "GET", "/api/occurrences/"+other.Occurrence, nil, nil), http.StatusNotFound, "not_found")
	refused(t, a.send(cookie, "PUT", "/api/occurrences/"+other.Occurrence+"/skipped", model.OccurrenceSkip{Skipped: true, Reason: "No", Rev: 1}, nil), http.StatusNotFound, "not_found")
	refused(t, a.send(cookie, "PUT", "/api/occurrences/"+other.Occurrence+"/person", model.OccurrencePerson{PersonID: boot.People[0].ID, Rev: 1}, nil), http.StatusNotFound, "not_found")
	mine := "/api/occurrences/" + a.occurrences(cookie)[0].ID
	if e := refused(t, a.send(cookie, "PUT", mine+"/person", model.OccurrencePerson{PersonID: other.Person, Rev: 1}, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["personId"] == "" {
		t.Errorf("%v", e.Fields)
	}
	for range 2 {
		var got model.OccurrenceView
		a.send(cookie, "PUT", mine+"/person", model.OccurrencePerson{PersonID: boot.People[1].ID, Rev: 1}, &got)
		if got.Rev != 1 || got.AssignedTo == nil || got.AssignedTo.ID != boot.People[1].ID {
			t.Errorf("%+v", got)
		}
	}
	refused(t, a.send(cookie, "PUT", mine+"/skipped", model.OccurrenceSkip{Skipped: true, Reason: "No", Rev: 1}, nil), http.StatusConflict, "occurrence_changed")
	for _, id := range []string{other.Schedule, testkit.NewID()} {
		if text := body(t, a.send(cookie, "POST", "/api/schedules/"+id+"/look", c, nil)); strings.Contains(text, "lsewhere") {
			t.Errorf("the form shows another company: %s", text)
		}
	}
	if n := a.count(`SELECT count(*) FROM schedules WHERE company_id = 'other' AND title = 'Elsewhere schedule' AND rev = 1`); n != 1 {
		t.Error("their schedule changed")
	}
}

// What the setup changes reaches the planned audits without waiting for the hour.
func TestSetUpReachesTheSchedule(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	run := func() {
		t.Helper()
		if err := a.queue.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	_, c := a.planned(cookie, nil)
	run()
	due := func() (at string) {
		t.Helper()
		if err := a.db.Read.QueryRowContext(t.Context(), `SELECT due_at FROM occurrences WHERE day = '2027-01-12'`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	before := due()
	a.wait(time.Minute)
	a.send(cookie, "PUT", "/api/setup/sites/"+c.SiteIDs[0], model.SiteDetails{Name: "Moved", TimeZone: "America/New_York"}, &model.SiteRow{})
	run()
	if got := due(); before != "2027-01-12T15:00:00.000Z" || got != "2027-01-12T20:00:00.000Z" {
		t.Errorf("due at %s, and after the change of the time zone at %s", before, got)
	}
	a.wait(24 * time.Hour)
	for _, one := range []struct {
		path    string
		archive any
	}{
		{"/api/setup/sites/" + c.SiteIDs[0] + "/archived", model.Archive{Archived: true}},
		{"/api/setup/checklists/" + c.ChecklistID + "/archived", model.ArchiveChecklist{Archived: true}},
	} {
		if r := a.send(cookie, "PUT", one.path, one.archive, nil); r.StatusCode != http.StatusOK {
			t.Fatalf("%s is %d %s", one.path, r.StatusCode, body(t, r))
		}
	}
	days := `SELECT count(*) FROM occurrences`
	was := a.count(days)
	run()
	if n := a.count(days); n != was {
		t.Errorf("%d planned audits at an archived site, want none more than %d", n, was)
	}
	if mine := a.occurrences(cookie); mine[len(mine)-1].Problem != model.ScheduleProblemChecklist {
		t.Errorf("%+v", mine[len(mine)-1])
	}
	for _, one := range []struct {
		path    string
		archive any
	}{
		{"/api/setup/sites/" + c.SiteIDs[0] + "/archived", model.Archive{}},
		{"/api/setup/checklists/" + c.ChecklistID + "/archived", model.ArchiveChecklist{}},
	} {
		a.wait(time.Second)
		a.send(cookie, "PUT", one.path, one.archive, nil)
	}
	run()
	if n := a.count(days); n != was+1 {
		t.Errorf("%d planned audits after it is back, want %d", n, was+1)
	}
}
