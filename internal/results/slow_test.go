package results_test

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/results"
	"audit/internal/testkit"
)

// done is an audit as its report has it.
type done struct {
	model.ResultRow
	site, checklist, person, department, shift, started string
	status                                              model.AuditStatus
	archived                                            bool
	// The answer to each question that was asked, P, F or N, and the section that it was in.
	how, in map[string]string
}

// slow counts the audits that one person sees, one by one, the way somebody would on paper.
type slow struct {
	all       []done
	names     map[string]string
	questions map[string]map[string]asked
	sections  map[string]map[string]string
	limited   bool
	sees      func(site, checklist string) bool
}

type asked struct {
	text, section string
	tags          []string
}

// roundsAtRandom does the same audits every time, with everything that can happen to them.
func roundsAtRandom(t *testing.T, count int) (*testkit.Rounds, []string) {
	r := testkit.NewRounds(t, time.Date(2027, 3, 17, 10, 30, 0, 0, time.UTC))
	dice := rand.New(rand.NewPCG(11, 2027))
	zones := []string{"Europe/London", "Pacific/Auckland", "America/Los_Angeles"}
	var sites []string
	for n := range 23 {
		name := fmt.Sprintf("Site %02d", n)
		r.Site(name, zones[n%3])
		sites = append(sites, name)
	}
	first := []testkit.AskedQuestion{
		{ID: "floor", Text: "The floor is clean", Section: "Kitchen", Critical: true, Tags: []string{"Hygiene"}},
		{ID: "mop", Text: "The mop is there", Section: "Kitchen", After: "floor"},
		{ID: "door", Text: "The door shuts", Section: "Front", Tags: []string{"Safety"}},
		{ID: "lamp", Text: "The lamp works", Section: "Front"},
	}
	second := []testkit.AskedQuestion{
		{ID: "floor", Text: "The floor is clean and dry", Section: "Kitchen", Critical: true, Tags: []string{"Hygiene", "Safety"}},
		{ID: "door", Text: "The door shuts by itself", Section: "Kitchen"},
		{ID: "mop", Text: "The mop is there", Section: "Front", After: "floor"},
		{ID: "till", Text: "The till is locked", Section: "Office", Critical: true},
	}
	var versions []string
	for n := range 8 {
		checklist := fmt.Sprintf("List%d", n)
		r.Publish(checklist, "1", first...)
		r.Publish(checklist, "2", second...)
		versions = append(versions, checklist+" 1", checklist+" 2")
	}
	r.Exec(`INSERT INTO extra_fields (id, company_id, name, name_key, version, in_list, required, place, created_at, updated_at) VALUES ('shift', ?, 'Shift', 'shift', 1, 1, 0, 1, '', '')`, r.Company)
	r.Exec(`INSERT INTO extra_field_versions (field_id, version, label, type, choices) VALUES ('shift', 1, 'Shift', 'list', '["Early","Late"]')`)
	r.Exec(`INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES ('kiosks', ?, 'Kiosks', 'kiosks', '', '')`, r.Company)
	r.Exec(`UPDATE sites SET department_id = 'kiosks' WHERE name IN ('Site 01', 'Site 03', 'Site 04')`)

	letters := func() string {
		out := ""
		for range 4 {
			out += string("PPPPPFFFNN-"[dice.IntN(11)])
		}
		return out
	}
	then := [][]string{{"waits"}, {"waits", "approved"}, {"waits", "sent back"}, {"archived"}, {"archived", "deleted"}, {"done by Priya"},
		{"waits", "sent back", "answered PFPF", "finished", "approved"}, {"waits", "sent back", "answered FPPF", "finished"}}
	days := []int{0, 0, 1, 3, 7, 14, 30, 45, 90, 200, 400}
	for range count {
		site, list := sites[dice.IntN(len(sites))], versions[dice.IntN(len(versions))]
		if dice.IntN(3) > 0 { // most are of a few, so that there are repeats
			site, list = sites[dice.IntN(4)], versions[dice.IntN(4)]
		}
		a := testkit.DoneAudit{Version: list, Site: site, By: []string{"Amara", "Tom", "Priya", "Joel"}[dice.IntN(4)], Date: r.Now.AddDate(0, 0, -dice.IntN(days[dice.IntN(len(days))]+1)).Format(time.DateOnly), Answers: letters()}
		if dice.IntN(4) == 0 {
			a.Then = then[dice.IntN(len(then))]
			if a.Then[0] == "waits" && a.By == "Tom" { // who approves, but not what is Tom's
				a.By = "Joel"
			}
		}
		id := r.Do(a)
		if shift := []string{"Early", "Late", ""}[dice.IntN(3)]; shift != "" && !slices.Contains(a.Then, "deleted") {
			r.Exec(`INSERT INTO audit_fields (audit_id, field_id, version, value) VALUES (?, 'shift', 1, ?)`, id, shift)
		}
	}
	return r, sites
}

