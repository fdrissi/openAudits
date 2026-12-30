package httpapi_test

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// place is where an audit is done, and with what.
type place struct{ site, checklist string }

// scoped is the sample company with a finished audit of the owner for each site with each of two checklists. Each has two
// actions and two photos. At each site there is one in progress, and a schedule. A last schedule is for every site.
type scoped struct {
	*app
	owner                string
	mill, harbour, kiosk string
	opening, zone        string // checklists
	bakery               string // the department of Mill Road
	audits               map[string]place
	finished             map[string]bool
	actions, photos      map[string]string   // to the audit of each
	schedules            map[string][]string // to the sites of each
}

func newScoped(t *testing.T) *scoped {
	t.Helper()
	a := &scoped{app: newApp(t), audits: map[string]place{}, finished: map[string]bool{}, actions: map[string]string{}, photos: map[string]string{}, schedules: map[string][]string{}}
	a.owner = a.cookie()
	for name, id := range map[string]*string{"Mill Road": &a.mill, "Harbour Street": &a.harbour, "Station Kiosk": &a.kiosk} {
		*id = a.text(`SELECT id FROM sites WHERE name = ?`, name)
	}
	a.bakery = a.department("Bakery", a.mill)
	a.opening = a.boot(a.owner).Checklists[2].ID
	a.zone = testkit.NewID()
	version := testkit.NewID()
	a.exec(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) SELECT ?, company_id, 'Zone checks', 'zone checks', created_at, updated_at FROM checklists WHERE id = ?`, a.zone, a.opening)
	a.exec(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) SELECT ?, ?, 1, content, published_at FROM checklist_versions WHERE id = (SELECT current_version_id FROM checklists WHERE id = ?)`, version, a.zone, a.opening)
	a.exec(`UPDATE checklists SET current_version_id = ? WHERE id = ?`, version, a.zone)
	for _, site := range []string{a.mill, a.harbour, a.kiosk} {
		for _, checklist := range []string{a.opening, a.zone} {
			a.done(a.owner, place{site, checklist})
		}
		id := a.started(a.owner).id
		a.exec(`UPDATE audits SET site_id = ? WHERE id = ?`, site, id)
		a.audits[id] = place{site, a.opening}
		a.plan(a.opening, site)
	}
	a.plan(a.zone, a.mill, a.harbour, a.kiosk)
	return a
}

func (a *scoped) boot(cookie string) model.Bootstrap { return bootOf(a.app, cookie) }

// done finishes an audit with two actions, and puts it where it belongs.
func (a *scoped) done(cookie string, at place) string {
	a.t.Helper()
	actions, photos := a.withActions(cookie)
	id := a.text(`SELECT audit_id FROM actions WHERE id = ?`, actions[0])
	a.exec(`UPDATE audits SET site_id = ?, checklist_version_id = (SELECT current_version_id FROM checklists WHERE id = ?) WHERE id = ?`, at.site, at.checklist, id)
	a.audits[id], a.finished[id] = at, true
	for i := range actions {
		a.actions[actions[i]], a.photos[photos[i]] = id, id
	}
	return id
}

func (a *scoped) plan(checklist string, sites ...string) string {
	a.t.Helper()
	id, _ := a.planned(a.owner, func(c *model.ScheduleChange) { c.ChecklistID, c.SiteIDs = checklist, sites })
	a.schedules[id] = sites
	return id
}

// rule makes one more access rule about places and puts it into the role of somebody.
func (a *app) rule(person string, sites, checklists []string) {
	a.t.Helper()
	id := testkit.NewID()
	a.exec(`INSERT INTO access_rules (id, company_id, name, name_key, kind, created_at, updated_at) SELECT ?1, company_id, ?1, ?1, 'places', '', '' FROM users WHERE id = ?2`, id, person)
	for _, site := range sites {
		a.exec(`INSERT INTO access_rule_places (rule_id, site_id) VALUES (?, ?)`, id, site)
	}
	for _, checklist := range checklists {
		a.exec(`INSERT INTO access_rule_places (rule_id, checklist_id) VALUES (?, ?)`, id, checklist)
	}
	a.exec(`INSERT INTO role_access_rules (role_id, rule_id) SELECT role_id, ? FROM users WHERE id = ?`, id, person)
}

