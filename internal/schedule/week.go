package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// Asked is which week to look at, and which of its audits.
type Asked struct {
	// Day is any day of the week. This week without one.
	Day      string
	Search   string
	PersonID string
	State    model.WeekState
	Page     int
}

// theirs says whether a person is the one to do an o. It takes that person twice.
const theirs = `iif(o.assigned_to IS NULL, EXISTS (SELECT 1 FROM schedule_people p WHERE p.version_id = o.version_id AND p.user_id = ?), o.assigned_to = ?)`

// seen says whether an o is any business of a person who does not set things up: one to do, one that they gave to
// somebody else, or one that they did. It takes that person four times, and needs the audit a of the o.
const seen = `(` + theirs + ` OR o.assigned_by = ? OR a.auditor_id = ?)`

// sets is an SQL condition for the o where a person sets things up. Of all others they see only what is their own.
func sets(who access.Person) (string, []any) {
	return who.Filter(model.MaySetUp, `o.site_id`, `v.checklist_id`)
}

// openTo is an SQL condition for an audit a that a person may see and that is not archived.
func openTo(who access.Person) (string, []any) {
	seen, args := audits.Seen(who, `(SELECT checklist_id FROM checklist_versions WHERE id = a.checklist_version_id)`)
	return `a.archived_at IS NULL AND ` + seen, args
}

// able are the ids of the people of a company who can do audits. It takes the company.
var able = `SELECT u.id FROM users u WHERE u.company_id = ? AND u.disabled_at IS NULL AND ` + access.Has(model.MayDoAudits, `u`)

// doneBy is who does an h, for namesOf: how many can, and the first two of them. It needs the ones that are able.
const doneBy = `CASE WHEN h.auditor_id IS NOT NULL THEN (SELECT json_array(1, trim(first_name || ' ' || last_name)) FROM users WHERE id = h.auditor_id)
	  WHEN h.deleted THEN json_array(0)
	  WHEN h.assigned_to IS NOT NULL THEN (SELECT json_array(count(*), min(trim(first_name || ' ' || last_name))) FROM users WHERE id = h.assigned_to AND id IN able)
	  ELSE (SELECT json_array(count(*), min(name) FILTER (WHERE place = 1), min(name) FILTER (WHERE place = 2)) FROM (
	    SELECT trim(u.first_name || ' ' || u.last_name) AS name, row_number() OVER (ORDER BY fold(u.first_name || ' ' || u.last_name), u.id) AS place
	    FROM schedule_people p JOIN users u ON u.id = p.user_id WHERE p.version_id = h.version_id AND u.id IN able)) END`

func namesOf(people string) (count int, names []string, err error) {
	var first, second string
	err = json.Unmarshal([]byte(people), &[]any{&count, &first, &second})
	return count, slices.DeleteFunc([]string{first, second}, func(name string) bool { return name == "" }), err
}

