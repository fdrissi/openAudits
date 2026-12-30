package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// The phone has the planned audits of these days with it.
const (
	daysBack  = 7
	daysAhead = 14
)

// Mine returns the planned audits a person can do, by day, with who has started which. One that is done is there on its day.
// They are theirs whatever site or checklist it is.
func Mine(ctx context.Context, q db.Queryer, who access.Person, now time.Time) ([]model.Occurrence, error) {
	if !who.May(model.MayDoAudits) {
		return []model.Occurrence{}, nil
	}
	on := func(days int) string { return now.UTC().AddDate(0, 0, days).Format(time.DateOnly) }
	rows, err := q.QueryContext(ctx,
		`SELECT `+columns+tables+`
		 WHERE o.company_id = ? AND (o.assigned_to IS NULL AND o.version_id IN (SELECT version_id FROM schedule_people WHERE user_id = ?) OR o.assigned_to = ?) AND o.day BETWEEN ? AND ?
		   AND (o.state IN ('planned', 'started') OR o.state = 'done' AND o.day >= ?)
		 ORDER BY o.day, o.due_at, i.name_key, o.id`, who.CompanyID, who.ID, who.ID, on(-daysBack), on(daysAhead), on(-1))
	return scanAll(rows, err, func(rows *sql.Rows, o *model.Occurrence) error { return into(rows, o) })
}

// columns are what into reads.
const (
	columns = `o.id, s.title, s.description, v.checklist_id, c.name, o.site_id, i.name, o.day, v.start_time, v.finish_by, o.opens_at, o.due_at, v.locks, v.swaps, o.state,
		   coalesce(o.audit_id, ''), coalesce(trim(u.first_name || ' ' || u.last_name), ''), ` + alsoStarted + `,
		   CASE WHEN c.archived_at IS NOT NULL THEN 'checklist' WHEN i.archived_at IS NOT NULL THEN 'site' ELSE '' END`
	tables = ` FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN schedules s ON s.id = o.schedule_id
		 JOIN checklists c ON c.id = v.checklist_id JOIN sites i ON i.id = o.site_id
		 LEFT JOIN audits a ON a.id = o.audit_id LEFT JOIN users u ON u.id = a.auditor_id`
)

// into reads the columns, and more after them.
func into(row interface{ Scan(...any) error }, o *model.Occurrence, more ...any) error {
	var also string
	if err := row.Scan(append([]any{&o.ID, &o.Title, &o.Description, &o.ChecklistID, &o.ChecklistName, &o.SiteID, &o.SiteName, &o.Day, &o.StartTime, &o.FinishBy, &o.OpensAt, &o.DueAt, &o.Locks, &o.Swaps, &o.State,
		&o.AuditID, &o.StartedBy, &also, &o.Problem}, more...)...); err != nil {
		return err
	}
	return json.Unmarshal([]byte(also), &o.AlsoStarted)
}

// alsoStarted are the people with an audit from the same o, after the one that holds it.
const alsoStarted = `(SELECT json_group_array(DISTINCT trim(u.first_name || ' ' || u.last_name)) FROM audits a JOIN users u ON u.id = a.auditor_id
	WHERE a.occurrence_id = o.id AND a.company_id = o.company_id AND a.apart = 'taken')`

// Start ties a new audit to the planned one it was started from. When it cannot be the one that counts, the audit is
// kept with the reason. It goes by the time that the phone says it was started, since it may have had no signal.
func (s *Service) Start(ctx context.Context, tx *sql.Tx, who access.Person, auditID string, d model.AuditDetails) error {
	if d.OccurrenceID == "" {
		return nil
	}
	apart, err := s.start(ctx, tx, who, auditID, d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE audits SET occurrence_id = ?, apart = ? WHERE id = ?`, d.OccurrenceID, apart, auditID)
	return err
}

// start says why an audit is not the one that counts, or nothing. Besides the people of the schedule, whoever sets up
// there can do it.
func (s *Service) start(ctx context.Context, tx *sql.Tx, who access.Person, auditID string, d model.AuditDetails) (model.Apart, error) {
	started, err := db.ParseTime(d.StartedAt)
	if err != nil {
		return "", err
	}
	at := db.Time(started)
	var state, stateAt, opens, due string
	var locks, own, fits bool
	var place access.Thing
	err = tx.QueryRowContext(ctx,
		`SELECT o.state, o.state_at, o.opens_at, o.due_at, v.locks,
		   iif(o.assigned_to IS NULL, EXISTS (SELECT 1 FROM schedule_versions w JOIN schedule_people p ON p.version_id = w.id WHERE w.schedule_id = o.schedule_id AND p.user_id = ?), o.assigned_to = ?),
		   o.site_id = ? AND EXISTS (SELECT 1 FROM schedule_versions w JOIN checklist_versions c ON c.checklist_id = w.checklist_id WHERE w.schedule_id = o.schedule_id AND c.id = ?), o.site_id, coalesce(i.department_id, ''), v.checklist_id
		 FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN sites i ON i.id = o.site_id WHERE o.id = ? AND o.company_id = ?`,
		who.ID, who.ID, d.SiteID, d.ChecklistVersionID, d.OccurrenceID, who.CompanyID).
		Scan(&state, &stateAt, &opens, &due, &locks, &own, &fits, &place.Site, &place.Department, &place.Checklist)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return model.ApartGone, nil
	case err != nil:
		return "", err
	case !fits || state == "dropped" && at >= stateAt:
		return model.ApartGone, nil
	case !own && !who.Can(model.MaySetUp, place):
		return model.ApartNotYours, nil
	case state == "started" || state == "done":
		return model.ApartTaken, nil
	case state == "skipped":
		return model.ApartSkipped, nil
	case at < opens:
		return model.ApartEarly, nil
	case locks && at > due:
		return model.ApartLate, nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE occurrences SET state = 'started', state_at = ?, audit_id = ? WHERE id = ?`, db.Time(s.now()), auditID, d.OccurrenceID)
	return "", err
}