func sorted(ids []string) []string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return ids
}

// sameResults checks that every page of the results is of the finished audits that somebody covers, and says nothing about
// another one, whatever it is asked with.
func (a *scoped) sameResults(name, cookie string, covers func(place) bool, may bool) {
	a.t.Helper()
	outside := []string{a.mill, a.harbour, a.kiosk}
	var audits []string
	at := map[place]bool{}
	for audit, p := range a.audits {
		if a.finished[audit] && covers(p) {
			audits = append(audits, audit)
			at[p] = true
			outside = slices.DeleteFunc(outside, func(site string) bool { return site == p.site })
		}
	}
	question := a.text(`SELECT question_id FROM actions LIMIT 1`)
	paths := []string{"/api/results/choices", "/api/results/trends?period=year", "/api/results/sites", "/api/results/repeats", "/api/results/insights?period=quarter", "/api/photos", "/api/photos/choices"}
	if !may {
		for _, path := range append(paths, "/api/results/trends/export", "/api/results/overview/export", "/api/results/questions/"+a.opening+"/"+question) {
			if got := a.send(cookie, "GET", path, nil, nil).StatusCode; got != 403 {
				a.t.Errorf("%s: %s is %d", name, path, got)
			}
		}
		return
	}
	var trends model.Trends
	a.send(cookie, "GET", "/api/results/trends?period=year&audits=1000", nil, &trends)
	var ids []string
	for _, row := range trends.Audits {
		ids = append(ids, row.ID)
	}
	if !slices.Equal(sorted(ids), sorted(audits)) || trends.Summary.This.Audits != len(audits) || !trends.Counted.Limited {
		a.t.Errorf("%s: the trends are of %d audits, want %d; %+v", name, trends.Summary.This.Audits, len(audits), trends.Counted)
	}
	var sites model.SiteResults
	a.send(cookie, "GET", "/api/results/sites", nil, &sites)
	cells := 0
	for _, site := range sites.Sites {
		for i, latest := range site.Latest {
			if latest != nil {
				cells++
				if !at[place{site.ID, sites.Checklists[i].ID}] || !slices.Contains(audits, latest.ID) {
					a.t.Errorf("%s: the latest audits have one of %s in %s", name, sites.Checklists[i].Name, site.Name)
				}
			}
		}
	}
	if cells != len(at) {
		a.t.Errorf("%s: %d latest audits, want %d", name, cells, len(at))
	}
	var insights model.Insights
	a.send(cookie, "GET", "/api/results/insights?period=quarter", nil, &insights)
	if insights.Summary.This.Audits != len(audits) {
		a.t.Errorf("%s: insights are of %d audits, want %d", name, insights.Summary.This.Audits, len(audits))
	}
	var want []string
	for photo, audit := range a.photos {
		in := slices.Contains(audits, audit)
		if in {
			want = append(want, photo)
		}
		if got := a.send(cookie, "GET", "/api/photos/"+photo+"/file", nil, nil).StatusCode; (got == 200) != in || got != 200 && got != 404 {
			a.t.Errorf("%s: a photo of %+v is %d", name, a.audits[audit], got)
		}
	}
	list, all := a.app.photos(cookie, ""), model.PhotoIDs{}
	a.send(cookie, "GET", "/api/photos/ids", nil, &all)
	if !slices.Equal(sorted(idsOf(list)), sorted(want)) || !slices.Equal(all.IDs, idsOf(list)) || !list.Limited {
		a.t.Errorf("%s: %d photos, want %d", name, len(list.Photos), len(want))
	}
	for _, path := range paths {
		text := body(a.t, a.send(cookie, "GET", path, nil, nil))
		for _, site := range outside {
			if strings.Contains(text, site) || strings.Contains(text, a.text(`SELECT name FROM sites WHERE id = ?`, site)) {
				a.t.Errorf("%s: %s names a site that they do not see", name, path)
			}
		}
	}
	// Asked about a site or a person outside, the answer is the one for something that does not exist.
	for _, path := range []string{"/api/results/trends?period=year&", "/api/results/questions/" + a.opening + "/" + question + "?period=year&", "/api/photos?", "/api/photos/ids?"} {
		none := body(a.t, a.send(cookie, "GET", path+"site="+testkit.NewID(), nil, nil))
		for _, site := range outside {
			if got := body(a.t, a.send(cookie, "GET", path+"site="+site, nil, nil)); got != none {
				a.t.Errorf("%s: %s says %s about a site that they do not see, and %s about none", name, path, got, none)
			}
		}
	}
}

