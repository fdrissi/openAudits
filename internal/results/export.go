package results

import (
	"cmp"
	"context"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/sheets"
)

var comparedNames = map[model.ComparedBy]string{
	model.ComparedBySite: "Site", model.ComparedBySection: "Section", model.ComparedByQuestion: "Question", model.ComparedByPerson: "Person",
}

// Export writes the page of the trends as an Excel file with a sheet for each of its tables. It has every row, also the
// ones that the page shows only after a press.
func (s *Service) Export(ctx context.Context, who access.Person, asks TrendsAsked, zone *time.Location, from *audits.Service, out io.Writer) error {
	choices, err := s.Choices(ctx, who, from)
	if err != nil {
		return err
	}
	asks.ComparedRows, asks.QuestionRows, asks.AuditorRows, asks.AuditRows = math.MaxInt, math.MaxInt, math.MaxInt, math.MaxInt
	page, err := s.Trends(ctx, who, asks, zone)
	if err != nil {
		return err
	}
	this, before := daysText(page.Periods.This), daysText(page.Periods.Before)
	file, err := sheets.NewStream(out, sheets.Excel, "Summary", []sheets.Column{{Heading: "Summary", Width: 32}, {Heading: this, Width: 28}, {Heading: before, Width: 28}, {Heading: "Change", Width: 10}, {Heading: "Change in", Width: 14}})
	if err != nil {
		return err
	}
	defer file.Close()
	for _, row := range summaryRows(page, asks, choices) {
		if err := file.Add(row...); err != nil {
			return err
		}
	}

	name, what := cmp.Or(comparedNames[asks.By], labelOf(choices, string(asks.By))), "Average score"
	of := "Audits with a score"
	columns, inChecklist := []sheets.Column{{Heading: name, Width: 40}}, asks.By == model.ComparedBySection || asks.By == model.ComparedByQuestion
	if inChecklist {
		columns, what, of = append(columns, sheets.Column{Heading: "Checklist", Width: 28}), "Answers that passed", "Answers that passed or failed"
	}
	if err := file.Next("Comparison", append(columns, sheets.Column{Heading: what + ", " + this, Width: 28}, sheets.Column{Heading: what + ", " + before, Width: 28}, sheets.Column{Heading: "Change in points", Width: 16},
		sheets.Column{Heading: of + ", " + this, Width: 28}, sheets.Column{Heading: of + ", " + before, Width: 28})); err != nil {
		return err
	}
	for _, r := range page.Compared {
		row := []any{cmp.Or(r.Name, "Not filled in")}
		if inChecklist {
			row = append(row, r.ChecklistName)
		}
		if err := file.Add(append(row, percent(r.This), percent(r.Before), number(r.Change), r.Of, r.OfBefore)...); err != nil {
			return err
		}
	}

	if err := file.Next("Questions", []sheets.Column{{Heading: "Question", Width: 60}, {Heading: "Checklist", Width: 28}, {Heading: "Section", Width: 24}, {Heading: "Passed", Width: 10}, {Heading: "Failed", Width: 10}, {Heading: "N/A", Width: 10},
		{Heading: "Share failed", Width: 14}}); err != nil {
		return err
	}
	for _, q := range page.Questions {
		if err := file.Add(q.Text, q.ChecklistName, q.SectionName, q.Passed, q.Failed, q.NotApplicable, percent(q.ShareFailed)); err != nil {
			return err
		}
	}

	if err := file.Next("Auditors", []sheets.Column{{Heading: "Auditor", Width: 28}, {Heading: "Audits", Width: 10}, {Heading: "Average score", Width: 14}, {Heading: "Average score, " + before, Width: 28}, {Heading: "Change in points", Width: 16},
		{Heading: "Failed questions", Width: 16}, {Heading: "Critical failures", Width: 16}}); err != nil {
		return err
	}
	for _, a := range page.Auditors {
		if err := file.Add(a.Name, a.This.Audits, percent(a.This.Score), percent(a.Before.Score), number(a.Change), a.This.Failed, a.This.Critical); err != nil {
			return err
		}
	}

	if err := file.Next("Audits", []sheets.Column{{Heading: "Date", Width: 14}, {Heading: "Checklist", Width: 28}, {Heading: "Site", Width: 28}, {Heading: "Auditor", Width: 28}, {Heading: "Score", Width: 10},
		{Heading: "Failed questions", Width: 16}, {Heading: "Critical failures", Width: 16}}); err != nil {
		return err
	}
	for _, a := range page.Audits {
		if err := file.Add(sheets.Day(a.Date), a.ChecklistName, a.SiteName, a.AuditorName, percent(a.Score), a.Failed, a.Critical); err != nil {
			return err
		}
	}
	return file.Finish()
}

