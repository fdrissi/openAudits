package actions

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	perPage = 50
	// maxOffline is how many open actions of their own a phone keeps for when it is offline.
	maxOffline = 500
)

// days knows which day it is now at each site of a company.
type days struct {
	// account is for a site without a time zone.
	account *time.Location
	// today is by the time zone of the site as it is stored, as JSON for a query. first and last are the earliest and
	// the latest of them.
	today       string
	first, last string
}

func (d *days) zone(stored string) *time.Location { return companies.ZoneOf(stored, d.account) }

// zoneOf is for a zone that went through days.zone before.
func zoneOf(name string) *time.Location { return companies.ZoneOf(name, time.UTC) }

func (s *Service) days(ctx context.Context, q db.Queryer, companyID string) (*days, error) {
	today, account, err := companies.Today(ctx, q, companyID, s.now())
	if err != nil {
		return nil, err
	}
	d := &days{account: account}
	for _, day := range today {
		if d.first == "" || day < d.first {
			d.first = day
		}
		d.last = max(d.last, day)
	}
	body, err := json.Marshal(today)
	d.today = string(body)
	return d, err
}

// tab is the condition for one tab. The list and the count both use it.
func (d *days) tab(tab model.ActionTab) (string, []any) {
	switch tab {
	case model.ActionTabAll:
		return `1`, nil
	case model.ActionTabOverdue:
		// Only the few that are due on the day that is over at some sites and not at others have to be looked up.
		return `a.status IN ('open', 'in_progress') AND a.due_date < ? AND (a.due_date < ? OR a.due_date <
			(SELECT t.value FROM audits i JOIN sites j ON j.id = i.site_id JOIN json_each(?) t ON t.key = j.time_zone WHERE i.id = a.audit_id))`,
			[]any{d.last, d.first, d.today}
	case model.ActionTabWaiting:
		return `a.status = 'waiting'`, nil
	case model.ActionTabDone:
		return `a.status = 'closed'`, nil
	}
	return `a.status IN ('open', 'in_progress')`, nil
}

// Filter says which of the actions that a person sees are meant. What is empty leaves nothing out.
type Filter struct {
	Tab model.ActionTab
	// Mine leaves only what this person has to fix.
	Mine   bool
	Search string
	SiteID string
	// Fixer is the id of a person, or the email of somebody outside.
	Fixer string
	// Priority is a name: a checklist can have its own one with the name of another.
	Priority string
}

// condition is everything of a filter except the tab, which is what the counts are of.
func (f Filter) condition(who Who) (string, []any) {
	where, args := ``, []any{}
	add := func(condition string, more ...any) {
		where += ` AND ` + condition
		args = append(args, more...)
	}
	if f.Mine {
		add(`a.fixer_user_id = ?`, who.ID)
	}
	if words := strings.ToLower(strings.TrimSpace(f.Search)); words != "" {
		add(`(instr(a.search_key, ?) > 0
			OR a.audit_id IN (SELECT i.id FROM sites j JOIN audits i ON i.site_id = j.id WHERE j.company_id = ? AND instr(j.name_key, ?) > 0)
			OR a.fixer_user_id IN (SELECT u.id FROM users u WHERE u.company_id = ? AND instr(fold(u.first_name || ' ' || u.last_name), ?) > 0)
			OR a.fixer_email IN (SELECT o.email FROM fixers o WHERE o.company_id = ? AND o.user_id IS NULL AND o.archived_at IS NULL AND instr(o.name_key, ?) > 0)
			OR instr(a.fixer_email, ?) > 0)`, words, who.CompanyID, words, who.CompanyID, words, who.CompanyID, words, words)
	}
	if f.SiteID != "" {
		add(`a.audit_id IN (SELECT i.id FROM audits i WHERE i.site_id = ?)`, f.SiteID)
	}
	switch {
	case strings.Contains(f.Fixer, "@"):
		add(`a.fixer_email = ?`, f.Fixer)
	case f.Fixer != "":
		add(`a.fixer_user_id = ?`, f.Fixer)
	}
	if f.Priority != "" {
		add(`a.priority_name = ?`, f.Priority)
	}
	return where, args
}