// A list, its counts, its export and its single things say the same about somebody who has access to a part of it all.
func TestAPartOfEverything(t *testing.T) {
	t.Parallel()
	a := newScoped(t)
	type somebody struct {
		name       string
		role       model.RoleType
		where      where
		make       func(id string)
		covers     func(place) bool
		sites      []string
		checklists []string
		nobody     bool
	}
	all := []string{a.opening, a.zone}
	for _, who := range []somebody{
		{name: "Site", role: model.RoleTypeAuditor, where: where{site: a.mill}, covers: func(p place) bool { return p.site == a.mill }, sites: []string{a.mill}, checklists: all},
		{name: "Department", role: model.RoleTypeAdmin, where: where{department: a.bakery}, covers: func(p place) bool { return p.site == a.mill }, sites: []string{a.mill}, checklists: all},
		{name: "Checklist", role: model.RoleTypeAdmin, where: where{checklist: a.zone}, covers: func(p place) bool { return p.checklist == a.zone }, sites: []string{a.mill, a.harbour, a.kiosk}, checklists: []string{a.zone}},
		{name: "Both", role: model.RoleTypeAdmin, where: where{department: a.bakery}, make: func(id string) {
			a.exec(`DELETE FROM access_rule_places WHERE department_id = ?`, a.bakery)
			a.exec(`UPDATE access_rules SET archived_at = '' WHERE name = 'Rule of Both'`)
			a.exec(`DELETE FROM role_access_rules WHERE rule_id = (SELECT id FROM access_rules WHERE name = 'Rule of Both')`)
			a.rule(id, []string{a.mill}, []string{a.opening})
			a.rule(id, []string{a.kiosk}, []string{a.zone})
		}, covers: func(p place) bool { return p == place{a.mill, a.opening} || p == place{a.kiosk, a.zone} }, sites: []string{a.mill, a.kiosk}, checklists: all},
		{name: "Nowhere", nobody: true, covers: func(place) bool { return false }},
	} {
		id, cookie := a.person(who.name, who.role, who.where)
		if who.make != nil {
			who.make(id)
		}
		admin := who.role == model.RoleTypeAdmin
		// One audit of their own is where they have no access any more.
		own := a.done(a.owner, place{a.harbour, a.opening})
		a.exec(`UPDATE audits SET created_by = ?1, auditor_id = ?1 WHERE id = ?2`, id, own)
		a.exec(`UPDATE actions SET given_by = ? WHERE audit_id = ?`, id, own)
		fixes := a.text(`SELECT id FROM actions WHERE audit_id <> ? AND audit_id IN (SELECT id FROM audits WHERE site_id = ? AND created_by <> ?) ORDER BY id LIMIT 1`, own, a.harbour, id)
		a.exec(`UPDATE actions SET fixer_user_id = ?, fixer_email = NULL WHERE id = ?`, id, fixes)

		var seen, seenDone, acts []string
		for audit, at := range a.audits {
			if audit == own || who.covers(at) {
				seen = append(seen, audit)
				if a.finished[audit] {
					seenDone = append(seenDone, audit)
				}
			}
		}
		for action, audit := range a.actions {
			if audit == own || action == fixes || admin && who.covers(a.audits[audit]) {
				acts = append(acts, action)
			}
		}

		// Reports.
		for _, filter := range []struct {
			query string
			want  []string
		}{{"?page=0", seen}, {"?status=finished", seenDone}} {
			var list model.AuditList
			a.send(cookie, "GET", "/api/audits"+filter.query, nil, &list)
			var ids []string
			for _, row := range list.Audits {
				ids = append(ids, row.ID)
			}
			if !slices.Equal(sorted(ids), sorted(filter.want)) {
				t.Errorf("%s: %s has %d reports, want %d", who.name, filter.query, len(ids), len(filter.want))
			}
			if list.All != len(seen) || list.Finished != len(seenDone) || list.InProgress != len(seen)-len(seenDone) {
				t.Errorf("%s: %s counts %d, %d and %d, want %d with %d finished", who.name, filter.query, list.All, list.Finished, list.InProgress, len(seen), len(seenDone))
			}
		}
		for audit := range a.audits {
			if got := a.send(cookie, "GET", "/api/audits/"+audit, nil, nil).StatusCode; (got == 200) != slices.Contains(seen, audit) || got != 200 && got != 404 {
				t.Errorf("%s: a report at %+v is %d", who.name, a.audits[audit], got)
			}
			if a.finished[audit] {
				if got := a.send(cookie, "GET", "/api/audits/"+audit+"/sends", nil, nil).StatusCode; (got == 200) != slices.Contains(seen, audit) {
					t.Errorf("%s: the emails of a report at %+v are %d", who.name, a.audits[audit], got)
				}
			}
		}
		// The photo at the question of an action goes with the action.
		theirs := a.text(`SELECT f.id FROM files f JOIN actions x ON x.audit_id = f.audit_id AND x.question_id = f.question_id WHERE x.id = ?`, fixes)
		for photo, audit := range a.photos {
			if got := a.send(cookie, "GET", "/api/files/"+photo+"/thumb", nil, nil).StatusCode; (got == 200) != (slices.Contains(seen, audit) || photo == theirs) {
				t.Errorf("%s: a photo at %+v is %d", who.name, a.audits[audit], got)
			}
		}

		// Results are of what they have access to. One audit of their own elsewhere is in no figure.
		a.sameResults(who.name, cookie, who.covers, !who.nobody)

		// Actions.
		var actions model.ActionList
		a.send(cookie, "GET", "/api/actions?tab=all", nil, &actions)
		var ids []string
		for _, row := range actions.Actions {
			ids = append(ids, row.ID)
		}
		c := actions.Counts
		if !slices.Equal(sorted(ids), sorted(acts)) || c.Overdue+c.Open+c.Waiting+c.Done != len(acts) {
			t.Errorf("%s: %d actions and the counts %+v, want %d", who.name, len(ids), c, len(acts))
		}
		if rows := strings.Count(body(t, a.send(cookie, "GET", "/api/actions/export?tab=all&type=csv", nil, nil)), "Mend it"); rows != len(acts) {
			t.Errorf("%s: the export has %d actions, want %d", who.name, rows, len(acts))
		}
		var choices model.ActionChoices
		a.send(cookie, "GET", "/api/actions/choices", nil, &choices)
		var at []string
		for _, action := range acts {
			at = append(at, a.audits[a.actions[action]].site)
		}
		slices.Sort(at)
		var offered []string
		for _, site := range choices.Sites {
			offered = append(offered, site.ID)
		}
		if !slices.Equal(sorted(offered), slices.Compact(at)) {
			t.Errorf("%s: %d sites to filter actions by, want %d", who.name, len(offered), len(slices.Compact(at)))
		}
		for action := range a.actions {
			if got := a.send(cookie, "GET", "/api/actions/"+action, nil, nil).StatusCode; (got == 200) != slices.Contains(acts, action) || got != 200 && got != 404 {
				t.Errorf("%s: an action at %+v is %d", who.name, a.audits[a.actions[action]], got)
			}
		}
		if admin {
			var question model.ReminderQuestion
			a.send(cookie, "POST", "/api/actions/reminder", model.ReminderAsk{Actions: slices.Collect(maps.Keys(a.actions))}, &question)
			if question.New.Actions+question.NoAddress != len(acts) || question.Gone != len(a.actions)-len(acts) {
				t.Errorf("%s: a reminder about everything is %+v, want %d of %d", who.name, question, len(acts), len(a.actions))
			}
		}

		// What a phone starts with, and the pages to set up.
		boot := a.boot(cookie)
		var sites, checklists []string
		for _, one := range boot.Sites {
			sites = append(sites, one.ID)
		}
		for _, one := range boot.Checklists {
			if one.ID == a.opening || one.ID == a.zone {
				checklists = append(checklists, one.ID)
			}
		}
		if !slices.Equal(sorted(sites), sorted(who.sites)) || !slices.Equal(sorted(checklists), sorted(who.checklists)) {
			t.Errorf("%s: a phone starts with %d sites and %d of the checklists", who.name, len(sites), len(checklists))
		}
		if slices.ContainsFunc(boot.SiteRecipients, func(r model.SiteRecipient) bool { return !slices.Contains(who.sites, r.SiteID) }) {
			t.Errorf("%s: a phone knows who gets reports of other sites", who.name)
		}
		if !admin {
			continue
		}
		var setUp model.SiteList
		a.send(cookie, "GET", "/api/setup/sites", nil, &setUp)
		if setUp.Total != len(who.sites) || len(setUp.Sites) != len(who.sites) {
			t.Errorf("%s: %d sites of %d to set up, want %d", who.name, len(setUp.Sites), setUp.Total, len(who.sites))
		}
		var start model.Start
		a.send(cookie, "GET", "/api/setup/start", nil, &start)
		if start.Sites.Count != len(who.sites) {
			t.Errorf("%s: the first steps count %d sites", who.name, start.Sites.Count)
		}

		// A schedule is shown with one site that is covered, and changed only with all of them.
		var list model.ScheduleList
		a.send(cookie, "GET", "/api/schedules", nil, &list)
		shown := 0
		for schedule, at := range a.schedules {
			checklist := a.opening
			if len(at) > 1 {
				checklist = a.zone
			}
			covered := 0
			for _, site := range at {
				if who.covers(place{site, checklist}) {
					covered++
				}
			}
			if covered > 0 {
				shown++
			}
			r := a.send(cookie, "GET", "/api/schedules/"+schedule, nil, nil)
			if (r.StatusCode == 200) != (covered > 0) || r.StatusCode != 200 && r.StatusCode != 404 {
				t.Errorf("%s: a schedule with %d of %d sites is %d", who.name, covered, len(at), r.StatusCode)
			}
			stop := model.ScheduleStop{From: "2027-02-01", Rev: 99}
			want := map[bool]int{true: 409, false: 403}[covered == len(at)]
			if covered == 0 {
				want = 404
			}
			if got := a.send(cookie, "PUT", "/api/schedules/"+schedule+"/stopped", stop, nil).StatusCode; got != want {
				t.Errorf("%s: stopping a schedule with %d of %d sites is %d, want %d", who.name, covered, len(at), got, want)
			}
		}
		if list.Total != shown || len(list.Schedules) != shown {
			t.Errorf("%s: %d schedules of %d, want %d", who.name, len(list.Schedules), list.Total, shown)
		}
		var week model.ScheduleWeek
		a.send(cookie, "GET", "/api/schedule/week?from=2027-01-11", nil, &week)
		days := 0
		for _, site := range week.Sites {
			days += len(site.Entries)
		}
		covered := 0
		for schedule, at := range a.schedules {
			for _, site := range at {
				if checklist := a.text(`SELECT checklist_id FROM schedule_versions WHERE schedule_id = ? LIMIT 1`, schedule); who.covers(place{site, checklist}) {
					covered += 7
				}
			}
		}
		if days != covered || week.Total != len(week.Sites) {
			t.Errorf("%s: %d audits in the week, want %d", who.name, days, covered)
		}
	}

	// Searching finds nothing outside, and doesn't say that there is something.
	_, cookie := a.person("Searcher", model.RoleTypeAdmin, where{department: a.bakery})
	for _, path := range []string{"/api/audits?search=", "/api/actions?tab=all&search=", "/api/setup/sites?search=", "/api/schedules?search=", "/api/schedule/week?from=2027-01-11&search=", "/api/results/trends?period=year&words="} {
		if one, other := body(t, a.send(cookie, "GET", path+"Harbour", nil, nil)), body(t, a.send(cookie, "GET", path+"Nowhere+at+all", nil, nil)); one != other {
			t.Errorf("%s says %s, and %s for a word that is nowhere", path, one, other)
		}
	}
}