// Finish marks the planned audit done, when the one that is finished holds it. The first time is the one that counts.
func (s *Service) Finish(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport, again bool) error {
	if again {
		return nil
	}
	var id string
	err := tx.QueryRowContext(ctx, `UPDATE occurrences SET state = 'done', state_at = ? WHERE audit_id = ? AND company_id = ? RETURNING id`, db.Time(s.now()), report.ID, companyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.tellDone(ctx, tx, id)
}

// Remove gives the planned audit to the next one that was started from it, when the one that held it is taken away.
// Without such a one it can be started again, as long as the schedule still has one there on that day.
func (s *Service) Remove(ctx context.Context, tx *sql.Tx, companyID, auditID string) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM occurrences WHERE audit_id = ? AND company_id = ?`, auditID, companyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if passed, err := s.passOn(ctx, tx, companyID, id, auditID); err != nil || passed {
		return err
	}
	if err := s.replan(ctx, tx, id); !errors.Is(err, ErrGone) {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE occurrences SET state = 'dropped', state_at = ?, audit_id = NULL WHERE id = ?`, db.Time(s.now()), id)
	return err
}

// replan makes an o planned again, as the schedule has it now, or gives ErrGone. One that was given to somebody stays as it was then.
func (s *Service) replan(ctx context.Context, tx *sql.Tx, id string) error {
	var scheduleID, siteID, on, own string
	if err := tx.QueryRowContext(ctx, `SELECT schedule_id, site_id, day, iif(assigned_to IS NULL, '', version_id) FROM occurrences WHERE id = ?`, id).Scan(&scheduleID, &siteID, &on, &own); err != nil {
		return err
	}
	versions, err := versionsOf(ctx, tx, scheduleID, on, own)
	if err != nil {
		return err
	}
	for _, v := range versions {
		at := slices.IndexFunc(v.sites, func(p place) bool { return p.ID == siteID })
		if own != "" && v.id != own || own == "" && (at < 0 || v.from > on || len(Days(v.rule, on, on)) == 0) {
			continue
		}
		t := v.times(on, zoneOf(v.sites[at].TimeZone))
		_, err := tx.ExecContext(ctx, `UPDATE occurrences SET state = 'planned', state_at = ?, audit_id = NULL, reason = '', skipped_by = NULL, version_id = ?, opens_at = ?, due_at = ?, warn_at = nullif(?, '') WHERE id = ?`,
			db.Time(s.now()), v.id, t.Opens, t.Due, t.Warn, id)
		return err
	}
	return ErrGone
}

// passOn lets the earliest of the audits that came second hold a planned one, and says whether there was any. One that
// was started outside the allowed time would not have counted on its own either, and learns that instead.
func (s *Service) passOn(ctx context.Context, tx *sql.Tx, companyID, id, removed string) (bool, error) {
	if _, err := tx.ExecContext(ctx,
		`UPDATE audits SET apart = iif(audits.started_at < o.opens_at, 'early', 'late') FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id
		 WHERE o.id = ? AND audits.occurrence_id = o.id AND audits.company_id = ? AND audits.apart = 'taken' AND audits.id <> ?
		   AND (audits.started_at < o.opens_at OR v.locks AND audits.started_at > o.due_at)`, id, companyID, removed); err != nil {
		return false, err
	}
	var next, state string
	err := tx.QueryRowContext(ctx,
		`SELECT id, iif(rounds > 0, 'done', 'started') FROM audits
		 WHERE occurrence_id = ? AND company_id = ? AND apart = 'taken' AND id <> ? ORDER BY started_at, id LIMIT 1`, id, companyID, removed).Scan(&next, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audits SET apart = '' WHERE id = ?`, next); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET state = ?, state_at = ?, audit_id = ? WHERE id = ?`, state, db.Time(s.now()), next, id); err != nil {
		return false, err
	}
	return true, s.tellDone(ctx, tx, id)
}

// Of says what an audit has to do with the schedule, or nil when it has nothing to do with it and the clock of the phone was right.
func (s *Service) Of(ctx context.Context, companyID, auditID string) (*model.AuditPlan, error) {
	var plan model.AuditPlan
	var also string
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT coalesce(d.occurrence_id, ''), d.apart, d.clock_off, coalesce(s.title, ''), coalesce(o.day, ''),
		   coalesce((SELECT trim(u.first_name || ' ' || u.last_name) FROM audits a JOIN users u ON u.id = a.auditor_id WHERE a.id = o.audit_id AND a.id <> d.id), ''),
		   iif(d.apart = '' AND o.id IS NOT NULL, `+alsoStarted+`, '[]'),
		   iif(d.apart = 'not_yours', coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = o.assigned_to), ''), ''), iif(d.apart = 'skipped', coalesce(o.reason, ''), '')
		 FROM audits d LEFT JOIN occurrences o ON o.id = d.occurrence_id AND o.company_id = d.company_id LEFT JOIN schedules s ON s.id = o.schedule_id
		 WHERE d.id = ? AND d.company_id = ?`, auditID, companyID).
		Scan(&plan.OccurrenceID, &plan.Apart, &plan.ClockOff, &plan.Title, &plan.Day, &plan.StartedBy, &also, &plan.AssignedTo, &plan.Reason)
	if err != nil || plan.OccurrenceID == "" && plan.ClockOff == 0 {
		return nil, err
	}
	return &plan, json.Unmarshal([]byte(also), &plan.AlsoStarted)
}
