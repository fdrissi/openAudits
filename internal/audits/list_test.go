package audits_test

import (
	"database/sql"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// listed is one audit of the test, with what it can be found by.
type listed struct {
	id, date, zone                                                  string
	departmentID, siteID, siteName, checklistID, auditorID, auditor string
	status                                                          model.AuditStatus
	result                                                          model.Result
	archived                                                        bool
	shift, contract                                                 string
}

// The extra fields of these audits. Every fourth one has neither of them, and some have them empty.
var shiftField, contractField = testkit.NewID(), testkit.NewID()

// many adds audits at sites in three time zones, of two checklists, by three people, in every state.
func many(k *kit) (all []listed, departments, sites, lists, people []string) {
	k.t.Helper()
	content := model.Content{Sections: []model.Section{{ID: "s", Name: "Room", Groups: []model.Group{{ID: "g", Questions: []model.Question{
		{ID: "plain", Text: "Doors closed", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: answers("good", "bad")},
	}}}}}}
	if err := checklists.Add(k.t.Context(), k.db.Write, k.company, "Fire Übung", content, testkit.Start); err != nil {
		k.t.Fatal(err)
	}
	zones, siteNames := []string{"Pacific/Honolulu", "Europe/London", "Pacific/Auckland"}, []string{"Hilo", "Old Mill", "Queen Street"}
	for i, name := range []string{"North", "South"} {
		departments = append(departments, testkit.NewID())
		k.exec(`INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES (?, ?, ?, fold(?), '', '')`, departments[i], k.company, name, name)
	}
	for i, zone := range zones {
		sites = append(sites, testkit.NewID())
		k.exec(`INSERT INTO sites (id, company_id, department_id, name, name_key, code, address, time_zone, created_at, updated_at) VALUES (?, ?, ?, ?, fold(?), ?, '1 Quay', ?, '', '')`,
			sites[i], k.company, departments[i%2], siteNames[i], siteNames[i], "Z"+zone[8:], zone)
	}
	versions, checklistNames := []string{k.version, ""}, []string{"Rules", "Fire Übung"}
	k.get(`SELECT current_version_id FROM checklists WHERE name = 'Fire Übung'`, &versions[1])
	for _, version := range versions {
		var id string
		k.get(`SELECT checklist_id FROM checklist_versions WHERE id = ?`, &id, version)
		lists = append(lists, id)
	}
	k.field(shiftField, 1, model.ExtraFieldDetails{Label: "Shift", Type: model.FieldTypeList, Choices: []string{"Early", "Late"}, InList: true})
	k.field(contractField, 1, model.ExtraFieldDetails{Label: "Contract", Type: model.FieldTypeText, InList: true})
	names := []string{"Amara Osei", "Tom Lindqvist", "Joel Marsh"}
	for _, name := range names {
		var id string
		k.get(`SELECT id FROM users WHERE trim(first_name || ' ' || last_name) = ?`, &id, name)
		people = append(people, id)
	}
	states := []model.AuditStatus{model.AuditStatusInProgress, model.AuditStatusWaiting, model.AuditStatusFinished, model.AuditStatusSentBack, model.AuditStatusFinished}
	results := []model.Result{model.ResultPassed, model.ResultFailed, model.ResultNone}
	err := k.db.Tx(k.t.Context(), func(tx *sql.Tx) error {
		for i := range 240 {
			site, list, person := i%3, i/3%2, i/5%3
			a := listed{
				id: testkit.NewID(), date: k.now.AddDate(0, 0, 1-i%14).Format(time.DateOnly), zone: zones[site], departmentID: departments[site%2], siteID: sites[site], siteName: siteNames[site] + " " + checklistNames[list],
				checklistID: lists[list], auditorID: people[person], auditor: names[person], status: states[i%5], result: results[i/7%3], archived: i%11 == 0 && i%5 != 0 && i%5 != 3,
			}
			if i%4 != 0 {
				a.shift, a.contract = []string{"Early", "Late", ""}[i%3], []string{"Number 12", "NÜMBER 7", ""}[i/2%3]
			}
			var archived any
			if a.archived {
				archived = db.Time(k.now)
			}
			if _, err := tx.ExecContext(k.t.Context(),
				`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, status, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, archived_at, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, 0, 0, 0, 0, '[]', '[]', ?, '', '')`,
				a.id, k.company, versions[list], a.siteID, a.auditorID, a.date, a.status, db.Time(testkit.Start.Add(time.Duration(i/4)*time.Minute)), a.result, archived); err != nil {
				return err
			}
			if i%4 != 0 {
				if _, err := tx.ExecContext(k.t.Context(), `INSERT INTO audit_fields (audit_id, field_id, version, value) VALUES (?1, ?2, 1, ?3), (?1, ?4, 1, ?5)`, a.id, shiftField, a.shift, contractField, a.contract); err != nil {
					return err
				}
			}
			all = append(all, a)
		}
		return nil
	})
	if err != nil {
		k.t.Fatal(err)
	}
	return all, departments, sites, lists, people
}

// matching is what a filter means, said once more in a slow way.
func (a listed) matching(f model.AuditFilter, now time.Time) bool {
	zone, err := time.LoadLocation(a.zone)
	if err != nil {
		panic(err)
	}
	failed := a.result == model.ResultFailed && (a.status == model.AuditStatusFinished || a.status == model.AuditStatusWaiting)
	passed := a.result != model.ResultFailed && (a.status == model.AuditStatusFinished || a.status == model.AuditStatusWaiting)
	same := func(wanted, has string) bool { return wanted == "" || wanted == has }
	found := true
	for _, word := range strings.Fields(strings.ToLower(f.Search)) {
		found = found && strings.Contains(strings.ToLower(a.siteName+" "+a.auditor), word)
	}
	if says, on := f.Fields[shiftField]; on {
		found = found && a.shift == says
	}
	if says, on := f.Fields[contractField]; on {
		found = found && strings.Contains(strings.ToLower(a.contract), strings.ToLower(says))
	}
	return found && a.archived == f.Archived &&
		(f.Days == 0 || a.date >= now.In(zone).AddDate(0, 0, 1-f.Days).Format(time.DateOnly)) &&
		(f.From == "" || a.date >= f.From) && (f.To == "" || a.date <= f.To) &&
		same(f.DepartmentID, a.departmentID) && same(f.SiteID, a.siteID) && same(f.ChecklistID, a.checklistID) && same(f.AuditorID, a.auditorID) &&
		same(string(f.Status), string(a.status)) &&
		(f.Result == "" || f.Result == model.AuditResultFailed && failed || f.Result == model.AuditResultNotFailed && passed)
}

// Every filter alone and with every other one, for the owner and for two people who see less. The count, the pages and
// "select all" have to be the same.
func TestFilters(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	all, departments, sites, lists, people := many(k)
	day := func(back int) string { return k.now.AddDate(0, 0, -back).Format(time.DateOnly) }
	alone := []model.AuditFilter{
		{}, {Search: "mill amara"}, {Search: "ÜBUNG"}, {Search: "no such word"}, {Days: 1}, {Days: 7}, {From: day(4)}, {To: day(9)}, {From: day(6), To: day(3)}, {From: day(2), To: day(5)},
		{DepartmentID: departments[0]}, {SiteID: sites[2]}, {ChecklistID: lists[1]}, {AuditorID: people[1]}, {AuditorID: k.other.Person},
		{Status: model.AuditStatusFinished}, {Status: model.AuditStatusWaiting}, {Status: model.AuditStatusSentBack}, {Status: model.AuditStatusInProgress},
		{Result: model.AuditResultFailed}, {Result: model.AuditResultNotFailed}, {Archived: true},
		{Fields: map[string]string{shiftField: "Late"}}, {Fields: map[string]string{contractField: "nümber"}}, {Fields: map[string]string{shiftField: "Early", contractField: "12"}},
	}
	k.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, people[1])
	k.exec(`DELETE FROM user_places WHERE user_id IN (?, ?)`, people[1], people[2])
	k.exec(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, people[1], sites[0])
	k.exec(`INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, people[2], lists[1])
	sees := map[string]func(listed) bool{
		people[0]: func(listed) bool { return true },
		people[1]: func(a listed) bool { return a.siteID == sites[0] || a.auditorID == people[1] },
		people[2]: func(a listed) bool { return a.checklistID == lists[1] || a.auditorID == people[2] },
	}
	check := func(who access.Person, f model.AuditFilter) {
		var want []string
		counts := map[model.AuditStatus]int{}
		whole := 0
		for _, a := range all {
			if !sees[who.ID](a) {
				continue
			}
			any := f
			any.Status = ""
			if a.matching(any, k.now) {
				counts[a.status]++
				whole++
			}
			if a.matching(f, k.now) {
				want = append(want, a.id)
			}
		}
		var rows []string
		for after := ""; ; {
			list, err := k.audits.List(t.Context(), who, f, after)
			if err != nil {
				t.Errorf("%+v: %v", f, err)
				return
			}
			if list.All != whole || list.InProgress != counts[model.AuditStatusInProgress] || list.Waiting != counts[model.AuditStatusWaiting] || list.SentBack != counts[model.AuditStatusSentBack] || list.Finished != counts[model.AuditStatusFinished] {
				t.Errorf("%+v: the counts are %d, %d, %d, %d and %d, want %d and %v", f, list.All, list.InProgress, list.Waiting, list.SentBack, list.Finished, whole, counts)
			}
			for _, row := range list.Audits {
				rows = append(rows, row.ID)
			}
			if after = list.Next; after == "" {
				break
			}
		}
		ids, err := k.audits.IDs(t.Context(), who, f)
		if err != nil {
			t.Errorf("%+v: %v", f, err)
			return
		}
		if !slices.Equal(rows, ids.IDs) || ids.Total != len(rows) {
			t.Errorf("%+v: select all has %d of %d, the pages %d", f, len(ids.IDs), ids.Total, len(rows))
		}
		slices.Sort(want)
		slices.Sort(rows)
		if !slices.Equal(rows, want) {
			t.Errorf("%+v for %s: %d audits, want %d", f, who.ID, len(rows), len(want))
		}
	}
	// Two that set the same are one filter, which is looked at once.
	pairs := map[string]model.AuditFilter{}
	for i, one := range alone {
		for _, two := range alone[i:] {
			f := together(one, two)
			pairs[fmt.Sprintf("%+v", f)] = f
		}
	}
	// The day in Honolulu is one behind, and then the one in Auckland is one ahead.
	for clock, who := range map[string][]string{"2027-01-11T05:00:00Z": people[:1], "2027-01-11T11:30:00Z": people} {
		k.now, _ = time.Parse(time.RFC3339, clock)
		for _, id := range who {
			who := k.who(id)
			var workers sync.WaitGroup
			filters := make(chan model.AuditFilter)
			for range runtime.NumCPU() {
				workers.Go(func() {
					for f := range filters {
						check(who, f)
					}
				})
			}
			for _, f := range pairs {
				filters <- f
			}
			close(filters)
			workers.Wait()
		}
	}
	choices, err := k.audits.Choices(t.Context(), k.who(people[1]))
	if err != nil || len(choices.Sites) != 3 || len(choices.Checklists) != 2 || len(choices.Auditors) != 3 {
		t.Errorf("the choices are %+v, %v", choices, err)
	}
	if len(choices.Fields) != 2 || choices.Fields[0].ID != shiftField || !slices.Equal(choices.Fields[0].Choices, []string{"Early", "Late"}) || choices.Fields[1].Label != "Contract" {
		t.Errorf("the extra fields to choose from are %+v", choices.Fields)
	}
	if choices, err = k.audits.Choices(t.Context(), k.who(people[2])); err != nil || len(choices.Sites) != 3 || len(choices.Checklists) != 2 {
		t.Errorf("the choices of Joel are %+v, %v", choices, err)
	}
}

// together is both filters. What both of them set is the second one's.
func together(a, b model.AuditFilter) model.AuditFilter {
	into, from := reflect.ValueOf(&a).Elem(), reflect.ValueOf(b)
	for i := range from.NumField() {
		if !from.Field(i).IsZero() {
			into.Field(i).Set(from.Field(i))
		}
	}
	return a
}

// Audits that come in while somebody goes from page to page push nothing onto the next page and hide nothing.
func TestPagesWhileAuditsArrive(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	all, _, _, _, _ := many(k)
	seen, after := map[string]int{}, ""
	for page := 0; page == 0 || after != ""; page++ {
		list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{}, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range list.Audits {
			seen[row.ID]++
		}
		after = list.Next
		for i := range 7 {
			d := k.details(1)
			d.Date = "2027-01-11"
			d.StartedAt = db.Time(testkit.Start.Add(time.Duration(page*7+i) * time.Hour))
			if _, err := k.audits.Save(t.Context(), k.me(), testkit.NewID(), d); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, a := range all {
		if !a.archived && seen[a.id] != 1 {
			t.Fatalf("one of %s was seen %d times", a.date, seen[a.id])
		}
	}
	for id, times := range seen {
		if times != 1 {
			t.Errorf("%s was seen %d times", id, times)
		}
	}
	for _, mark := range []string{"x", "a|b", "a|b|c|d"} {
		if _, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{}, mark); err != audits.ErrNoPage {
			t.Errorf("%s: %v", fmt.Sprintf("%q", mark), err)
		}
	}
}