// readAll reads the reports. What an answer means is only its letter here.
func readAll(t *testing.T, r *testkit.Rounds) *slow {
	s := &slow{names: map[string]string{}, questions: map[string]map[string]asked{}, sections: map[string]map[string]string{}}
	query := func(text string, each func(*sql.Rows) error) {
		t.Helper()
		rows, err := r.DB.Read.QueryContext(t.Context(), text)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			if err := each(rows); err != nil {
				t.Fatal(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	query(`SELECT id, name FROM sites UNION ALL SELECT id, name FROM checklists UNION ALL SELECT id, trim(first_name || ' ' || last_name) FROM users`, func(rows *sql.Rows) error {
		var id, name string
		err := rows.Scan(&id, &name)
		s.names[id] = name
		return err
	})
	query(`SELECT checklist_id, content FROM checklist_versions ORDER BY number DESC`, func(rows *sql.Rows) error {
		var id, body string
		var content model.Content
		if err := rows.Scan(&id, &body); err != nil {
			return err
		}
		if s.questions[id] == nil {
			s.questions[id], s.sections[id] = map[string]asked{}, map[string]string{}
		}
		if err := json.Unmarshal([]byte(body), &content); err != nil {
			return err
		}
		for _, section := range content.Sections {
			s.sections[id][section.ID] = cmp.Or(s.sections[id][section.ID], section.Name)
			for _, group := range section.Groups {
				for _, q := range group.Questions {
					if _, newer := s.questions[id][q.ID]; !newer {
						s.questions[id][q.ID] = asked{q.Text, section.Name, q.Tags}
					}
				}
			}
		}
		return nil
	})
	var ids []string
	query(`SELECT a.id, a.site_id, v.checklist_id, a.auditor_id, coalesce(s.department_id, ''), a.started_at, a.archived_at IS NOT NULL, coalesce((SELECT value FROM audit_fields WHERE audit_id = a.id), '')
		FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN sites s ON s.id = a.site_id`, func(rows *sql.Rows) error {
		var d done
		err := rows.Scan(&d.ID, &d.site, &d.checklist, &d.person, &d.department, &d.started, &d.archived, &d.shift)
		s.all, ids = append(s.all, d), append(ids, d.ID)
		return err
	})
	tx, err := r.DB.Read.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range s.all {
		d := &s.all[i]
		report, err := audits.ReportOf(t.Context(), tx, r.Company, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		d.status, d.Date, d.Result, d.how, d.in = report.Status, report.Date, report.Outcome.Result, map[string]string{}, map[string]string{}
		d.ChecklistName, d.SiteName, d.AuditorName = s.names[d.checklist], s.names[d.site], s.names[d.person]
		letters := map[string]string{}
		for _, a := range report.Answers {
			letters[a.QuestionID], _ = a.Value.(string)
		}
		passed := 0
		for _, section := range report.Content.Sections {
			for _, q := range section.Groups[0].Questions {
				if q.ShowIf != nil && letters[q.ShowIf.QuestionID] != "F" {
					continue
				}
				switch letter := letters[q.ID]; letter {
				case "P":
					passed++
				case "F":
					d.Failed++
					if q.Answers[1].FailsAudit {
						d.Critical++
					}
				case "N":
					d.NotApplicable++
				default:
					continue
				}
				d.how[q.ID], d.in[q.ID] = letters[q.ID], section.ID
			}
		}
		d.Score = percent(passed, passed+d.Failed)
	}
	slices.SortFunc(s.all, func(a, b done) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(b.started, a.started), cmp.Compare(b.ID, a.ID))
	})
	return s
}

// keptRows checks that what is kept of each audit is of its last finish, and that nothing is left of one that is gone.
func (s *slow) keptRows(t *testing.T, r *testkit.Rounds) {
	t.Helper()
	got, want := map[string]string{}, map[string]string{}
	rows, err := r.DB.Read.QueryContext(t.Context(), `SELECT audit_id, question_id, section_id, passed, failed, not_applicable FROM answer_results WHERE passed + failed + not_applicable > 0`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var audit, question, section string
		var passed, failed, notApplicable bool
		if err := rows.Scan(&audit, &question, &section, &passed, &failed, &notApplicable); err != nil {
			t.Fatal(err)
		}
		got[audit+" "+question] = section + " " + map[bool]string{passed: "P", failed: "F", notApplicable: "N"}[true]
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, d := range s.all {
		for question, letter := range d.how {
			want[d.ID+" "+question] = d.in[question] + " " + letter
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the rows of the answers are\n%v\nwant\n%v", got, want)
	}
}

func percent(part, all int) *int {
	if all == 0 {
		return nil
	}
	return new(int(math.Floor(100*float64(part)/float64(all) + 0.5)))
}

func difference(this, before *int) *int {
	if this == nil || before == nil {
		return nil
	}
	return new(*this - *before)
}

// having are the audits that this person sees and that fit, with one of some states.
func (s *slow) having(fits func(done) bool, states ...model.AuditStatus) []done {
	var out []done
	for _, d := range s.all {
		if !d.archived && s.sees(d.site, d.checklist) && slices.Contains(states, d.status) && fits(d) {
			out = append(out, d)
		}
	}
	return out
}

func within(days model.DayRange, fits func(done) bool) func(done) bool {
	return func(d done) bool { return d.Date >= days.From && d.Date <= days.To && fits(d) }
}

func everything(done) bool { return true }

func (s *slow) counted(fits func(done) bool) model.Counted {
	return model.Counted{Waiting: len(s.having(fits, model.AuditStatusWaiting)), SentBack: len(s.having(fits, model.AuditStatusSentBack)), Limited: s.limited}
}

func mean(of []done) *int {
	sum, n := 0.0, 0.0
	for _, d := range of {
		if d.Score != nil {
			sum, n = sum+float64(*d.Score), n+1
		}
	}
	if n == 0 {
		return nil
	}
	return new(int(math.Floor(sum/n + 0.5)))
}

func scored(of []done) int {
	return len(slices.DeleteFunc(slices.Clone(of), func(d done) bool { return d.Score == nil }))
}

func figures(of []done) model.Figures {
	f := model.Figures{Audits: len(of), WithoutScore: len(of) - scored(of), Score: mean(of)}
	for _, d := range of {
		for _, letter := range d.how {
			switch letter {
			case "P":
				f.Passed++
			case "F":
				f.Failed++
			case "N":
				f.NotApplicable++
			}
		}
		f.Critical += d.Critical
	}
	return f
}

func compared(this, before []done) model.Compared {
	return model.Compared{This: figures(this), Before: figures(before), Change: difference(mean(this), mean(before))}
}

// groups makes a row for each thing that key finds.
func groups(this, before []done, key func(done) (string, string)) []model.ComparedRow {
	rows, seen := []model.ComparedRow{}, map[string]bool{}
	only := func(of []done, id string) []done {
		return slices.DeleteFunc(slices.Clone(of), func(d done) bool { got, _ := key(d); return got != id })
	}
	for _, d := range slices.Concat(this, before) {
		id, name := key(d)
		if seen[id] {
			continue
		}
		seen[id] = true
		now, then := only(this, id), only(before, id)
		rows = append(rows, model.ComparedRow{ID: id, Name: name, This: mean(now), Before: mean(then), Change: difference(mean(now), mean(then)), Of: scored(now), OfBefore: scored(then)})
	}
	return inOrder(rows)
}

// inOrder has the lowest first, then by name, and the ones with nothing at the end.
func inOrder(rows []model.ComparedRow) []model.ComparedRow {
	slices.SortFunc(rows, func(a, b model.ComparedRow) int {
		return cmp.Or(cmp.Compare(or(a.This, 1000), or(b.This, 1000)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ChecklistName, b.ChecklistName))
	})
	return rows
}

func or(n *int, other int) int {
	if n == nil {
		return other
	}
	return *n
}

// tally counts the letters of the answers that key finds a name for, by checklist and that.
func tally(of []done, key func(d done, question string) string) map[[2]string]map[string]int {
	out := map[[2]string]map[string]int{}
	for _, d := range of {
		for question, letter := range d.how {
			if id := key(d, question); id != "" {
				at := [2]string{d.checklist, id}
				if out[at] == nil {
					out[at] = map[string]int{}
				}
				out[at][letter]++
			}
		}
	}
	return out
}

func passed(n map[string]int) *int {
	failed := percent(n["F"], n["P"]+n["F"])
	if failed == nil {
		return nil
	}
	return new(100 - *failed)
}

func (s *slow) byAnswers(this, before []done, key func(done, string) string, name func(checklist, id string) string) []model.ComparedRow {
	now, then := tally(this, key), tally(before, key)
	rows := []model.ComparedRow{}
	for at := range merged(now, then) {
		rows = append(rows, model.ComparedRow{ID: at[1], Name: name(at[0], at[1]), ChecklistID: at[0], ChecklistName: s.names[at[0]], This: passed(now[at]), Before: passed(then[at]),
			Change: difference(passed(now[at]), passed(then[at])), Of: now[at]["P"] + now[at]["F"], OfBefore: then[at]["P"] + then[at]["F"]})
	}
	return inOrder(rows)
}

func merged(a, b map[[2]string]map[string]int) map[[2]string]bool {
	out := map[[2]string]bool{}
	for at := range a {
		out[at] = true
	}
	for at := range b {
		out[at] = true
	}
	return out
}

func (s *slow) row(checklist, question string, n map[string]int) model.QuestionRow {
	q := s.questions[checklist][question]
	return model.QuestionRow{ChecklistID: checklist, ChecklistName: s.names[checklist], QuestionID: question, Text: q.text, SectionName: q.section, Passed: n["P"], Failed: n["F"], NotApplicable: n["N"], ShareFailed: percent(n["F"], n["P"]+n["F"])}
}

func (s *slow) answered(this []done, tag, search string) []model.QuestionRow {
	rows := []model.QuestionRow{}
	for at, n := range tally(this, func(d done, q string) string { return s.tagged(d, q, tag) }) {
		if row := s.row(at[0], at[1], n); strings.Contains(strings.ToLower(row.Text+" "+row.SectionName), search) {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b model.QuestionRow) int {
		return cmp.Or(cmp.Compare(or(b.ShareFailed, -1), or(a.ShareFailed, -1)), cmp.Compare(b.Failed, a.Failed), cmp.Compare(a.Text, b.Text), cmp.Compare(a.ChecklistName, b.ChecklistName))
	})
	return rows
}

// tagged is the question, or nothing when its newest wording does not have the tag.
func (s *slow) tagged(d done, question, tag string) string {
	if tag != "" && !slices.Contains(s.questions[d.checklist][question].tags, tag) {
		return ""
	}
	return question
}

func (s *slow) trends(periods model.Periods, fits func(done) bool, by model.ComparedBy, tag, search string) model.Trends {
	this, before := s.having(within(periods.This, fits), model.AuditStatusFinished), s.having(within(periods.Before, fits), model.AuditStatusFinished)
	out := model.Trends{Periods: periods, Counted: s.counted(within(periods.This, fits)), Summary: compared(this, before), By: by, Questions: s.answered(this, tag, search), Auditors: []model.AuditorRow{}, Audits: []model.ResultRow{}}
	person := func(d done) (string, string) { return d.person, d.AuditorName }
	people := groups(this, nil, person)
	slices.SortFunc(people, func(a, b model.ComparedRow) int { return cmp.Compare(a.Name, b.Name) })
	for _, row := range people {
		of := func(all []done) []done {
			return slices.DeleteFunc(slices.Clone(all), func(d done) bool { return d.person != row.ID })
		}
		out.Auditors = append(out.Auditors, model.AuditorRow{ID: row.ID, Name: row.Name, Compared: compared(of(this), of(before))})
	}
	for _, d := range this {
		out.Audits = append(out.Audits, d.ResultRow)
	}
	switch by {
	case model.ComparedBySite:
		out.Compared = groups(this, before, func(d done) (string, string) { return d.site, d.SiteName })
	case model.ComparedByPerson:
		out.Compared = groups(this, before, person)
	case model.ComparedByQuestion:
		out.Compared = s.byAnswers(this, before, func(d done, q string) string { return s.tagged(d, q, tag) }, func(checklist, id string) string { return s.questions[checklist][id].text })
	case model.ComparedBySection:
		out.Compared = s.byAnswers(this, before, func(d done, q string) string {
			if s.tagged(d, q, tag) == "" {
				return ""
			}
			return d.in[q]
		}, func(checklist, id string) string { return s.sections[checklist][id] })
	default:
		out.Compared = groups(this, before, func(d done) (string, string) { return d.shift, d.shift })
	}
	out.ComparedAll, out.QuestionsAll, out.AuditorsAll = len(out.Compared), len(out.Questions), len(out.Auditors)
	return out
}

func (s *slow) question(periods model.Periods, fits func(done) bool, checklist, question string) model.QuestionFigures {
	of := func(d done) bool { return fits(d) && d.checklist == checklist }
	this, before := s.having(within(periods.This, of), model.AuditStatusFinished), s.having(within(periods.Before, of), model.AuditStatusFinished)
	only := func(_ done, q string) string {
		if q == question {
			return q
		}
		return ""
	}
	at := [2]string{checklist, question}
	out := model.QuestionFigures{Periods: periods, Counted: s.counted(within(periods.This, of)), Sites: []model.ComparedRow{}, Failures: []model.ResultRow{},
		This: s.row(checklist, question, tally(this, only)[at]), Before: s.row(checklist, question, tally(before, only)[at])}
	for _, site := range groups(this, before, func(d done) (string, string) { return d.site, d.SiteName }) {
		there := func(all []done) map[string]int {
			return tally(slices.DeleteFunc(slices.Clone(all), func(d done) bool { return d.site != site.ID }), only)[at]
		}
		now, then := there(this), there(before)
		if len(now)+len(then) > 0 {
			out.Sites = append(out.Sites, model.ComparedRow{ID: site.ID, Name: site.Name, This: passed(now), Before: passed(then), Change: difference(passed(now), passed(then)), Of: now["P"] + now["F"], OfBefore: then["P"] + then["F"]})
		}
	}
	inOrder(out.Sites)
	for _, d := range this {
		if d.how[question] == "F" {
			out.Failures = append(out.Failures, d.ResultRow)
		}
	}
	out.SitesAll, out.FailuresAll = len(out.Sites), len(out.Failures)
	return out
}

// sites has every site that was audited, on pages.
func (s *slow) sites(page int, columns []string) model.SiteResults {
	all := s.having(everything, model.AuditStatusFinished)
	out := model.SiteResults{Counted: s.counted(everything), Checklists: []model.NamedChoice{}, Others: []model.NamedChoice{}, Sites: []model.LatestRow{}, Page: page}
	at := groups(all, nil, func(d done) (string, string) { return d.site, d.SiteName })
	slices.SortFunc(at, func(a, b model.ComparedRow) int { return cmp.Compare(a.Name, b.Name) })
	out.All, out.Pages = len(at), max(1, (len(at)+results.SitesPage-1)/results.SitesPage)
	at = at[min((page-1)*results.SitesPage, len(at)):min(page*results.SitesPage, len(at))]
	used := map[string]int{}
	for _, d := range all {
		if slices.ContainsFunc(at, func(site model.ComparedRow) bool { return site.ID == d.site }) {
			used[d.checklist]++
		}
	}
	var lists []model.NamedChoice
	for id := range used {
		lists = append(lists, model.NamedChoice{ID: id, Name: s.names[id]})
	}
	slices.SortFunc(lists, func(a, b model.NamedChoice) int {
		return cmp.Or(cmp.Compare(used[b.ID], used[a.ID]), cmp.Compare(a.Name, b.Name))
	})
	if columns == nil {
		for _, c := range lists[:min(results.MaxColumns, len(lists))] {
			columns = append(columns, c.ID)
		}
	}
	slices.SortFunc(lists, func(a, b model.NamedChoice) int { return cmp.Compare(a.Name, b.Name) })
	for _, c := range lists {
		if slices.Contains(columns, c.ID) {
			out.Checklists = append(out.Checklists, c)
		} else {
			out.Others = append(out.Others, c)
		}
	}
	for _, site := range at {
		row, cells := model.LatestRow{ID: site.ID, Name: site.Name, Latest: []*model.ResultRow{}}, []done{}
		for _, c := range out.Checklists {
			var cell *model.ResultRow
			if n := slices.IndexFunc(all, func(d done) bool { return d.site == site.ID && d.checklist == c.ID }); n >= 0 {
				cell = &all[n].ResultRow
				cells = append(cells, all[n])
			}
			row.Latest = append(row.Latest, cell)
		}
		row.Average = mean(cells)
		out.Sites = append(out.Sites, row)
	}
	return out
}

func (s *slow) repeats() []model.RepeatFailure {
	last := map[[2]string][]done{}
	for _, d := range s.having(everything, model.AuditStatusFinished) {
		if at := [2]string{d.checklist, d.site}; len(last[at]) < 4 {
			last[at] = append(last[at], d)
		}
	}
	type found struct {
		model.RepeatFailure
		newest string
	}
	var all []found
	for at, few := range last {
		for id, q := range s.questions[at[0]] {
			f := found{RepeatFailure: model.RepeatFailure{ChecklistID: at[0], ChecklistName: s.names[at[0]], SiteID: at[1], SiteName: s.names[at[1]], QuestionID: id, Text: q.text}}
			for _, d := range few {
				how := map[string]model.AnswerHow{"P": model.AnswerHowPassed, "F": model.AnswerHowFailed, "N": model.AnswerHowNotApplicable, "": model.AnswerHowNone}[d.how[id]]
				f.Last = slices.Insert(f.Last, 0, model.RepeatResult{AuditID: d.ID, Date: d.Date, How: how})
				if d.how[id] == "F" {
					f.Failed++
					f.newest = max(f.newest, d.Date)
				}
			}
			if f.Failed > 1 {
				all = append(all, f)
			}
		}
	}
	slices.SortFunc(all, func(a, b found) int {
		return cmp.Or(cmp.Compare(b.Failed, a.Failed), cmp.Compare(b.newest, a.newest), cmp.Compare(a.SiteName, b.SiteName), cmp.Compare(a.ChecklistName, b.ChecklistName), cmp.Compare(a.QuestionID, b.QuestionID))
	})
	out := []model.RepeatFailure{}
	for _, f := range all {
		out = append(out, f.RepeatFailure)
	}
	return out
}

func (s *slow) insights(periods model.Periods) model.Insights {
	page := s.trends(periods, everything, model.ComparedBySite, "", "")
	failed := slices.DeleteFunc(page.Questions, func(q model.QuestionRow) bool { return q.Failed == 0 })
	slices.SortStableFunc(failed, func(a, b model.QuestionRow) int { return cmp.Compare(b.Failed, a.Failed) })
	return model.Insights{Periods: periods, Counted: page.Counted, Summary: page.Summary, Sites: page.Compared, SitesAll: page.ComparedAll, MostFailed: failed[:min(5, len(failed))]}
}

// person is one who sees a part of it all.
type person struct {
	name    string
	access  access.Person
	limited bool
	sees    func(site, checklist string) bool
}

func persons(r *testkit.Rounds, sites []string) []person {
	tomsSites, joelsLists := []string{r.Sites[sites[1]], r.Sites[sites[3]], r.Sites[sites[8]]}, []string{r.Checklists["List0"]}
	for _, id := range tomsSites {
		r.Exec(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, r.People["Tom"], id)
	}
	// One checklist at one site, and another one at another site: two rules, which must not be mixed.
	r.Exec(`INSERT INTO roles (id, company_id, name, name_key, type, created_at, updated_at) VALUES ('two', ?, 'Two', 'two', 'auditor', '', '')`, r.Company)
	pairs := [][2]string{{r.Sites[sites[0]], r.Checklists["List0"]}, {r.Sites[sites[2]], r.Checklists["List1"]}}
	for n, pair := range pairs {
		rule := fmt.Sprintf("pair %d", n)
		r.Exec(`INSERT INTO access_rules (id, company_id, name, name_key, kind, created_at, updated_at) VALUES (?1, ?2, ?1, ?1, 'places', '', '')`, rule, r.Company)
		r.Exec(`INSERT INTO access_rule_places (rule_id, site_id) VALUES (?, ?)`, rule, pair[0])
		r.Exec(`INSERT INTO access_rule_places (rule_id, checklist_id) VALUES (?, ?)`, rule, pair[1])
		r.Exec(`INSERT INTO role_access_rules (role_id, rule_id) VALUES ('two', ?)`, rule)
	}
	r.Exec(`INSERT INTO role_access_rules (role_id, rule_id) SELECT 'two', id FROM access_rules WHERE company_id = ? AND name = 'Audits and reports'`, r.Company)
	r.Exec(`UPDATE users SET role_id = 'two' WHERE id = ?`, r.People["Priya"])
	r.Exec(`INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, r.People["Joel"], joelsLists[0])
	return []person{
		{"the owner", r.Who("Amara"), false, func(_, _ string) bool { return true }},
		{"some sites", r.Who("Tom"), true, func(site, _ string) bool { return slices.Contains(tomsSites, site) }},
		{"two pairs", r.Who("Priya"), true, func(site, checklist string) bool { return slices.Contains(pairs, [2]string{site, checklist}) }},
		{"one checklist", r.Who("Joel"), true, func(_, checklist string) bool { return checklist == joelsLists[0] }},
	}
}

// cellsOf opens an export again. Each cell is what it holds, and not how Excel shows it. The summary has only its figures.
func cellsOf(t *testing.T, file *bytes.Buffer) map[string][][]string {
	t.Helper()
	book, err := excelize.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	out := map[string][][]string{}
	for _, sheet := range book.GetSheetList() {
		rows, err := book.GetRows(sheet, excelize.Options{RawCellValue: true})
		if err != nil {
			t.Fatal(err)
		}
		out[sheet] = [][]string{}
		for _, row := range rows[1:] {
			if len(row) == 0 {
				break
			}
			for len(row) < len(rows[0]) { // empty cells at the end are not there
				row = append(row, "")
			}
			out[sheet] = append(out[sheet], row)
		}
	}
	return out
}

func percentCell(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.FormatFloat(float64(*n)/100, 'f', -1, 64)
}

// dayCell is a day as Excel counts it, from the end of 1899 on.
func dayCell(day string) string {
	date, _ := time.Parse(time.DateOnly, day)
	return fmt.Sprint(int(date.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours()) / 24)
}

// overview is what the file of the overview has, with these checklists beside each other.
func (s *slow) overview(columns []string) map[string][][]string {
	out := map[string][][]string{"Score by site": {}, "Latest audits": {}, "Repeat failures": {}}
	all := s.having(everything, model.AuditStatusFinished)
	columns = slices.DeleteFunc(slices.Clone(columns), func(id string) bool { return !slices.ContainsFunc(all, func(d done) bool { return d.checklist == id }) })
	slices.SortFunc(columns, func(a, b string) int { return cmp.Compare(s.names[a], s.names[b]) })
	latest := map[[2]string]done{}
	for _, d := range slices.Backward(all) {
		latest[[2]string{d.site, d.checklist}] = d
	}
	sites := map[string]bool{}
	for _, d := range latest {
		sites[d.site] = true
		out["Latest audits"] = append(out["Latest audits"], []string{d.SiteName, d.ChecklistName, dayCell(d.Date), d.AuditorName, percentCell(d.Score), fmt.Sprint(d.Failed), fmt.Sprint(d.NotApplicable), fmt.Sprint(d.Critical)})
	}
	for site := range sites {
		row, cells := []string{s.names[site]}, []done{}
		for _, column := range columns {
			d, there := latest[[2]string{site, column}]
			switch {
			case !there:
				row = append(row, "")
			case d.Score == nil:
				row = append(row, "No score")
			default:
				row, cells = append(row, percentCell(d.Score)), append(cells, d)
			}
		}
		out["Score by site"] = append(out["Score by site"], append(row, percentCell(mean(cells))))
	}
	for _, f := range s.repeats() {
		row := []string{f.Text, f.SiteName, f.ChecklistName, fmt.Sprint(f.Failed), fmt.Sprint(len(f.Last))}
		for n := range 4 {
			word := ""
			if n < len(f.Last) {
				word = map[model.AnswerHow]string{model.AnswerHowPassed: "Pass", model.AnswerHowFailed: "Fail", model.AnswerHowNotApplicable: "N/A", model.AnswerHowNone: "No answer"}[f.Last[len(f.Last)-1-n].How]
			}
			row = append(row, word)
		}
		out["Repeat failures"] = append(out["Repeat failures"], row)
	}
	for _, name := range []string{"Score by site", "Latest audits"} {
		slices.SortFunc(out[name], slices.Compare)
	}
	return out
}

func cellsFor(page model.Trends) map[string][][]string {
	whole := func(n *int) string {
		if n == nil {
			return ""
		}
		return fmt.Sprint(*n)
	}
	percent := percentCell
	this, before := page.Summary.This, page.Summary.Before
	out := map[string][][]string{"Summary": {{"Average score", percent(this.Score), percent(before.Score), whole(page.Summary.Change), "points"}}, "Comparison": {}, "Questions": {}, "Auditors": {}, "Audits": {}}
	for _, row := range []struct {
		name, in     string
		this, before int
	}{{"Audits", "audits", this.Audits, before.Audits}, {"Audits without a score", "audits", this.WithoutScore, before.WithoutScore}, {"Failed questions", "questions", this.Failed, before.Failed},
		{"Critical failures", "questions", this.Critical, before.Critical}} {
		out["Summary"] = append(out["Summary"], []string{row.name, fmt.Sprint(row.this), fmt.Sprint(row.before), fmt.Sprint(row.this - row.before), row.in})
	}
	for _, r := range page.Compared {
		row := []string{cmp.Or(r.Name, "Not filled in")}
		if r.ChecklistID != "" {
			row = append(row, r.ChecklistName)
		}
		out["Comparison"] = append(out["Comparison"], append(row, percent(r.This), percent(r.Before), whole(r.Change), fmt.Sprint(r.Of), fmt.Sprint(r.OfBefore)))
	}
	for _, q := range page.Questions {
		out["Questions"] = append(out["Questions"], []string{q.Text, q.ChecklistName, q.SectionName, fmt.Sprint(q.Passed), fmt.Sprint(q.Failed), fmt.Sprint(q.NotApplicable), percent(q.ShareFailed)})
	}
	for _, a := range page.Auditors {
		out["Auditors"] = append(out["Auditors"], []string{a.Name, fmt.Sprint(a.This.Audits), percent(a.This.Score), percent(a.Before.Score), whole(a.Change), fmt.Sprint(a.This.Failed), fmt.Sprint(a.This.Critical)})
	}
	for _, a := range page.Audits {
		out["Audits"] = append(out["Audits"], []string{dayCell(a.Date), a.ChecklistName, a.SiteName, a.AuditorName, percent(a.Score), fmt.Sprint(a.Failed), fmt.Sprint(a.Critical)})
	}
	return out
}

func same(t *testing.T, what string, got any, err error, want any) {
	t.Helper()
	if err != nil {
		t.Fatal(what, err)
	}
	g, _ := json.MarshalIndent(got, "", " ")
	w, _ := json.MarshalIndent(want, "", " ")
	if string(g) != string(w) {
		a, b := strings.Split(string(g), "\n"), strings.Split(string(w), "\n")
		n := 0
		for n < min(len(a), len(b)) && a[n] == b[n] {
			n++
		}
		from := max(0, n-12)
		t.Errorf("%s: line %d:\n%s\nwant\n%s", what, n, strings.Join(a[from:min(n+4, len(a))], "\n"), strings.Join(b[from:min(n+4, len(b))], "\n"))
	}
}

// Every figure of every screen is the one that a slow count over the reports finds, for people who see different parts.
func TestAgreesWithASlowCount(t *testing.T) {
	t.Parallel()
	r, sites := roundsAtRandom(t, 260)
	everybody := persons(r, sites)
	counts := readAll(t, r)
	counts.keptRows(t, r)
	service := results.New(r.DB, func() time.Time { return r.Now })
	filters := []struct {
		name   string
		filter model.AuditFilter
		fits   func(done) bool
	}{
		{"no filter", model.AuditFilter{}, everything},
		{"a site", model.AuditFilter{SiteID: r.Sites[sites[1]]}, func(d done) bool { return d.site == r.Sites[sites[1]] }},
		{"a checklist", model.AuditFilter{ChecklistID: r.Checklists["List1"]}, func(d done) bool { return d.checklist == r.Checklists["List1"] }},
		{"a person", model.AuditFilter{AuditorID: r.People["Priya"]}, func(d done) bool { return d.person == r.People["Priya"] }},
		// What was sent back has no result until it is finished again.
		{"failed ones", model.AuditFilter{Result: model.AuditResultFailed}, func(d done) bool {
			return d.Result == model.ResultFailed && d.status != model.AuditStatusSentBack
		}},
		{"a shift", model.AuditFilter{Fields: map[string]string{"shift": "Early"}}, func(d done) bool { return d.shift == "Early" }},
		{"a department", model.AuditFilter{DepartmentID: "kiosks"}, func(d done) bool { return d.department == "kiosks" }},
	}
	for _, who := range everybody {
		t.Run(who.name, func(t *testing.T) {
			t.Parallel()
			counts := *counts
			counts.sees, counts.limited = who.sees, who.limited
			if n := len(counts.having(everything, model.AuditStatusFinished)); n < 5 {
				t.Fatalf("%s sees only %d audits", who.name, n)
			}
			for n, f := range filters {
				for i, kind := range []model.PeriodKind{model.PeriodKindWeek, model.PeriodKindMonth, model.PeriodKindQuarter, model.PeriodKindYear, model.PeriodKindDates} {
					asks := results.Asked{Kind: kind, Dates: model.DayRange{From: "2026-02-27", To: "2027-03-02"}, Filter: f.filter}
					periods, err := results.PeriodsOf(kind, asks.Dates, "2027-03-17")
					if err != nil {
						t.Fatal(err)
					}
					tag, search := []string{"", "Safety", "Hygiene"}[(n+i)%3], []string{"", "clean", "office"}[(n+2*i)%3]
					for at, by := range []model.ComparedBy{model.ComparedBySite, model.ComparedBySection, model.ComparedByQuestion, model.ComparedByPerson, "shift"} {
						if n > 0 && at != (n+i)%5 { // each of them comes up with each filter
							continue
						}
						got, err := service.Trends(t.Context(), who.access, results.TrendsAsked{Asked: asks, By: by, Tag: tag, Search: search, ComparedRows: 1000, QuestionRows: 1000, AuditorRows: 1000, AuditRows: 1000}, time.UTC)
						want := counts.trends(periods, f.fits, by, tag, search)
						same(t, fmt.Sprintf("trends of %s with %s, %s by %s, tag %q, search %q", who.name, f.name, kind, by, tag, search), got, err, want)
						if n != i { // one export of each filter that has a period is enough
							continue
						}
						var file bytes.Buffer
						err = service.Export(t.Context(), who.access, results.TrendsAsked{Asked: asks, By: by, Tag: tag, Search: search}, time.UTC, audits.New(r.DB, slog.New(slog.DiscardHandler), func() time.Time { return r.Now }), &file)
						same(t, fmt.Sprintf("the export of %s with %s, %s by %s", who.name, f.name, kind, by), cellsOf(t, &file), err, cellsFor(want))
					}
					for _, checklist := range []string{r.Checklists["List0"], r.Checklists["List1"]} {
						what := fmt.Sprintf("the floor in %s of %s with %s, %s", counts.names[checklist], who.name, f.name, kind)
						got, err := service.Question(t.Context(), who.access, asks, checklist, "floor", 1000, 1000, time.UTC)
						if len(counts.having(func(d done) bool { return d.checklist == checklist && d.how["floor"] != "" }, model.AuditStatusFinished)) == 0 {
							if err != results.ErrNotFound {
								t.Errorf("%s: %v", what, err)
							}
							continue
						}
						got.Wordings = nil
						fits := f.fits
						if f.filter.ChecklistID != "" { // the page is about the checklist of its question
							fits = everything
						}
						same(t, what, got, err, counts.question(periods, fits, checklist, "floor"))
					}
					if n == 0 && kind != model.PeriodKindDates {
						got, err := service.Insights(t.Context(), who.access, kind, 1000, time.UTC)
						same(t, fmt.Sprintf("insights of %s, %s", who.name, kind), got, err, counts.insights(periods))
					}
				}
			}
			for page := 1; page <= counts.sites(1, nil).Pages; page++ {
				got, err := service.Sites(t.Context(), who.access, page, nil)
				same(t, fmt.Sprintf("page %d of the sites of %s", page, who.name), got, err, counts.sites(page, nil))
			}
			chosen := []string{r.Checklists["List0"]}
			if len(counts.having(func(d done) bool { return d.checklist == chosen[0] }, model.AuditStatusFinished)) > 0 {
				got, err := service.Sites(t.Context(), who.access, 1, chosen)
				same(t, "one checklist at the sites of "+who.name, got, err, counts.sites(1, chosen))
			}
			for _, columns := range [][]string{chosen, {r.Checklists["List2"], r.Checklists["List0"], r.Checklists["List1"]}} {
				want := counts.overview(columns)
				if len(want["Score by site"]) == 0 || len(want["Score by site"][0]) == 2 {
					continue // without any of them it shows the ones used most
				}
				var file bytes.Buffer
				err := service.ExportOverview(t.Context(), who.access, columns, &file)
				same(t, "the overview file of "+who.name, cellsOf(t, &file), err, want)
			}
			all := counts.repeats()
			got, err := service.Repeats(t.Context(), who.access, 1, 1000)
			same(t, "repeats of "+who.name, got, err, model.RepeatFailures{Counted: counts.counted(everything), Failures: all, Page: 1, Pages: 1, All: len(all)})
			if len(all) < 2 {
				t.Errorf("%s has %d repeat failures", who.name, len(all))
			}
			got, err = service.Repeats(t.Context(), who.access, 2, 1)
			same(t, "the second repeat of "+who.name, got, err, model.RepeatFailures{Counted: counts.counted(everything), Failures: all[1:2], Page: 2, Pages: len(all), All: len(all)})
		})
	}
}
