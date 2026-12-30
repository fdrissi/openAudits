package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

const (
	// Job makes the planned audits of all schedules for the days ahead. There is one, and it comes back every hour.
	Job   = "plan"
	every = time.Hour
	ahead = 60 // days
	// atOnce is how many rows one transaction writes, so that nobody who saves an answer has to wait for long.
	atOnce = 500
)

// Begin queues the jobs that always come back. They are there already after the first start of the app.
func Begin(ctx context.Context, q db.Queryer, now time.Time) error {
	return errors.Join(jobs.Add(ctx, q, Job, Job, nil, now), jobs.Add(ctx, q, WatchJob, WatchJob, nil, now))
}

// Soon makes the job run now, after a change to something that the schedules use.
func Soon(ctx context.Context, q db.Queryer, now time.Time) error {
	return jobs.Hurry(ctx, q, Job, now)
}

// PlanAll does the job. Twice, or two at once, gives the same.
func (s *Service) PlanAll(ctx context.Context, _ []byte) error {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT id FROM schedules ORDER BY id`)
	ids, err := scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range ids {
		if err := s.plan(ctx, id); err != nil {
			failed = append(failed, fmt.Errorf("schedule %s: %w", id, err))
		}
	}
	if len(failed) > 0 {
		return errors.Join(failed...)
	}
	return jobs.Again{At: s.now().Add(every)}
}

// version is what a schedule says between two days.
type version struct {
	id, from, until       string
	rule                  model.Rule
	startTime, finishBy   string
	earlyDays, earlyHours int
	// warnNumber is 0 for no email before it is due.
	warnNumber int
	warnUnit   model.WarnUnit
	sites      []place
	// blocked means that the checklist is archived or that none of the people can do audits.
	blocked bool
}

type place struct {
	ID       string `json:"id"`
	TimeZone string `json:"timeZone"`
	Archived bool   `json:"archived"`
}

// planned is a row of table occurrences as far as the plan decides about it.
type planned struct {
	Site    string `json:"site"`
	Day     string `json:"day"`
	Version string `json:"version"`
	State   string `json:"state"`
	times
	// assigned means that somebody was given it.
	assigned bool
}

// times are the first moment one can be started, the moment it is due and the moment the people get an email, if they do.
type times struct {
	Opens string `json:"opens"`
	Due   string `json:"due"`
	Warn  string `json:"warn"`
}

var errChanged = errors.New("the schedule changed meanwhile")

// plan brings the planned audits of one schedule in line with what it says now. It works out the difference while
// others can write, and then writes only that. What was started, done, skipped or given to somebody is never touched,
// and neither is what is over.
func (s *Service) plan(ctx context.Context, id string) error {
	for {
		changes, rev, err := s.difference(ctx, id)
		if err != nil {
			return err
		}
		for part := range slices.Chunk(changes, atOnce) {
			if err = s.write(ctx, id, rev, part); err != nil {
				break
			}
		}
		if !errors.Is(err, errChanged) {
			return err
		}
	}
}

func (s *Service) difference(ctx context.Context, id string) ([]planned, int, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	var rev int
	if err := tx.QueryRowContext(ctx, `SELECT rev FROM schedules WHERE id = ?`, id).Scan(&rev); err != nil {
		return nil, 0, err
	}
	now := s.now()
	// Two days back, since a day that is over here can still go on at a site, and one more for a change of its time zone.
	first, last := now.UTC().AddDate(0, 0, -2).Format(time.DateOnly), now.UTC().AddDate(0, 0, ahead).Format(time.DateOnly)
	found, err := tx.QueryContext(ctx, `SELECT site_id, day, version_id, opens_at, due_at, coalesce(warn_at, ''), state, assigned_to IS NOT NULL FROM occurrences WHERE schedule_id = ? AND day BETWEEN ? AND ?`, id, first, last)
	rows, err := scanAll(found, err, func(rows *sql.Rows, p *planned) error {
		return rows.Scan(&p.Site, &p.Day, &p.Version, &p.Opens, &p.Due, &p.Warn, &p.State, &p.assigned)
	})
	if err != nil {
		return nil, 0, err
	}
	type key struct{ site, day string }
	there := map[key]planned{}
	var given []planned
	var theirs []string
	for _, row := range rows {
		there[key{row.Site, row.Day}] = row
		if row.assigned && row.State == "planned" {
			given, theirs = append(given, row), append(theirs, row.Version)
		}
	}
	versions, err := versionsOf(ctx, tx, id, first, theirs...)
	if err != nil {
		return nil, 0, err
	}

	moment := db.Time(now)
	var changes []planned
	for _, v := range versions {
		from, to := max(first, v.from), last
		if v.until != "" {
			to = min(last, day(v.until).AddDate(0, 0, -1).Format(time.DateOnly))
		}
		days := Days(v.rule, from, to)
		for _, site := range v.sites {
			zone := zoneOf(site.TimeZone)
			for _, on := range days {
				at := key{site.ID, on}
				before, exists := there[at]
				delete(there, at)
				wanted := planned{Site: site.ID, Day: on, Version: v.id, State: "planned", times: v.times(on, zone)}
				switch {
				case before.assigned:
					continue
				case exists && before.State == "planned":
					// One that is late keeps what it was planned with, but the time zone of the site can still be corrected.
					if before == wanted || before.Due <= moment && before.Version != v.id {
						continue
					}
				case exists && before.State != "dropped":
					continue
				default:
					if v.blocked || site.Archived || wanted.Due <= moment {
						continue
					}
				}
				changes = append(changes, wanted)
			}
		}
	}
	// One that was given to somebody stays with what it was planned with, whatever became of the schedule. Only the time
	// zone of the site can change.
	for _, row := range given {
		v := versions[slices.IndexFunc(versions, func(v version) bool { return v.id == row.Version })]
		site := v.sites[slices.IndexFunc(v.sites, func(p place) bool { return p.ID == row.Site })]
		if now := v.times(row.Day, zoneOf(site.TimeZone)); now != row.times {
			row.times = now
			changes = append(changes, row)
		}
	}
	for _, row := range there {
		if row.State == "planned" && !row.assigned && row.Due > moment {
			row.State = "dropped"
			changes = append(changes, row)
		}
	}
	return changes, rev, nil
}

func (v version) times(on string, zone *time.Location) times {
	start := v.startTime
	if start == "" {
		start = "00:00"
	}
	before := func(days int, clock string) time.Time {
		return At(day(on).AddDate(0, 0, -days).Format(time.DateOnly), clock, zone)
	}
	due := before(0, v.finishBy)
	out := times{Opens: db.Time(before(v.earlyDays, start).Add(-time.Duration(v.earlyHours) * time.Hour)), Due: db.Time(due)}
	switch {
	case v.warnNumber == 0:
	case v.warnUnit == model.WarnUnitDays:
		out.Warn = db.Time(before(v.warnNumber, v.finishBy))
	default:
		out.Warn = db.Time(due.Add(-time.Duration(v.warnNumber) * time.Hour))
	}
	return out
}

// versionsOf returns what a schedule says from a day on, and also those with these ids.
func versionsOf(ctx context.Context, q db.Queryer, id, from string, also ...string) ([]version, error) {
	ids, err := json.Marshal(also)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx,
		`SELECT v.id, v.from_on, coalesce(v.until_on, ''), v.rule, v.start_time, v.finish_by, v.early_days, v.early_hours, coalesce(v.warn_number, 0), v.warn_unit,
		   (SELECT json_group_array(json_object('id', s.id, 'timeZone', s.time_zone, 'archived', json(iif(s.archived_at IS NULL, 'false', 'true'))))
		    FROM schedule_sites x JOIN sites s ON s.id = x.site_id WHERE x.version_id = v.id),
		   (SELECT archived_at IS NOT NULL FROM checklists WHERE id = v.checklist_id)
		     OR NOT EXISTS (SELECT 1 FROM schedule_people p JOIN users u ON u.id = p.user_id WHERE p.version_id = v.id AND u.disabled_at IS NULL AND `+access.Has(model.MayDoAudits, `u`)+`)
		 FROM schedule_versions v WHERE v.schedule_id = ? AND (v.until_on IS NULL OR v.until_on > ? OR v.id IN (SELECT value FROM json_each(?))) ORDER BY v.from_on, v.id`, id, from, string(ids))
	return scanAll(rows, err, func(rows *sql.Rows, v *version) error {
		var rule, sites string
		if err := rows.Scan(&v.id, &v.from, &v.until, &rule, &v.startTime, &v.finishBy, &v.earlyDays, &v.earlyHours, &v.warnNumber, &v.warnUnit, &sites, &v.blocked); err != nil {
			return err
		}
		return errors.Join(json.Unmarshal([]byte(rule), &v.rule), json.Unmarshal([]byte(sites), &v.sites))
	})
}

func (s *Service) write(ctx context.Context, id string, rev int, part []planned) error {
	body, err := json.Marshal(part)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		same, err := has(ctx, tx, `SELECT 1 FROM schedules WHERE id = ? AND rev = ?`, id, rev)
		if err != nil {
			return err
		}
		if !same {
			return errChanged
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, warn_at, state, state_at)
			 SELECT new_id(), s.company_id, s.id, j.value ->> 'version', j.value ->> 'site', j.value ->> 'day', j.value ->> 'opens', j.value ->> 'due', nullif(j.value ->> 'warn', ''), j.value ->> 'state', ?
			 FROM schedules s, json_each(?) j WHERE s.id = ?
			 ON CONFLICT (schedule_id, site_id, day) DO UPDATE SET version_id = excluded.version_id, opens_at = excluded.opens_at, due_at = excluded.due_at, warn_at = excluded.warn_at,
			   state = excluded.state, state_at = iif(state = excluded.state, state_at, excluded.state_at)
			 WHERE state IN ('planned', 'dropped') AND (assigned_to IS NULL OR state = excluded.state AND version_id = excluded.version_id)`, db.Time(s.now()), string(body), id)
		return err
	})
}

// zoneOf is the time zone of a site. All of them were checked when they were saved.
func zoneOf(name string) *time.Location {
	if found, err := time.LoadLocation(name); err == nil {
		return found
	}
	return time.UTC
}
