package results

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	// SitesPage is how many sites the scores by site show at a time.
	SitesPage = 20
	// MaxColumns is how many checklists fit beside each other.
	MaxColumns = 6
	// RepeatsPage is how many repeat failures "See all" shows at a time.
	RepeatsPage = 50
	// lastFew is how many of the last audits a repeat failure is looked for in.
	lastFew = 4
)

// latest numbers the audits that count of each checklist at each site, from the newest on. It is followed by a condition.
const latest = `SELECT a.id, a.site_id, v.checklist_id, a.audit_date, a.started_at, row_number() OVER (PARTITION BY a.site_id, v.checklist_id ORDER BY a.audit_date DESC, a.started_at DESC, a.id DESC) AS n,
	count(*) OVER (PARTITION BY a.site_id, v.checklist_id) AS used` + from + counts

// Sites is a page of the sites that have an audit, with the latest one of each checklist. columns are the checklists to
// show, or none for the ones that are used most at the sites of the page.
func (s *Service) Sites(ctx context.Context, who access.Person, page int, columns []string) (model.SiteResults, error) {
	out := model.SiteResults{Checklists: []model.NamedChoice{}, Others: []model.NamedChoice{}, Sites: []model.LatestRow{}}
	return out, s.look(ctx, who, model.AuditFilter{}, func(a at) error {
		_, err := a.latestAt(&out, page, SitesPage, columns)
		return err
	})
}

// latestAt fills in a page of the sites, and returns the latest audit of every checklist there, also of the ones that
// are not shown.
func (a at) latestAt(out *model.SiteResults, page, size int, columns []string) ([]audit, error) {
	var err error
	if out.Counted, err = a.counted(nil); err != nil {
		return nil, err
	}
	if err := a.QueryRowContext(a, `SELECT count(DISTINCT a.site_id)`+from+counts+a.fits, a.args...).Scan(&out.All); err != nil {
		return nil, err
	}
	out.Page, out.Pages = paged(page, out.All, size)
	ids, err := a.sitesOn(out, size)
	if err != nil {
		return nil, err
	}
	used, audits, err := a.usedAt(ids, out)
	if err != nil {
		return nil, err
	}
	chosen := slices.DeleteFunc(slices.Clone(columns), func(id string) bool { return used[id] == 0 })
	all := out.Others
	if len(chosen) == 0 {
		slices.SortStableFunc(all, func(a, b model.NamedChoice) int { return cmp.Compare(used[b.ID], used[a.ID]) })
		for _, c := range first(all, MaxColumns) {
			chosen = append(chosen, c.ID)
		}
		slices.SortFunc(all, func(a, b model.NamedChoice) int { return byName(a.Name, b.Name, a.ID, b.ID) })
	}
	chosen = first(chosen, MaxColumns)
	out.Others = []model.NamedChoice{}
	for _, c := range all {
		if slices.Contains(chosen, c.ID) {
			out.Checklists = append(out.Checklists, c)
		} else {
			out.Others = append(out.Others, c)
		}
	}
	rows, err := a.audits("", ` AND a.id IN (SELECT value FROM json_each(?))`, db.List(audits))
	if err != nil {
		return nil, err
	}
	latest := map[[2]string]*model.ResultRow{}
	for i := range rows {
		latest[[2]string{rows[i].siteID, rows[i].checklistID}] = &rows[i].ResultRow
	}
	for i := range out.Sites {
		site := &out.Sites[i]
		var scores []*int
		for _, column := range out.Checklists {
			cell := latest[[2]string{site.ID, column.ID}]
			if cell != nil {
				scores = append(scores, cell.Score)
			}
			site.Latest = append(site.Latest, cell)
		}
		site.Average = average(scores...)
	}
	return rows, nil
}

// paged keeps a page within what there is.
func paged(page, all, size int) (int, int) {
	pages := max((all+size-1)/size, 1)
	return min(max(page, 1), pages), pages
}

// sitesOn fills in the sites of the page.
func (a at) sitesOn(out *model.SiteResults, size int) ([]string, error) {
	rows, err := a.QueryContext(a, `SELECT id, name FROM sites WHERE id IN (SELECT a.site_id`+from+counts+a.fits+`) ORDER BY name_key, id LIMIT ? OFFSET ?`,
		slices.Concat(a.args, []any{size, (out.Page - 1) * size})...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		site := model.LatestRow{Latest: []*model.ResultRow{}}
		if err := rows.Scan(&site.ID, &site.Name); err != nil {
			return nil, err
		}
		ids, out.Sites = append(ids, site.ID), append(out.Sites, site)
	}
	return ids, rows.Err()
}

