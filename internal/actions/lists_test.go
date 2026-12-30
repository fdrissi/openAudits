package actions_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audit/internal/actions"
	"audit/internal/model"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

var tabs = []model.ActionTab{model.ActionTabOverdue, model.ActionTabOpen, model.ActionTabWaiting, model.ActionTabDone}

func (k *kit) list(who actions.Who, tab model.ActionTab, mine bool, from int) model.ActionList {
	k.t.Helper()
	list, err := k.actions.List(k.t.Context(), who, actions.Filter{Tab: tab, Mine: mine}, from)
	if err != nil {
		k.t.Fatal(err)
	}
	return list
}

// What a tab counts and what it lists is the same, for everybody, also over more than one page.
func TestListsAndCounts(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE actions SET priority_name = 'Medium'`)
	for n := range 130 {
		id := k.copyOf([]string{k.tomHas, k.outsideHas}[n%2], []model.ActionStatus{open, inProgress, waiting, closed}[n%4], true)
		k.exec(`UPDATE actions SET due_date = ?, given_by = ? WHERE id = ?`, fmt.Sprintf("2027-01-%02d", 1+n%20), []string{k.priya.ID, k.amara.ID, k.tom.ID}[n%3], id)
	}
	k.exec(`UPDATE actions SET archived_at = given_at WHERE rowid % 13 = 0`)
	for name, who := range map[string]actions.Who{"owner": k.amara, "fixer": k.tom, "giver": k.priya, "somebody else": k.joel} {
		for _, mine := range []bool{false, true} {
			for _, tab := range tabs {
				var rows []model.ActionRow
				var counts model.ActionCounts
				for from := 0; ; from += 50 {
					page := k.list(who, tab, mine, from)
					rows, counts = append(rows, page.Actions...), page.Counts
					if len(page.Actions) < 50 {
						break
					}
				}
				count := map[model.ActionTab]int{model.ActionTabOverdue: counts.Overdue, model.ActionTabOpen: counts.Open, model.ActionTabWaiting: counts.Waiting, model.ActionTabDone: counts.Done}[tab]
				if len(rows) != count {
					t.Errorf("%s, mine %t, %s: %d rows and a count of %d", name, mine, tab, len(rows), count)
				}
				seen := map[string]bool{}
				for _, a := range rows {
					fits := map[model.ActionTab]bool{
						model.ActionTabOverdue: (a.Status == open || a.Status == inProgress) && a.DueDate < "2027-01-11", model.ActionTabOpen: a.Status == open || a.Status == inProgress,
						model.ActionTabWaiting: a.Status == waiting, model.ActionTabDone: a.Status == closed,
					}[tab]
					if !fits || seen[a.ID] {
						t.Errorf("%s: %s is %s, due %s, twice %t", tab, a.ID, a.Status, a.DueDate, seen[a.ID])
					}
					if mine && a.FixerName != "Tom Lindqvist" || name == "giver" && a.GiverName != "Priya Nair" {
						t.Errorf("%s, mine %t: got one of %s from %s", name, mine, a.FixerName, a.GiverName)
					}
					seen[a.ID] = true
				}
				if (name == "owner") != (len(rows) > 0) && (name == "owner" && !mine || name == "somebody else") {
					t.Errorf("%s, mine %t, %s: %d rows", name, mine, tab, len(rows))
				}
			}
		}
	}
	var dates []string
	for _, a := range k.list(k.amara, model.ActionTabOpen, false, 0).Actions {
		dates = append(dates, a.DueDate)
	}
	if !slices.IsSorted(dates) {
		t.Errorf("not by due date: %v", dates)
	}
}

// Every filter alone, every two of them, and more of them with one of the search texts: the rows are those that a look at
// each action would choose, and each tab counts as many as it lists. The export has the same rows, looked at for every
// filter alone. It is just after midnight at one site, and just before at another.
func TestFilters(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE users SET time_zone = 'America/New_York' WHERE is_owner = 1 AND company_id = ?`, k.company)
	k.exec(`INSERT INTO fixers (id, company_id, name, name_key, email, created_at, updated_at) VALUES (?, ?, 'Éclair Repairs', 'éclair repairs', ?, '', '')`, testkit.NewID(), k.company, outside)
	type site struct{ id, name, zone, audit string }
	sites := []site{{name: "Harbour Street", zone: "Pacific/Auckland"}, {name: "ÉCOLE Kiosk", zone: "Europe/London"}, {name: "Mill Road", zone: ""}}
	for i := range sites {
		s := &sites[i]
		s.id, s.audit = testkit.NewID(), testkit.NewID()
		k.exec(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES (?1, ?2, ?3, fold(?3), ?4, '', '')`, s.id, k.company, "Our "+s.name, s.zone)
		k.exec(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
			SELECT ?, company_id, checklist_version_id, ?, auditor_id, audit_date, started_at, 1, 'none', 0, 0, 0, 0, '[]', '[]', created_at, updated_at FROM audits WHERE id = ?`, s.audit, s.id, k.audit)
	}
	priorities, texts := []string{"High", "Low", "As soon as you can"}, []string{"Fit a new SEAL", "Clean it 100%", "Say it to Tom"}
	k.exec(`UPDATE actions SET archived_at = given_at`)
	for n := range 240 {
		id := k.copyOf([]string{k.tomHas, k.outsideHas}[n%2], []model.ActionStatus{open, inProgress, waiting, closed}[n/2%4], true)
		k.exec(`UPDATE actions SET audit_id = ?, priority_name = ?, text = ?, due_date = ?, given_by = ? WHERE id = ?`, sites[n/8%3].audit, priorities[n/3%3], texts[n/5%3],
			fmt.Sprintf("2027-01-%d", 19+n/7%3), []string{k.priya.ID, k.tom.ID, k.amara.ID}[n%3], id)
		if n%4 == 1 {
			k.exec(`UPDATE actions SET fixer_email = NULL, fixer_user_id = ? WHERE id = ?`, k.priya.ID, id)
		}
	}
	k.exec(`UPDATE actions SET search_key = fold(question || char(10) || text)`)

	k.now = time.Date(2027, 1, 20, 11, 30, 0, 0, time.UTC)
	today := map[string]string{"Pacific/Auckland": "2027-01-21", "Europe/London": "2027-01-20", "America/New_York": "2027-01-20"}
	all := func(k *kit, who actions.Who, filter actions.Filter) (rows []model.ActionRow, counts model.ActionCounts) {
		for from := 0; ; from += 50 {
			page, err := k.actions.List(k.t.Context(), who, filter, from)
			if err != nil {
				k.t.Fatal(err)
			}
			rows, counts = append(rows, page.Actions...), page.Counts
			if len(page.Actions) < 50 {
				return rows, counts
			}
		}
	}
	fits := func(a model.ActionRow, who actions.Who, f actions.Filter) bool {
		toFix := a.Status == open || a.Status == inProgress
		tab := map[model.ActionTab]bool{model.ActionTabAll: true, model.ActionTabOpen: toFix, model.ActionTabOverdue: toFix && a.DueDate < today[a.TimeZone],
			model.ActionTabWaiting: a.Status == waiting, model.ActionTabDone: a.Status == closed}[f.Tab]
		words, found := strings.ToLower(strings.TrimSpace(f.Search)), false
		for _, text := range []string{a.Question, a.Text, a.SiteName, a.FixerName} {
			found = found || strings.Contains(strings.ToLower(text), words)
		}
		site := slices.IndexFunc(sites, func(s site) bool { return s.id == f.SiteID })
		fixer := map[string]string{"": a.FixerName, k.tom.ID: "Tom Lindqvist", k.priya.ID: "Priya Nair", outside: "Éclair Repairs"}[f.Fixer]
		return tab && found && (f.SiteID == "" || a.SiteName == "Our "+sites[site].name) && a.FixerName == fixer &&
			(f.Priority == "" || a.PriorityName == f.Priority) && (!f.Mine || a.FixerName == "Tom Lindqvist")
	}
	mines := map[bool][]bool{true: {false}, false: {false, true}}
	var listed atomic.Int64
	t.Run("each search", func(t *testing.T) {
		for _, who := range []actions.Who{k.amara, k.tom} {
			every, _ := all(k, who, actions.Filter{Tab: model.ActionTabAll})
			if want := map[bool]int{true: 240, false: 160}[who.IsOwner()]; len(every) != want {
				t.Fatalf("%s sees %d, want %d", who.Email, len(every), want)
			}
			for _, search := range []string{"", " seal ", "école", "ÉCLAIR", "tom", "0%", "%", "outside.example", "nobody has this"} {
				t.Run(who.Email+" "+search, func(t *testing.T) {
					t.Parallel()
					k := *k
					k.t = t
					for _, siteID := range []string{"", sites[0].id, sites[1].id} {
						for _, fixer := range []string{"", k.tom.ID, outside} {
							for _, priority := range []string{"", "High", "As soon as you can"} {
								for _, mine := range mines[who.IsOwner()] {
									set := 0
									for _, on := range []bool{search != "", siteID != "", fixer != "", priority != "", mine} {
										if on {
											set++
										}
									}
									if set > 2 && search != " seal " {
										continue
									}
									filter := actions.Filter{Mine: mine, Search: search, SiteID: siteID, Fixer: fixer, Priority: priority}
									for _, tab := range append(tabs, model.ActionTabAll) {
										filter.Tab = tab
										rows, counts := all(&k, who, filter)
										if count := map[model.ActionTab]int{model.ActionTabAll: counts.Open + counts.Waiting + counts.Done, model.ActionTabOverdue: counts.Overdue,
											model.ActionTabOpen: counts.Open, model.ActionTabWaiting: counts.Waiting, model.ActionTabDone: counts.Done}[tab]; count != len(rows) {
											t.Errorf("%+v: %d counted and %d listed", filter, count, len(rows))
										}
										var got, want []string
										for _, a := range rows {
											got = append(got, a.ID)
										}
										for _, a := range every {
											// The email is not in the row.
											if fits(a, who, filter) || search == "outside.example" && a.FixerName == "Éclair Repairs" && fits(a, who, actions.Filter{Tab: tab, Mine: mine, SiteID: siteID, Fixer: fixer, Priority: priority}) {
												want = append(want, a.ID)
											}
										}
										slices.Sort(got)
										slices.Sort(want)
										if !slices.Equal(got, want) {
											t.Errorf("%s, %+v: %d listed, want %d", who.Email, filter, len(got), len(want))
										}
										if len(rows) > 0 {
											listed.Add(1)
										}
										if set > 1 {
											continue
										}
										var shown, exported []string
										for _, a := range rows {
											shown = append(shown, fmt.Sprint(a.Text, a.SiteName, a.FixerName, a.PriorityName, a.DueDate, a.GiverName, a.ClosedOn))
										}
										for _, r := range k.export(who, filter, sheets.CSV)[1:] {
											exported = append(exported, fmt.Sprint(r[1], r[2], r[3], r[6], r[7], r[9], r[12]))
										}
										if !slices.Equal(exported, shown) {
											t.Errorf("%s, %+v: the export has %d rows that are not the %d of the list", who.Email, filter, len(exported), len(shown))
										}
									}
								}
							}
						}
					}
				})
			}
		}
	})
	if listed.Load() < 800 {
		t.Errorf("only %d of the lists have something in them", listed.Load())
	}

	choices, err := k.actions.Choices(t.Context(), k.amara)
	want := "[Our Harbour Street Our Mill Road Our ÉCOLE Kiosk] [Priya Nair Tom Lindqvist Éclair Repairs] [As soon as you can High Low]"
	names := func(of []model.NamedChoice) (names []string) {
		for _, choice := range of {
			names = append(names, choice.Name)
		}
		return names
	}
	if got := fmt.Sprint(names(choices.Sites), " ", names(choices.Fixers), " ", choices.Priorities); err != nil || got != want {
		t.Errorf("%s, %v, want %s", got, err, want)
	}
	if none, err := k.actions.Choices(t.Context(), k.joel); err != nil || len(none.Sites)+len(none.Fixers)+len(none.Priorities) != 0 {
		t.Errorf("somebody who sees no action gets %+v, %v", none, err)
	}
}