// all is the whole condition of a filter, for the list and for everything else that is about what it shows.
func (f Filter) all(who Who, days *days) (string, []any) {
	where, args := f.condition(who)
	tab, more := days.tab(f.Tab)
	return where + ` AND ` + tab, append(args, more...)
}

// List is one page of what a filter shows, and how many every tab has with it.
func (s *Service) List(ctx context.Context, who Who, filter Filter, from int) (model.ActionList, error) {
	list := model.ActionList{Actions: []model.ActionRow{}}
	tx, err := s.db.Read.BeginTx(ctx, nil) // so that the counts and the list are of one moment
	if err != nil {
		return list, err
	}
	defer tx.Rollback()
	days, err := s.days(ctx, tx, who.CompanyID)
	if err != nil {
		return list, err
	}

	if list.Counts, err = counts(ctx, tx, who, days, filter); err != nil {
		return list, err
	}

	where, whereArgs := who.seen()
	condition, args := filter.all(who, days)
	rest := ` ORDER BY ` + order(filter.Tab) + ` LIMIT ? OFFSET ?`
	args = append(args, perPage, max(from, 0))
	if filter.Tab == model.ActionTabAll {
		// No index has this order. The page is found first, so that sites and names are looked up for only 50 actions.
		condition, args = ` AND a.id IN (SELECT a.id FROM actions a WHERE `+where+condition+rest+`)`, append(slices.Clone(whereArgs), args...)
		rest = ` ORDER BY ` + order(filter.Tab)
	}
	found, err := s.read(ctx, tx, who, days, condition+rest, args...)
	for _, a := range found {
		list.Actions = append(list.Actions, a.ActionRow)
	}
	return list, err
}

// Counts is how many actions every tab has with a filter.
func (s *Service) Counts(ctx context.Context, who Who, filter Filter) (model.ActionCounts, error) {
	days, err := s.days(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return model.ActionCounts{}, err
	}
	return counts(ctx, s.db.Read, who, days, filter)
}

func counts(ctx context.Context, q db.Queryer, who Who, days *days, filter Filter) (model.ActionCounts, error) {
	var out model.ActionCounts
	where, whereArgs := who.seen()
	query, args := `SELECT `, []any{}
	for i, t := range []model.ActionTab{model.ActionTabOverdue, model.ActionTabOpen, model.ActionTabWaiting, model.ActionTabDone} {
		if i > 0 {
			query += `, `
		}
		condition, more := days.tab(t)
		query += `count(*) FILTER (WHERE ` + condition + `)`
		args = append(args, more...)
	}
	only, onlyArgs := filter.condition(who)
	args = append(append(args, whereArgs...), onlyArgs...)
	return out, q.QueryRowContext(ctx, query+` FROM actions a WHERE `+where+only, args...).Scan(&out.Overdue, &out.Open, &out.Waiting, &out.Done)
}

// order puts what is due first at the top, and what was closed last. All of them together begin with the open ones.
func order(tab model.ActionTab) string {
	switch tab {
	case model.ActionTabDone:
		return `a.closed_at DESC, a.id DESC`
	case model.ActionTabAll:
		return `a.status = 'closed', a.closed_at DESC, a.due_date, a.id`
	}
	return `a.due_date, a.id`
}