// usedAt says how many audits of each checklist there are at some sites, and returns the ids of the latest ones. It
// fills in the checklists as the other ones.
func (a at) usedAt(sites []string, out *model.SiteResults) (map[string]int, []string, error) {
	rows, err := a.QueryContext(a, `SELECT l.id, c.id, c.name, l.used FROM (`+latest+a.fits+` AND a.site_id IN (SELECT value FROM json_each(?))) l JOIN checklists c ON c.id = l.checklist_id
		WHERE l.n = 1 ORDER BY c.name_key, c.id`, append(slices.Clone(a.args), db.List(sites))...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	used, audits := map[string]int{}, []string{}
	for rows.Next() {
		var id string
		var c model.NamedChoice
		var n int
		if err := rows.Scan(&id, &c.ID, &c.Name, &n); err != nil {
			return nil, nil, err
		}
		if used[c.ID] == 0 {
			out.Others = append(out.Others, c)
		}
		used[c.ID] += n
		audits = append(audits, id)
	}
	return used, audits, rows.Err()
}

// Repeats is a page of the questions that failed more than once in the last four audits of a checklist at a site. The
// ones that failed most come first, and of those the ones that failed last.
func (s *Service) Repeats(ctx context.Context, who access.Person, page, size int) (model.RepeatFailures, error) {
	out := model.RepeatFailures{Failures: []model.RepeatFailure{}}
	return out, s.look(ctx, who, model.AuditFilter{}, func(a at) error { return a.failuresOn(&out, page, size) })
}

func (a at) failuresOn(out *model.RepeatFailures, page, size int) error {
	var err error
	if out.Counted, err = a.counted(nil); err != nil {
		return err
	}
	for {
		if err := a.repeats(out, max(page, 1), size); err != nil {
			return err
		}
		if len(out.Failures) > 0 || page <= 1 {
			break
		}
		page = 1 // there are fewer by now
	}
	out.Page, out.Pages = paged(page, out.All, size)
	needed := make([]tallied, 0, len(out.Failures))
	for i := range out.Failures {
		f := &out.Failures[i]
		var section string
		if f.Last, section, err = a.lastOf(f); err != nil {
			return err
		}
		needed = append(needed, tallied{asked: asked{f.ChecklistID, f.QuestionID}, sectionID: section})
	}
	words, err := a.words(needed)
	if err != nil {
		return err
	}
	for i := range out.Failures {
		f := &out.Failures[i]
		f.ChecklistName, f.Text = words[f.ChecklistID].checklist, words[f.ChecklistID].questions[f.QuestionID].text
	}
	return nil
}

func (a at) repeats(out *model.RepeatFailures, page, size int) error {
	rows, err := a.QueryContext(a,
		`WITH l AS MATERIALIZED (SELECT * FROM (`+latest+a.fits+`) WHERE n <= ?)
		 SELECT l.checklist_id, l.site_id, i.name, r.question_id, count(*) AS failed, count(*) OVER ()
		 FROM l CROSS JOIN answer_results r INDEXED BY answer_results_failed ON r.audit_id = l.id AND r.failed = 1 JOIN sites i ON i.id = l.site_id JOIN checklists c ON c.id = l.checklist_id
		 GROUP BY l.checklist_id, l.site_id, r.question_id HAVING count(*) > 1
		 ORDER BY failed DESC, max(l.audit_date || l.started_at) DESC, i.name_key, i.id, c.name_key, c.id, r.question_id LIMIT ? OFFSET ?`, slices.Concat(a.args, []any{lastFew, size, (page - 1) * size})...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var f model.RepeatFailure
		if err := rows.Scan(&f.ChecklistID, &f.SiteID, &f.SiteName, &f.QuestionID, &f.Failed, &out.All); err != nil {
			return err
		}
		out.Failures = append(out.Failures, f)
	}
	return rows.Err()
}

// lastOf returns how a question went in the last few audits, the newest at the end, and a section that it was in.
func (a at) lastOf(f *model.RepeatFailure) ([]model.RepeatResult, string, error) {
	rows, err := a.QueryContext(a,
		`SELECT a.id, a.audit_date, r.section_id, r.passed, r.failed, r.not_applicable FROM (SELECT a.id, a.audit_date, a.started_at`+from+counts+a.fits+` AND a.site_id = ? AND v.checklist_id = ?`+newestFirst+` LIMIT ?) a
		 LEFT JOIN answer_results r ON r.audit_id = a.id AND r.question_id = ?`+newestFirst, slices.Concat(a.args, []any{f.SiteID, f.ChecklistID, lastFew, f.QuestionID})...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out, in := []model.RepeatResult{}, ""
	for rows.Next() {
		one := model.RepeatResult{How: model.AnswerHowNone}
		var section sql.NullString
		var passed, failed, notApplicable sql.NullBool
		if err := rows.Scan(&one.AuditID, &one.Date, &section, &passed, &failed, &notApplicable); err != nil {
			return nil, "", err
		}
		switch {
		case passed.Bool:
			one.How = model.AnswerHowPassed
		case failed.Bool:
			one.How = model.AnswerHowFailed
		case notApplicable.Bool:
			one.How = model.AnswerHowNotApplicable
		}
		if section.Valid {
			in = section.String
		}
		out = append(out, one)
	}
	slices.Reverse(out)
	return out, in, rows.Err()
}

// mostFailed is how many questions the phone lists.
const mostFailed = 5

// Insights is what the phone shows. The actions are not in it: they have a package of their own.
func (s *Service) Insights(ctx context.Context, who access.Person, kind model.PeriodKind, siteRows int, zone *time.Location) (model.Insights, error) {
	out := model.Insights{}
	var err error
	if out.Periods, err = s.periods(Asked{Kind: kind}, zone); err != nil {
		return out, err
	}
	return out, s.look(ctx, who, model.AuditFilter{}, func(a at) error {
		if out.Counted, err = a.counted(&out.Periods.This); err != nil {
			return err
		}
		this, before, err := a.both(out.Periods, "")
		if err != nil {
			return err
		}
		out.Summary = compared(this, before)
		sites := scores(grouped(this, before, bySite))
		out.Sites, out.SitesAll = first(sites, siteRows), len(sites)
		all, err := a.questions(model.Periods{This: out.Periods.This})
		if err != nil {
			return err
		}
		words, err := a.words(all)
		if err != nil {
			return err
		}
		failed := slices.DeleteFunc(answered(all, words), func(q model.QuestionRow) bool { return q.Failed == 0 })
		// Here the number counts and not the share, or one failure of a question that was asked once would come first.
		slices.SortStableFunc(failed, func(a, b model.QuestionRow) int { return cmp.Compare(b.Failed, a.Failed) })
		out.MostFailed = first(failed, mostFailed)
		return nil
	})
}