// summaryRows has the figures of the summary, and under them what they are of.
func summaryRows(page model.Trends, asks TrendsAsked, choices model.ResultChoices) [][]any {
	this, before := page.Summary.This, page.Summary.Before
	rows := [][]any{
		{"Average score", percent(this.Score), percent(before.Score), number(page.Summary.Change), "points"},
		{"Audits", this.Audits, before.Audits, this.Audits - before.Audits, "audits"},
		{"Audits without a score", this.WithoutScore, before.WithoutScore, this.WithoutScore - before.WithoutScore, "audits"},
		{"Failed questions", this.Failed, before.Failed, this.Failed - before.Failed, "questions"},
		{"Critical failures", this.Critical, before.Critical, this.Critical - before.Critical, "questions"},
		{},
	}
	if page.Periods.Unfinished {
		rows = append(rows, []any{"This period is not over", "It is compared with the same days of the one before."})
	}
	rows = append(rows, countedRows(page.Counted)...)
	f := asks.Filter
	for _, one := range []struct {
		name, id string
		from     []model.NamedChoice
	}{{"Department", f.DepartmentID, choices.Departments}, {"Checklist", f.ChecklistID, choices.Checklists}, {"Site", f.SiteID, choices.Sites}, {"Auditor", f.AuditorID, choices.Auditors}} {
		if one.id != "" {
			n := slices.IndexFunc(one.from, func(c model.NamedChoice) bool { return c.ID == one.id })
			name := "Not found"
			if n >= 0 {
				name = one.from[n].Name
			}
			rows = append(rows, []any{one.name, name})
		}
	}
	switch f.Result {
	case model.AuditResultFailed:
		rows = append(rows, []any{"Result", "Failed audits only"})
	case model.AuditResultNotFailed:
		rows = append(rows, []any{"Result", "No failed audits"})
	}
	for _, id := range slices.Sorted(maps.Keys(f.Fields)) {
		rows = append(rows, []any{labelOf(choices, id), f.Fields[id]})
	}
	if asks.Tag != "" {
		rows = append(rows, []any{"Questions with the report tag", asks.Tag})
	}
	if search := strings.TrimSpace(asks.Search); search != "" {
		rows = append(rows, []any{"Questions with", search})
	}
	return rows
}

// countedRows say which audits the figures are not of.
func countedRows(counted model.Counted) (rows [][]any) {
	if counted.Waiting > 0 {
		rows = append(rows, []any{"Waiting for approval, not counted", counted.Waiting})
	}
	if counted.SentBack > 0 {
		rows = append(rows, []any{"Sent back, not counted", counted.SentBack})
	}
	if counted.Limited {
		rows = append(rows, []any{"Access", "Only the sites and checklists that you may see"})
	}
	return rows
}

var howNames = map[model.AnswerHow]string{
	model.AnswerHowPassed: "Pass", model.AnswerHowFailed: "Fail", model.AnswerHowNotApplicable: "N/A", model.AnswerHowNone: "No answer",
}