// Choices is what the actions that this person sees can be filtered by.
func (s *Service) Choices(ctx context.Context, who Who) (model.ActionChoices, error) {
	out := model.ActionChoices{Sites: []model.NamedChoice{}, Fixers: []model.NamedChoice{}, Priorities: []string{}}
	seen, args := who.seen()
	read := func(into *[]model.NamedChoice, query string, args ...any) error {
		rows, err := s.db.Read.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var choice model.NamedChoice
			if err := rows.Scan(&choice.ID, &choice.Name); err != nil {
				return err
			}
			*into = append(*into, choice)
		}
		return rows.Err()
	}
	var priorities []model.NamedChoice
	err := errors.Join(
		read(&out.Sites, `SELECT s.id, s.name FROM sites s WHERE s.company_id = ? AND s.id IN (SELECT i.site_id FROM audits i WHERE i.id IN (SELECT a.audit_id FROM actions a WHERE `+seen+`))
			ORDER BY s.name_key, s.id`, append([]any{who.CompanyID}, args...)...),
		read(&out.Fixers, `SELECT t.id, coalesce(trim(u.first_name || ' ' || u.last_name), x.name, t.id) AS shown
			FROM (SELECT DISTINCT coalesce(a.fixer_user_id, a.fixer_email) AS id FROM actions a WHERE `+seen+`) t LEFT JOIN users u ON u.id = t.id
			LEFT JOIN fixers x ON x.company_id = ? AND x.email = t.id AND x.user_id IS NULL AND x.archived_at IS NULL ORDER BY fold(shown), t.id`, append(args, who.CompanyID)...),
		read(&priorities, `SELECT '', a.priority_name FROM actions a LEFT JOIN priorities p ON p.id = a.priority_id WHERE `+seen+` GROUP BY a.priority_name ORDER BY min(p.place), fold(a.priority_name)`, args...))
	for _, p := range priorities {
		out.Priorities = append(out.Priorities, p.Name)
	}
	return out, err
}

// Mine is what a phone keeps for when it is offline: everything about the actions that this person still has to fix.
func (s *Service) Mine(ctx context.Context, who Who) ([]model.ActionDetail, error) {
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	days, err := s.days(ctx, tx, who.CompanyID)
	if err != nil {
		return nil, err
	}
	found, err := s.read(ctx, tx, who, days, ` AND a.fixer_user_id = ? AND a.status <> 'closed' ORDER BY a.due_date, a.id LIMIT ?`, who.ID, maxOffline)
	if err != nil {
		return nil, err
	}
	return s.details(ctx, tx, who, found)
}

// Get is everything about one action.
func (s *Service) Get(ctx context.Context, who Who, id string) (model.ActionDetail, error) {
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return model.ActionDetail{}, err
	}
	defer tx.Rollback()
	return s.detail(ctx, tx, who, id)
}

func (s *Service) detail(ctx context.Context, q db.Queryer, who Who, id string) (model.ActionDetail, error) {
	a, err := s.find(ctx, q, who, id)
	if err != nil {
		return model.ActionDetail{}, err
	}
	out, err := s.details(ctx, q, who, []action{a})
	if err != nil {
		return model.ActionDetail{}, err
	}
	if a.May.Approve {
		if out[0].RemindedAt, out[0].EmailProblem, err = lastMail(ctx, q, a); err != nil {
			return model.ActionDetail{}, err
		}
	}
	return out[0], nil
}

// Fixed is what was fixed of the actions of one audit, of those that this person sees, each with the photos of its
// last fix. One that was sent back or opened again is not fixed.
func (s *Service) Fixed(ctx context.Context, who Who, auditID string) ([]model.FixedAction, error) {
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	days, err := s.days(ctx, tx, who.CompanyID)
	if err != nil {
		return nil, err
	}
	found, err := s.read(ctx, tx, who, days, ` AND a.audit_id = ? AND a.status IN ('waiting', 'closed') AND a.fixed_on IS NOT NULL ORDER BY a.id`, auditID)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	details, err := s.details(ctx, tx, who, found)
	if err != nil {
		return nil, err
	}
	out := make([]model.FixedAction, len(details))
	for i, d := range details {
		photos := lastPhotos(d)
		out[i] = model.FixedAction{ActionID: d.ID, On: d.FixedOn, Waiting: d.Status == model.ActionStatusWaiting, Photos: photos}
	}
	return out, nil
}

// lastPhotos are those of the last fix. A fix that was sent back needs no new one, so when it brought none they are
// those of the last step before it that has some.
func lastPhotos(d model.ActionDetail) []model.ActionPhoto {
	photos, fixed := []model.ActionPhoto{}, false
	for _, e := range slices.Backward(d.Events) {
		fixed = fixed || e.What == model.ActionStepFixed
		if !fixed {
			continue
		}
		for _, p := range d.Fix {
			if p.EventID == e.ID {
				photos = append(photos, p)
			}
		}
		if len(photos) > 0 {
			break
		}
	}
	return photos
}

