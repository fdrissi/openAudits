package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	// PageSize is how many audits a list shows at a time.
	PageSize = 50
	// MaxChosen is how many audits can be selected at once.
	MaxChosen = 20_000
	// MaxTogether is how many of them can go into one zip or be emailed at once.
	MaxTogether = 200
	// MaxDays is how many of the last days a list can be of.
	MaxDays = 3650
)

// ErrNoPage is for a mark that is not one of a page.
var ErrNoPage = errors.New("there is no such page")

// The tables that a filter needs, with everything that a row shows.
const listed = ` FROM audits a
	JOIN checklist_versions v ON v.id = a.checklist_version_id
	JOIN checklists c ON c.id = v.checklist_id
	JOIN sites s ON s.id = a.site_id
	JOIN users u ON u.id = a.auditor_id
	WHERE `

// rowColumns are what an AuditRow is read from, by rowFields.
const rowColumns = `a.id, c.id, c.name, s.id, s.name, coalesce(s.department_id, ''), u.id, trim(u.first_name || ' ' || u.last_name), a.audit_date, a.status, a.started_at, a.finished_at,
	a.score, a.result, a.passed, a.failed, a.not_applicable, a.unanswered, a.critical,
	iif(a.status = 'waiting', coalesce((SELECT trim(w.first_name || ' ' || w.last_name) FROM audit_approvals p JOIN users w ON w.id = p.asked_id WHERE p.audit_id = a.id AND p.round = a.rounds), ''), ''),
	(SELECT json_group_array(json_object('id', x.field_id, 'label', w.label, 'value', x.value) ORDER BY f.place, f.id)` + fieldsHere + `a.id AND f.in_list = 1)`

// scanRow reads the rowColumns, and what was asked for after them into more.
func scanRow(rows *sql.Rows, more ...any) (model.AuditRow, error) {
	var r model.AuditRow
	var critical, fields string
	if err := rows.Scan(append([]any{&r.ID, &r.ChecklistID, &r.ChecklistName, &r.SiteID, &r.SiteName, &r.DepartmentID, &r.AuditorID, &r.AuditorName, &r.Date, &r.Status, &r.StartedAt, &r.FinishedAt,
		&r.Score, &r.Result, &r.Passed, &r.Failed, &r.NotApplicable, &r.Unanswered, &critical, &r.AskedName, &fields}, more...)...); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(fields), &r.Fields); err != nil {
		return r, err
	}
	return r, json.Unmarshal([]byte(critical), &r.Critical)
}

// matching is everything that a filter means for one person.
func (s *Service) matching(ctx context.Context, q db.Queryer, who access.Person, f model.AuditFilter) (string, []any, error) {
	where, args, err := s.condition(ctx, q, who, f)
	if f.Status != "" {
		where += ` AND a.status = ?`
		args = append(args, f.Status)
	}
	return where, args, err
}

// condition is the same but for the status: a list counts every one of them.
func (s *Service) condition(ctx context.Context, q db.Queryer, who access.Person, f model.AuditFilter) (string, []any, error) {
	seen, args := Seen(who, `v.checklist_id`)
	where := `a.company_id = ? AND ` + seen
	args = append([]any{who.CompanyID}, args...)
	add := func(condition string, more ...any) {
		where += ` AND ` + condition
		args = append(args, more...)
	}
	if f.Archived {
		add(`a.archived_at IS NOT NULL`)
	} else {
		add(`a.archived_at IS NULL`)
	}
	for _, word := range strings.Fields(strings.ToLower(f.Search)) {
		add(`instr(fold(c.name || char(10) || s.name || char(10) || u.first_name || ' ' || u.last_name), ?) > 0`, word)
	}
	days, more, err := Within(ctx, q, who.CompanyID, s.now(), f)
	if err != nil {
		return "", nil, err
	}
	narrow, others := Narrow(f)
	return where + days + narrow, slices.Concat(args, more, others), nil
}