// Overdue starts at midnight at the site. A site without a time zone goes by that of the owner.
func TestOverdueAtMidnight(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE users SET time_zone = 'America/New_York' WHERE is_owner = 1 AND company_id = ?`, k.company)
	due := map[string]string{}
	for _, zone := range []string{"Pacific/Auckland", "Europe/London", ""} {
		site, audit := testkit.NewID(), testkit.NewID()
		k.exec(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES (?1, ?2, ?3, ?3, ?4, '', '')`, site, k.company, "site "+zone, zone)
		k.exec(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
			SELECT ?, company_id, checklist_version_id, ?, auditor_id, audit_date, started_at, 1, 'none', 0, 0, 0, 0, '[]', '[]', created_at, updated_at FROM audits WHERE id = ?`, audit, site, k.audit)
		id := k.copyOf(k.tomHas, open, false)
		k.exec(`UPDATE actions SET audit_id = ?, due_date = '2027-01-20' WHERE id = ?`, audit, id)
		due[id] = zone
	}
	for _, tt := range []struct {
		now  time.Time
		want string
	}{
		{time.Date(2027, 1, 20, 10, 59, 59, 0, time.UTC), ""},
		{time.Date(2027, 1, 20, 11, 0, 0, 0, time.UTC), "Pacific/Auckland"},
		{time.Date(2027, 1, 20, 23, 59, 59, 0, time.UTC), "Pacific/Auckland"},
		{time.Date(2027, 1, 21, 0, 0, 0, 0, time.UTC), "Europe/London, Pacific/Auckland"},
		{time.Date(2027, 1, 21, 4, 59, 59, 0, time.UTC), "Europe/London, Pacific/Auckland"},
		{time.Date(2027, 1, 21, 5, 0, 0, 0, time.UTC), ", Europe/London, Pacific/Auckland"},
	} {
		k.now = tt.now
		list := k.list(k.amara, model.ActionTabOverdue, false, 0)
		var got []string
		for _, a := range list.Actions {
			if zone, ours := due[a.ID]; ours {
				got = append(got, zone)
				if want := map[string]string{"": "America/New_York"}[zone]; a.TimeZone != zone+want {
					t.Errorf("%q has time zone %s", zone, a.TimeZone)
				}
			}
		}
		slices.Sort(got)
		if strings.Join(got, ", ") != tt.want || list.Counts.Overdue != len(list.Actions) {
			t.Errorf("%s: overdue at %q, want %q; %d counted and %d listed", tt.now, got, tt.want, list.Counts.Overdue, len(list.Actions))
		}
	}
}

// What a phone keeps for when it is offline: the open ones of this person, with everything the page shows.
func TestMine(t *testing.T) {
	k := newKit(t)
	k.copyOf(k.tomHas, closed, false)
	k.copyOf(k.outsideHas, open, false)
	waits := k.copyOf(k.tomHas, waiting, true)
	k.take(k.tom, k.tomHas, model.ActionStepAskTime, nil)
	mine, err := k.actions.Mine(t.Context(), k.tom)
	if err != nil || len(mine) != 2 {
		t.Fatalf("%d, %v", len(mine), err)
	}
	for _, a := range mine {
		one, err := k.actions.Get(t.Context(), k.tom, a.ID)
		if err != nil || fmt.Sprintf("%+v", a.Events) != fmt.Sprintf("%+v", one.Events) || (a.Request == nil) != (a.ID == waits) || a.Rev != one.Rev {
			t.Errorf("%+v\nis not\n%+v, %v", a, one, err)
		}
	}
	if none, err := k.actions.Mine(t.Context(), k.amara); err != nil || len(none) != 0 {
		t.Errorf("the owner has %d, %v", len(none), err)
	}
	for range 505 {
		k.copyOf(k.tomHas, open, false)
	}
	if mine, err = k.actions.Mine(t.Context(), k.tom); err != nil || len(mine) != 500 {
		t.Errorf("%d, %v", len(mine), err)
	}
}

// What the page of a report says next to what was signed.
func TestFixed(t *testing.T) {
	k := newKit(t)
	fixed := func(who actions.Who) string {
		t.Helper()
		found, err := k.actions.Fixed(t.Context(), who, k.audit)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range found {
			photos := []string{}
			for _, p := range f.Photos {
				photos = append(photos, p.ID)
			}
			out = append(out, fmt.Sprint(map[string]string{k.tomHas: "tom", k.outsideHas: "outside"}[f.ActionID], " ", f.On, " ", f.Waiting, " ", photos))
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	signed, err := k.audits.Report(t.Context(), k.amara.Person, k.audit)
	if err != nil {
		t.Fatal(err)
	}
	k.exec(`UPDATE actions SET approval_required = 1 WHERE id = ?`, k.tomHas)
	if got := fixed(k.amara); got != "" {
		t.Errorf("before anything: %s", got)
	}
	k.take(k.tom, k.tomHas, model.ActionStepStart, nil)
	first, comment := k.photo(k.tom, k.tomHas), k.photo(k.tom, k.tomHas)
	k.take(k.tom, k.tomHas, model.ActionStepComment, func(c *model.ActionChange) { c.Photos = []string{comment} })
	k.take(k.tom, k.tomHas, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = []string{first} })
	if got, want := fixed(k.amara), "tom 2027-01-11 true ["+first+"]"; got != want {
		t.Errorf("waiting: %s, want %s", got, want)
	}
	k.take(k.amara, k.tomHas, model.ActionStepSendBack, nil)
	if got := fixed(k.amara); got != "" {
		t.Errorf("sent back: %s", got)
	}
	again := func(photos ...string) {
		t.Helper()
		rev := k.count(`SELECT rev FROM actions WHERE id = '` + k.tomHas + `'`)
		if _, err := k.actions.Change(t.Context(), k.tom, k.tomHas, testkit.NewID(), k.change(rev, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = photos })); err != nil {
			t.Fatal(err)
		}
	}
	again()
	if got, want := fixed(k.amara), "tom 2027-01-11 true ["+first+"]"; got != want {
		t.Errorf("fixed again without a new photo: %s, want %s", got, want)
	}
	k.take(k.amara, k.tomHas, model.ActionStepSendBack, nil)
	later := k.photo(k.tom, k.tomHas)
	k.take(k.tom, k.tomHas, model.ActionStepComment, func(c *model.ActionChange) { c.Photos = []string{later} })
	again()
	k.take(k.tom, k.tomHas, model.ActionStepComment, func(c *model.ActionChange) { c.Photos = []string{k.photo(k.tom, k.tomHas)} })
	if got, want := fixed(k.amara), "tom 2027-01-11 true ["+later+"]"; got != want {
		t.Errorf("with the photo of the comment before the fix, and not of the one after it: %s, want %s", got, want)
	}
	k.take(k.amara, k.tomHas, model.ActionStepSendBack, nil)
	second := k.photo(k.tom, k.tomHas)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos, c.Date = []string{second}, "2027-01-10" })
	k.take(k.amara, k.tomHas, model.ActionStepApprove, nil)
	k.take(k.amara, k.outsideHas, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = []string{k.photo(k.amara, k.outsideHas)} })
	if got, want := fixed(k.tom), "tom 2027-01-10 false ["+second+"]"; got != want {
		t.Errorf("Tom sees %s, want %s", got, want)
	}
	if got := fixed(k.amara); strings.Count(got, "2027") != 2 {
		t.Errorf("the owner sees %s", got)
	}
	if got := fixed(k.joel); got != "" {
		t.Errorf("somebody who sees neither sees %s", got)
	}
	k.take(k.amara, k.outsideHas, model.ActionStepOpenAgain, nil)
	if got := fixed(k.amara); strings.Contains(got, "outside") {
		t.Errorf("opened again: %s", got)
	}
	if now, err := k.audits.Report(t.Context(), k.amara.Person, k.audit); err != nil || !reflect.DeepEqual(now, signed) {
		t.Errorf("what was signed is now %+v, %v", now, err)
	}
	// An audit without any action, and one of another company.
	k.exec(`UPDATE actions SET given_at = NULL WHERE audit_id = ?`, k.audit)
	if got := fixed(k.amara); got != "" {
		t.Errorf("never given: %s", got)
	}
	if got := fixed(k.stranger()); got != "" {
		t.Errorf("another company sees %s", got)
	}
}