// Next returns the first few planned audits that are due from now on.
func (s *Service) Next(ctx context.Context, who access.Person, count int) ([]model.NextPlanned, error) {
	covered, args := sets(who)
	now := s.now()
	// The + keeps SQLite from taking every day of the company: in the order of their time the first few are enough.
	rows, err := s.db.Read.QueryContext(ctx,
		`WITH able AS MATERIALIZED (`+able+`)
		 SELECT h.id, h.title, h.checklist, h.site, h.time_zone, h.day, h.finish_by, h.state, `+doneBy+` FROM (
		   SELECT o.id, s.title, c.name AS checklist, i.name AS site, i.time_zone, o.day, v.finish_by, o.state, o.due_at, o.version_id, o.assigned_to, a.auditor_id, false AS deleted
		   FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN schedules s ON s.id = o.schedule_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
		   LEFT JOIN audits a ON a.id = o.audit_id
		   WHERE +o.company_id = ? AND o.state IN ('planned', 'started') AND o.due_at >= ? AND (`+covered+` OR `+seen+`)
		   ORDER BY o.due_at, i.name_key, o.id LIMIT ?) h ORDER BY h.due_at, h.site, h.id`,
		slices.Concat([]any{who.CompanyID, who.CompanyID, db.Time(now)}, args, []any{who.ID, who.ID, who.ID, who.ID, count})...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.NextPlanned{}
	for rows.Next() {
		var n model.NextPlanned
		var zone, people string
		if err := rows.Scan(&n.ID, &n.Title, &n.ChecklistName, &n.SiteName, &zone, &n.Day, &n.FinishBy, &n.State, &people); err != nil {
			return nil, err
		}
		if n.People, n.Who, err = namesOf(people); err != nil {
			return nil, err
		}
		n.Today = now.In(zoneOf(zone)).Format(time.DateOnly)
		out = append(out, n)
	}
	return out, rows.Err()
}

// Week returns the planned audits of a week by site.
func (s *Service) Week(ctx context.Context, who access.Person, in Asked) (model.ScheduleWeek, error) {
	now := s.now()
	on, err := time.Parse(time.DateOnly, in.Day)
	if err != nil {
		var zone string
		if err := s.db.Read.QueryRowContext(ctx, `SELECT time_zone FROM users WHERE id = ?`, who.ID).Scan(&zone); err != nil {
			return model.ScheduleWeek{}, err
		}
		on = day(now.In(zoneOf(zone)).Format(time.DateOnly))
	}
	monday := on.AddDate(0, 0, -(int(on.Weekday())+6)%7)
	out := model.ScheduleWeek{From: monday.Format(time.DateOnly), Sites: []model.WeekSite{}, Until: now.UTC().AddDate(0, 0, ahead).Format(time.DateOnly)}

	sees, args := openTo(who)
	args = append(append([]any{who.CompanyID}, args...), db.Time(now), who.CompanyID, out.From, monday.AddDate(0, 0, 6).Format(time.DateOnly))
	covered, places := sets(who)
	where := ""
	if covered != `true` {
		where += ` AND (` + covered + ` OR ` + seen + `)`
		args = append(append(args, places...), who.ID, who.ID, who.ID, who.ID)
	}
	if in.PersonID != "" {
		where += ` AND iif(a.id IS NULL, ` + theirs + `, a.auditor_id = ?)`
		args = append(args, in.PersonID, in.PersonID, in.PersonID)
	}
	switch in.State {
	case model.WeekStateLate:
		where += ` AND o.state IN ('planned', 'started') AND o.due_at < ?`
		args = append(args, db.Time(now))
	case model.WeekStateDone:
		where += ` AND o.state = 'done'`
	}
	for _, word := range strings.Fields(in.Search) {
		where += ` AND instr(fold(i.name || char(10) || i.code || char(10) || s.title || char(10) || c.name), fold(?)) > 0`
		args = append(args, word)
	}
	// One row without a site when there is nothing on this page, for the total.
	rows, err := s.db.Read.QueryContext(ctx,
		`WITH able AS MATERIALIZED (`+able+`),
		 hits AS MATERIALIZED (
		   SELECT o.id, o.site_id, i.name_key, o.version_id, o.assigned_to, a.auditor_id, s.title, c.name AS checklist, o.day, o.due_at, v.finish_by, v.locks, o.state, iif(`+sees+`, a.id, NULL) AS audit_id, coalesce(o.late, coalesce(a.first_finished_at, ?) > o.due_at AND o.state <> 'skipped') AS late, o.late IS NOT NULL AS deleted, a.id AS held_by, iif(a.archived_at IS NULL, a.status, '') AS approval, a.rounds
		   FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN schedules s ON s.id = o.schedule_id JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
		   LEFT JOIN audits a ON a.id = o.audit_id
		   WHERE o.company_id = ? AND o.day BETWEEN ? AND ? AND o.state <> 'dropped'`+where+`),
		 page AS (SELECT site_id FROM hits GROUP BY site_id ORDER BY name_key, site_id LIMIT ? OFFSET ?)
		 SELECT t.total, h.id, h.site_id, i.name, i.time_zone, h.title, h.checklist, h.day, h.finish_by, h.state, h.late, h.locks, coalesce(h.audit_id, ''), iif(h.approval IN ('waiting', 'sent_back'), h.approval, ''),
		   iif(h.approval = 'waiting', coalesce((SELECT trim(w.first_name || ' ' || w.last_name) FROM audit_approvals p JOIN users w ON w.id = p.asked_id WHERE p.audit_id = h.held_by AND p.round = h.rounds), ''), ''),
		   `+doneBy+`
		 FROM (SELECT count(DISTINCT site_id) AS total FROM hits) t LEFT JOIN (hits h JOIN page g ON g.site_id = h.site_id JOIN sites i ON i.id = h.site_id) ON true
		 ORDER BY h.name_key, h.site_id, h.day, h.due_at, fold(h.title), h.id`, append(args, PageSize, max(in.Page, 0)*PageSize)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, siteID, name, zone, title, checklist, on, finishBy, state, auditID, approval, asked, people sql.NullString
		var late, locks sql.NullBool
		if err := rows.Scan(&out.Total, &id, &siteID, &name, &zone, &title, &checklist, &on, &finishBy, &state, &late, &locks, &auditID, &approval, &asked, &people); err != nil {
			return out, err
		}
		if !id.Valid {
			break
		}
		if n := len(out.Sites); n == 0 || out.Sites[n-1].ID != siteID.String {
			out.Sites = append(out.Sites, model.WeekSite{ID: siteID.String, Name: name.String, Today: now.In(zoneOf(zone.String)).Format(time.DateOnly)})
		}
		entry := model.WeekEntry{ID: id.String, Title: title.String, ChecklistName: checklist.String, Day: on.String, FinishBy: finishBy.String,
			State: model.OccurrenceState(state.String), Late: late.Bool, Locks: locks.Bool, AuditID: auditID.String,
			Approval: model.AuditStatus(approval.String), AskedName: asked.String}
		if entry.People, entry.Who, err = namesOf(people.String); err != nil {
			return out, err
		}
		site := &out.Sites[len(out.Sites)-1]
		site.Entries = append(site.Entries, entry)
	}
	return out, rows.Err()
}