// ExportOverview writes the scores by site and the repeat failures as an Excel file, those of every page. columns are
// the checklists on screen. The latest audits have the other ones too.
func (s *Service) ExportOverview(ctx context.Context, who access.Person, columns []string, out io.Writer) error {
	sites := model.SiteResults{Checklists: []model.NamedChoice{}}
	var latest []audit
	var repeats model.RepeatFailures
	err := s.look(ctx, who, model.AuditFilter{}, func(a at) error {
		var err error
		if latest, err = a.latestAt(&sites, 1, math.MaxInt32, columns); err != nil {
			return err
		}
		return a.failuresOn(&repeats, 1, math.MaxInt32)
	})
	if err != nil {
		return err
	}
	head := []sheets.Column{{Heading: "Site", Width: 32}}
	for _, c := range sites.Checklists {
		head = append(head, sheets.Column{Heading: c.Name, Width: 20})
	}
	file, err := sheets.NewStream(out, sheets.Excel, "Score by site", append(head, sheets.Column{Heading: "Average of these", Width: 18}))
	if err != nil {
		return err
	}
	defer file.Close()
	for _, site := range sites.Sites {
		row := []any{site.Name}
		for _, a := range site.Latest {
			var cell any
			if a != nil {
				cell = percent(a.Score)
				if cell == nil {
					cell = "No score"
				}
			}
			row = append(row, cell)
		}
		if err := file.Add(append(row, percent(site.Average))...); err != nil {
			return err
		}
	}
	if notes := countedRows(sites.Counted); len(notes) > 0 {
		for _, row := range append([][]any{{}}, notes...) {
			if err := file.Add(row...); err != nil {
				return err
			}
		}
	}

	if err := file.Next("Latest audits", []sheets.Column{{Heading: "Site", Width: 32}, {Heading: "Checklist", Width: 28}, {Heading: "Date", Width: 14}, {Heading: "Auditor", Width: 28}, {Heading: "Score", Width: 10},
		{Heading: "Failed questions", Width: 16}, {Heading: "N/A", Width: 10}, {Heading: "Critical failures", Width: 16}}); err != nil {
		return err
	}
	slices.SortFunc(latest, func(a, b audit) int {
		return cmp.Or(byName(a.SiteName, b.SiteName, a.siteID, b.siteID), byName(a.ChecklistName, b.ChecklistName, a.checklistID, b.checklistID))
	})
	for _, a := range latest {
		if err := file.Add(a.SiteName, a.ChecklistName, sheets.Day(a.Date), a.AuditorName, percent(a.Score), a.Failed, a.NotApplicable, a.Critical); err != nil {
			return err
		}
	}

	if err := file.Next("Repeat failures", []sheets.Column{{Heading: "Question", Width: 60}, {Heading: "Site", Width: 32}, {Heading: "Checklist", Width: 28}, {Heading: "Times failed", Width: 14}, {Heading: "Of the last audits", Width: 18},
		{Heading: "Last audit", Width: 14}, {Heading: "One before", Width: 14}, {Heading: "Two before", Width: 14}, {Heading: "Three before", Width: 14}}); err != nil {
		return err
	}
	for _, f := range repeats.Failures {
		row := []any{f.Text, f.SiteName, f.ChecklistName, f.Failed, len(f.Last)}
		for _, last := range slices.Backward(f.Last) {
			row = append(row, howNames[last.How])
		}
		if err := file.Add(row...); err != nil {
			return err
		}
	}
	return file.Finish()
}

func labelOf(choices model.ResultChoices, field string) string {
	for _, f := range choices.Fields {
		if f.ID == field {
			return f.Label
		}
	}
	return "Not found"
}

func daysText(in model.DayRange) string {
	const layout = "2 Jan 2006"
	from, _ := time.Parse(time.DateOnly, in.From)
	to, _ := time.Parse(time.DateOnly, in.To)
	if from.Equal(to) {
		return from.Format(layout)
	}
	return from.Format(layout) + " to " + to.Format(layout)
}

func percent(of *int) any {
	if of == nil {
		return nil
	}
	return sheets.Percent(*of)
}

func number(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}