// details adds the photos, the history and the open request to actions.
func (s *Service) details(ctx context.Context, q db.Queryer, who Who, found []action) ([]model.ActionDetail, error) {
	out := make([]model.ActionDetail, len(found))
	at, ids := map[string]int{}, make([]string, len(found))
	for i, a := range found {
		at[a.ID], ids[i] = i, a.ID
		out[i] = model.ActionDetail{ActionRow: a.ActionRow, AuditID: a.auditID, FixerUserID: a.fixerUserID, FixerEmail: a.fixerEmail,
			ByLink: !a.login && a.reachable, Problem: []model.ActionPhoto{}, Fix: []model.ActionPhoto{}, Events: []model.ActionEvent{}}
		if a.Status == waiting && !who.byLink() {
			out[i].AskedName = a.askedName
		}
		if who.byLink() {
			out[i].AuditID, out[i].FixerUserID, out[i].FixerEmail, out[i].FixerName, out[i].ByLink = "", "", "", "", false
		}
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}

	rows, err := q.QueryContext(ctx,
		`SELECT a.id, f.id, f.width, f.height, f.marks, coalesce(f.event_id, ''), f.taken_at AS taken FROM json_each(?1) l JOIN actions a ON a.id = l.value
		 JOIN files f ON f.audit_id = a.audit_id AND f.question_id = a.question_id AND f.kind = 'photo' WHERE f.archived_at IS NULL AND f.stored_at IS NOT NULL
		 UNION ALL
		 SELECT f.action_id, f.id, f.width, f.height, f.marks, f.event_id, f.taken_at FROM json_each(?1) l JOIN files f ON f.action_id = l.value WHERE f.archived_at IS NULL AND f.event_id IS NOT NULL
		 ORDER BY taken, 2`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, marks, taken string
		var p model.ActionPhoto
		if err := rows.Scan(&id, &p.ID, &p.Width, &p.Height, &marks, &p.EventID, &taken); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(marks), &p.Marks); err != nil {
			return nil, err
		}
		if d := &out[at[id]]; p.EventID == "" {
			d.Problem = append(d.Problem, p)
		} else {
			d.Fix = append(d.Fix, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.QueryContext(ctx,
		`SELECT e.action_id, e.id, e.what, e.status, e.text, coalesce(e.date, ''), coalesce(e.answer, ''), e.at, coalesce(e.phone_at, ''),
		   coalesce(e.user_id, ''), coalesce(e.email, ''), coalesce(trim(u.first_name || ' ' || u.last_name), ''), coalesce(r.state, '')
		 FROM json_each(?) l JOIN action_events e ON e.action_id = l.value LEFT JOIN users u ON u.id = e.user_id LEFT JOIN action_requests r ON r.id = e.id
		 ORDER BY e.action_id, e.rev`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, userID, email, state string
		var e model.ActionEvent
		if err := rows.Scan(&id, &e.ID, &e.What, &e.Status, &e.Text, &e.Date, &e.Answer, &e.At, &e.PhoneAt, &userID, &email, &e.Who, &state); err != nil {
			return nil, err
		}
		a, d := found[at[id]], &out[at[id]]
		e.Mine = userID == who.ID && (!who.byLink() || email == who.Email)
		e.Who = whoIs(who, a, userID, email, e.Who)
		if who.byLink() && e.What == model.ActionStepFixer {
			e.Text = ""
		}
		if state == "open" {
			d.Request = &model.ActionRequest{Date: e.Date, Reason: e.Text, Mine: e.Mine, Who: e.Who}
		}
		d.Events = append(d.Events, e)
	}
	return out, rows.Err()
}

// whoIs names the one who took a step. Somebody with a link learns no name but that of the person who gave the action.
func whoIs(who Who, a action, userID, email, name string) string {
	if !who.byLink() {
		switch {
		case userID != "":
			return name
		case email == a.address:
			return a.FixerName
		}
		return email
	}
	switch {
	case userID == a.giverID:
		return a.GiverName
	case userID != "":
		return "A colleague of " + a.GiverName
	case email == who.Email:
		return ""
	}
	return "The fixer before you"
}