// Within is what a filter says about the day of an audit a at the site s, to add to a condition.
func Within(ctx context.Context, q db.Queryer, companyID string, now time.Time, f model.AuditFilter) (string, []any, error) {
	where, args := ``, []any{}
	add := func(condition string, more ...any) {
		where += ` AND ` + condition
		args = append(args, more...)
	}
	if f.Days > 0 {
		today, _, err := companies.Today(ctx, q, companyID, now)
		if err != nil {
			return "", nil, err
		}
		first, last, from := "", "", map[string]string{}
		for zone, day := range today {
			on, err := time.Parse(time.DateOnly, day)
			if err != nil {
				return "", nil, err
			}
			day = on.AddDate(0, 0, 1-f.Days).Format(time.DateOnly)
			from[zone] = day
			if first == "" || day < first {
				first = day
			}
			last = max(last, day)
		}
		body, err := json.Marshal(from)
		if err != nil {
			return "", nil, err
		}
		// Only at the few that are of the day on which it begins at some sites and not at others the site matters.
		add(`a.audit_date >= ? AND (a.audit_date >= ? OR a.audit_date >= (SELECT t.value FROM json_each(?) t WHERE t.key = s.time_zone))`, first, last, string(body))
	}
	if f.From != "" {
		add(`a.audit_date >= ?`, f.From)
	}
	if f.To != "" {
		add(`a.audit_date <= ?`, f.To)
	}
	return where, args, nil
}

// Narrow is what a filter says about the site, the checklist, the auditor, the result and the extra fields of an audit a
// at the site s with the version v, to add to a condition.
func Narrow(f model.AuditFilter) (string, []any) {
	where, args := ``, []any{}
	add := func(condition string, more ...any) {
		where += ` AND ` + condition
		args = append(args, more...)
	}
	for _, one := range []struct{ column, id string }{{`s.department_id`, f.DepartmentID}, {`a.site_id`, f.SiteID}, {`v.checklist_id`, f.ChecklistID}, {`a.auditor_id`, f.AuditorID}} {
		if one.id != "" {
			add(one.column+` = ?`, one.id)
		}
	}
	switch f.Result {
	case model.AuditResultFailed:
		add(`a.status IN ('waiting', 'finished') AND a.result = 'failed'`)
	case model.AuditResultNotFailed:
		add(`a.status IN ('waiting', 'finished') AND a.result <> 'failed'`)
	}
	for id, says := range f.Fields {
		says, more := fieldFilter(id, says)
		add(says, more...)
	}
	return where, args
}

const newestFirst = ` ORDER BY a.audit_date DESC, a.started_at DESC, a.id DESC`

// List returns the audits that match and that this person may see, newest first. after is the Next of the page before,
// or empty for the first one. A page begins where the one before ended, also when audits came in since.
func (s *Service) List(ctx context.Context, who access.Person, f model.AuditFilter, after string) (model.AuditList, error) {
	list := model.AuditList{Audits: []model.AuditRow{}}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // so that the counts and the list are of one moment
	if err != nil {
		return list, err
	}
	defer tx.Rollback()
	where, args, err := s.condition(ctx, tx, who, f)
	if err != nil {
		return list, err
	}
	err = tx.QueryRowContext(ctx,
		`SELECT count(*), count(*) FILTER (WHERE a.status = 'in_progress'), count(*) FILTER (WHERE a.status = 'waiting'), count(*) FILTER (WHERE a.status = 'sent_back'), count(*) FILTER (WHERE a.status = 'finished')`+listed+where, args...).
		Scan(&list.All, &list.InProgress, &list.Waiting, &list.SentBack, &list.Finished)
	if err != nil {
		return list, err
	}
	if f.Status != "" {
		where += ` AND a.status = ?`
		args = append(args, f.Status)
	}
	if after != "" {
		mark := strings.Split(after, "|")
		if len(mark) != 3 {
			return list, ErrNoPage
		}
		where += ` AND (a.audit_date, a.started_at, a.id) < (?, ?, ?)`
		args = append(args, mark[0], mark[1], mark[2])
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+rowColumns+listed+where+newestFirst+` LIMIT ?`, append(args, PageSize+1)...)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		if n := len(list.Audits); n == PageSize {
			last := list.Audits[n-1]
			list.Next = strings.Join([]string{last.Date, last.StartedAt, last.ID}, "|")
			break
		}
		r, err := scanRow(rows)
		if err != nil {
			return list, err
		}
		list.Audits = append(list.Audits, r)
	}
	return list, rows.Err()
}