// A new audit is taken where somebody has access, or had it when they started it.
func TestStartedBeforeTheChange(t *testing.T) {
	t.Parallel()
	a := newScoped(t)
	id, cookie := a.person("Noor", model.RoleTypeAuditor, where{})
	send := func(site, checklist string, at time.Time, occurrence string) (string, *http.Response) {
		audit := testkit.NewID()
		return audit, a.send(cookie, "PUT", "/api/audits/"+audit, model.AuditDetails{
			ChecklistVersionID: a.text(`SELECT current_version_id FROM checklists WHERE id = ?`, checklist), SiteID: site, AuditorID: id, Date: "2027-01-11", StartedAt: db.Time(at), OccurrenceID: occurrence, Rev: 1,
		}, nil)
	}
	narrow := func(change func(*model.SavePerson)) {
		p := a.as(a.owner, id)
		change(&p)
		a.send(a.owner, "PUT", "/api/people/"+id, p, &model.PersonRow{})
	}
	outside := func(field string, r *http.Response) {
		t.Helper()
		if e := refused(t, r, 422, "invalid_fields"); len(e.Fields) != 1 || !strings.HasPrefix(e.Fields[field], "You do not have access to this ") {
			t.Errorf("it says %+v", e)
		}
	}
	before := a.clock()
	mine, r := send(a.harbour, a.opening, before, "")
	if r.StatusCode != 200 {
		t.Fatal(body(t, r))
	}
	a.wait(time.Hour)
	narrow(func(p *model.SavePerson) { p.SiteIDs = []string{a.mill} })
	a.wait(time.Hour)
	if _, r := send(a.harbour, a.opening, before, ""); r.StatusCode != 200 {
		t.Errorf("one that was started before is %d", r.StatusCode)
	}
	_, r = send(a.harbour, a.opening, a.clock(), "")
	outside("siteId", r)
	_, r = send(testkit.NewID(), a.opening, a.clock(), "")
	if refused(t, r, 422, "invalid_fields").Fields["siteId"] == "" {
		t.Error("a site that is not there")
	}
	if _, r := send(a.mill, a.opening, a.clock(), ""); r.StatusCode != 200 {
		t.Errorf("one at their site is %d", r.StatusCode)
	}
	answer := func(want int) {
		t.Helper()
		question := a.boot(a.owner).Checklists[2]
		content := a.text(`SELECT json_extract(content, '$.sections[0].groups[0].questions[0].id') || ' ' || json_extract(content, '$.sections[0].groups[0].questions[0].answers[0].id') FROM checklist_versions WHERE id = ?`, question.VersionID)
		q, value, _ := strings.Cut(content, " ")
		if got := a.send(cookie, "PUT", "/api/audits/"+mine+"/answers/"+q, model.AnswerChange{Value: value, Rev: int(a.clock().Unix())}, nil).StatusCode; got != want {
			t.Errorf("an answer is %d, want %d", got, want)
		}
	}
	answer(200)

	// The checklist goes too, later on, and then the app altogether.
	narrow(func(p *model.SavePerson) { p.ChecklistIDs = []string{a.zone} })
	between := a.clock()
	a.wait(time.Hour)
	_, r = send(a.mill, a.opening, a.clock(), "")
	outside("checklistVersionId", r)
	if _, r := send(a.mill, a.opening, between.Add(-time.Minute), ""); r.StatusCode != 200 {
		t.Errorf("one with the checklist of before is %d", r.StatusCode)
	}
	narrow(func(p *model.SavePerson) { p.Parts = []model.Part{model.PartResults} })
	a.wait(time.Hour)
	_, r = send(a.mill, a.zone, a.clock(), "")
	refused(t, r, 403, "not_allowed")
	if got := a.send(cookie, "GET", "/api/audits/"+mine, nil, nil).StatusCode; got != 200 {
		t.Errorf("their own audit is %d", got)
	}
	answer(200)

	// 30 days later nothing more is taken of what was allowed then.
	a.wait(30 * 24 * time.Hour)
	answer(403)
	narrow(func(p *model.SavePerson) { p.Parts, p.ChecklistIDs = model.Parts, nil })
	answer(422)
	narrow(func(p *model.SavePerson) { p.SiteIDs = nil })
	answer(200)
}