// IDs returns all that a filter finds, for "select all". It is not only what a page shows.
func (s *Service) IDs(ctx context.Context, who access.Person, f model.AuditFilter) (model.AuditIDs, error) {
	out := model.AuditIDs{IDs: []string{}}
	where, args, err := s.matching(ctx, s.db.Read, who, f)
	if err != nil {
		return out, err
	}
	rows, err := s.db.Read.QueryContext(ctx, `SELECT a.id, count(*) OVER ()`+listed+where+newestFirst+` LIMIT ?`, append(args, MaxChosen)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &out.Total); err != nil {
			return out, err
		}
		out.IDs = append(out.IDs, id)
	}
	return out, rows.Err()
}

// Choices is what the audits that this person sees can be filtered by, with the ones in the archive.
func (s *Service) Choices(ctx context.Context, who access.Person) (model.AuditChoices, error) {
	seen, args := Seen(who, `v.checklist_id`)
	return s.choices(ctx, who, seen, args)
}

// CountedChoices is the same for the audits that the figures are of.
func (s *Service) CountedChoices(ctx context.Context, who access.Person) (model.AuditChoices, error) {
	return s.resultChoices(ctx, who, `a.status = 'finished'`)
}

// PhotoChoices is the same for the audits that the photos are of.
func (s *Service) PhotoChoices(ctx context.Context, who access.Person) (model.AuditChoices, error) {
	return s.resultChoices(ctx, who, `a.status IN ('finished', 'waiting')`)
}

func (s *Service) resultChoices(ctx context.Context, who access.Person, status string) (model.AuditChoices, error) {
	seen, args := who.Filter(model.MaySeeResults, `a.site_id`, `v.checklist_id`)
	return s.choices(ctx, who, status+` AND a.archived_at IS NULL AND `+seen, args)
}

func (s *Service) choices(ctx context.Context, who access.Person, seen string, places []any) (model.AuditChoices, error) {
	out := model.AuditChoices{Departments: []model.NamedChoice{}, Sites: []model.NamedChoice{}, Checklists: []model.NamedChoice{}, Auditors: []model.NamedChoice{}, Fields: []model.FieldChoice{}}
	args := append([]any{who.CompanyID}, places...)
	// One pass over the audits for all four.
	rows, err := s.db.Read.QueryContext(ctx,
		`WITH mine AS MATERIALIZED (SELECT DISTINCT a.site_id, v.checklist_id, a.auditor_id FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.company_id = ? AND `+seen+`)
		 SELECT 1, d.id, d.name, fold(d.name) AS sorted FROM departments d WHERE d.id IN (SELECT s.department_id FROM mine m JOIN sites s ON s.id = m.site_id)
		 UNION ALL SELECT 2, s.id, s.name, s.name_key FROM sites s WHERE s.id IN (SELECT site_id FROM mine)
		 UNION ALL SELECT 3, c.id, c.name, c.name_key FROM checklists c WHERE c.id IN (SELECT checklist_id FROM mine)
		 UNION ALL SELECT 4, u.id, trim(u.first_name || ' ' || u.last_name), fold(u.first_name || ' ' || u.last_name) FROM users u WHERE u.id IN (SELECT auditor_id FROM mine)
		 ORDER BY 1, sorted, 2`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	into := []*[]model.NamedChoice{&out.Departments, &out.Sites, &out.Checklists, &out.Auditors}
	for rows.Next() {
		var kind int
		var choice model.NamedChoice
		var sorted string
		if err := rows.Scan(&kind, &choice.ID, &choice.Name, &sorted); err != nil {
			return out, err
		}
		*into[kind-1] = append(*into[kind-1], choice)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Fields, err = s.fieldChoices(ctx, who, seen, places)
	return out, err
}