// Somebody who is on a schedule can do its audits, also where they have no access otherwise.
func TestAPlanIsARight(t *testing.T) {
	t.Parallel()
	a := newScoped(t)
	id, cookie := a.person("Noor", model.RoleTypeAuditor, where{site: a.mill})
	schedule, _ := a.planned(a.owner, func(c *model.ScheduleChange) {
		c.ChecklistID, c.SiteIDs, c.PeopleIDs = a.zone, []string{a.kiosk}, []string{id}
		c.FinishBy = "16:00"
	})
	occurrence := a.text(`SELECT id FROM occurrences WHERE schedule_id = ? AND day = '2027-01-11'`, schedule)
	boot := a.boot(cookie)
	if len(boot.Occurrences) != 15 {
		t.Fatalf("%d planned audits", len(boot.Occurrences))
	}
	var elsewhere []string
	for _, site := range boot.Sites {
		if site.Elsewhere {
			elsewhere = append(elsewhere, site.ID)
		}
	}
	if !slices.Equal(elsewhere, []string{a.kiosk}) || len(boot.Sites) != 2 {
		t.Errorf("the phone knows %+v", boot.Sites)
	}
	send := func(occurrence string) *http.Response {
		return a.send(cookie, "PUT", "/api/audits/"+testkit.NewID(), model.AuditDetails{
			ChecklistVersionID: a.text(`SELECT current_version_id FROM checklists WHERE id = ?`, a.zone), SiteID: a.kiosk, AuditorID: id, Date: "2027-01-11", StartedAt: db.Time(a.clock()), OccurrenceID: occurrence, Rev: 1,
		}, nil)
	}
	if r := send(occurrence); r.StatusCode != 200 {
		t.Errorf("the planned one is %s", body(t, r))
	}
	refused(t, send(""), 422, "invalid_fields")
	for other, sites := range a.schedules {
		if len(sites) == 3 {
			refused(t, send(a.text(`SELECT id FROM occurrences WHERE schedule_id = ? AND site_id = ? LIMIT 1`, other, a.kiosk)), 422, "invalid_fields")
		}
	}
	// Somebody without the app is there as somebody who is disabled.
	p := a.as(a.owner, id)
	p.Parts = []model.Part{model.PartResults}
	a.send(a.owner, "PUT", "/api/people/"+id, p, &model.PersonRow{})
	if n := len(a.boot(cookie).Occurrences); n != 0 {
		t.Errorf("%d planned audits without the app", n)
	}
	var view model.ScheduleView
	a.send(a.owner, "GET", "/api/schedules/"+schedule, nil, &view)
	if fmt.Sprint(view.Gone) != fmt.Sprint(map[string]string{id: "Noor"}) {
		t.Errorf("the schedule says %v", view.Gone)
	}
}
