package seed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/scoring"
)

// BulkChecklist has a hundred questions.
const BulkChecklist = "Hundred questions"

// Size is how much there is of what takes long to add.
type Size struct {
	Sites, Audits int
	// OldChecklists are archived, so that they are in the list of checklists and not on the phones.
	OldChecklists int
	// Each schedule has one audit a week at bulkPlaces sites, for a year already. There are as many messages.
	Schedules int
}

// Large is what the speed limits are measured with.
var Large = Size{Sites: 5000, Audits: 2000, OldChecklists: 196, Schedules: 200}

const (
	bulkPhotos = 10 // of each audit
	// bulkActions is for each audit too. One in seven is not done yet.
	bulkActions = 10
	// auditedSites have all the audits, and the others none yet.
	auditedSites = 200
	bulkPlaces   = 5
	// ownSchedules are the owner's, which is about 200 planned audits on the phone.
	ownSchedules = 14
)

// Bulk adds sites, a few years of finished audits with photos and actions, checklists, most of them archived and of a hundred
// questions, and schedules, to the sample company, to measure the speed limits with. It is never part of a normal setup.
func Bulk(ctx context.Context, database *db.DB, size Size, now time.Time) error {
	if err := addBulk(ctx, database, size, now); err != nil {
		return err
	}
	// The days ahead come from the job itself.
	err := schedule.New(database, func() time.Time { return now }).PlanAll(ctx, nil)
	if again := (jobs.Again{}); errors.As(err, &again) {
		return nil
	}
	return err
}

func addBulk(ctx context.Context, database *db.DB, size Size, now time.Time) error {
	return database.Tx(ctx, func(tx *sql.Tx) error {
		var sample, bulk int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM companies WHERE id = ?), (SELECT count(*) FROM checklists WHERE name = ?)`, companyID, BulkChecklist).
			Scan(&sample, &bulk); err != nil {
			return err
		}
		if sample == 0 {
			return errors.New("add the sample company first, with the command seed")
		}
		if bulk > 0 {
			return errors.New("the large sample is already here")
		}
		list := checklist{name: BulkChecklist}
		for s := range 5 {
			part := section{name: fmt.Sprintf("Part %d", s+1)}
			for g := range 2 {
				in := group{name: fmt.Sprintf("Area %d", g+1)}
				for q := range 10 {
					in.questions = append(in.questions, question{
						text:     fmt.Sprintf("Point %d of area %d in part %d is clean, complete and in good order", q+1, g+1, s+1),
						critical: q == 0, action: "Put it right.",
					})
				}
				part.groups = append(part.groups, in)
			}
			list.sections = append(list.sections, part)
		}
		if err := checklists.Add(ctx, tx, companyID, list.name, list.content(), now); err != nil {
			return err
		}
		if err := addSites(ctx, tx, size.Sites, now); err != nil {
			return err
		}
		if err := addAudits(ctx, tx, size.Audits, now); err != nil {
			return err
		}
		if err := addActions(ctx, tx); err != nil {
			return err
		}
		if err := addApprovals(ctx, tx); err != nil {
			return err
		}
		for n := range size.OldChecklists {
			if err := checklists.Add(ctx, tx, companyID, fmt.Sprintf("Earlier checklist %d", n+1), list.content(), now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE checklists SET archived_at = updated_at WHERE company_id = ? AND name LIKE 'Earlier checklist %'`, companyID); err != nil {
			return err
		}
		if err := addMessages(ctx, tx, size.Schedules, now); err != nil {
			return err
		}
		return addSchedules(ctx, tx, size.Schedules, now)
	})
}

// addSites adds the sites of a large company, with departments, fixers, tags and somebody who gets the reports.
func addSites(ctx context.Context, tx *sql.Tx, count int, now time.Time) error {
	at := db.Time(now)
	add := func(query string, args ...any) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}
	var departments, fixers, tags []string
	for _, name := range []string{"Cafes", "Bakeries", "Kiosks", "Kitchens"} {
		department, fixer := newID(), newID()
		if err := errors.Join(
			add(`INSERT INTO departments (id, company_id, name, name_key, usual_start, usual_finish, created_at, updated_at) VALUES (?, ?, ?, fold(?), '07:00', '17:00', ?, ?)`,
				department, companyID, name, name, at, at),
			add(`INSERT INTO fixers (id, company_id, name, name_key, email, department_id, is_default, created_at, updated_at) VALUES (?, ?, ?, fold(?), lower(?) || '@outside.example', ?, 1, ?, ?)`,
				fixer, companyID, name+" repairs", name+" repairs", name, department, at, at),
		); err != nil {
			return err
		}
		departments, fixers = append(departments, department), append(fixers, fixer)
	}
	for _, category := range []struct {
		name string
		tags []string
	}{{"Region", []string{"North", "East", "South", "West"}}, {"Kind", []string{"With kitchen", "Takeaway only", "Late opening"}}} {
		id := newID()
		if err := add(`INSERT INTO tag_categories (id, company_id, name, name_key, shown_on, created_at, updated_at) VALUES (?, ?, ?, fold(?), 'sites', ?, ?)`, id, companyID, category.name, category.name, at, at); err != nil {
			return err
		}
		for _, name := range category.tags {
			tag := newID()
			if err := add(`INSERT INTO tags (id, company_id, category_id, name, name_key, created_at, updated_at) VALUES (?, ?, ?, ?, fold(?), ?, ?)`, tag, companyID, id, name, name, at, at); err != nil {
				return err
			}
			tags = append(tags, tag)
		}
	}
	streets := []string{"Bridge Street", "Canal Side", "Church Lane", "High Street", "Kings Parade", "Market Street", "Mill Road", "Park Avenue", "Station Road", "Victoria Square"}
	for n := range count {
		id, i := newID(), n%len(departments)
		name := fmt.Sprintf("%s %d", streets[n%len(streets)], n+1)
		if err := errors.Join(
			add(`INSERT INTO sites (id, company_id, name, name_key, code, address, postcode, time_zone, department_id, usual_fixer_id, created_at, updated_at)
			     VALUES (?, ?, ?, fold(?), ?, ?, ?, 'Europe/London', ?, iif(?, ?, NULL), ?, ?)`,
				id, companyID, name, name, fmt.Sprintf("S%d", n+1), fmt.Sprintf("%d %s, Northport", n+1, streets[n%len(streets)]), fmt.Sprintf("NP%d 4AB", n%20+1), departments[i], n%5 == 0, fixers[i], at, at),
			add(`INSERT INTO site_tags (site_id, tag_id) VALUES (?, ?), (?, ?)`, id, tags[n%4], id, tags[4+n%3]),
			add(`INSERT INTO site_recipients (site_id, company_id, kind, email) VALUES (?, ?, 'to', ?)`, id, companyID, fmt.Sprintf("site%d@northside.example", n+1)),
		); err != nil {
			return err
		}
	}
	return nil
}

func addAudits(ctx context.Context, tx *sql.Tx, count int, now time.Time) error {
	sites, err := idsOf(ctx, tx, `SELECT id FROM sites WHERE company_id = ? ORDER BY id LIMIT `+strconv.Itoa(auditedSites))
	if err != nil {
		return err
	}
	people, err := idsOf(ctx, tx, `SELECT id FROM users WHERE company_id = ? ORDER BY id`)
	if err != nil {
		return err
	}
	lists, err := checklists.Current(ctx, tx, access.App(companyID), nil)
	if err != nil {
		return err
	}
	contents := make([]model.Content, len(lists))
	for i, list := range lists {
		if err := json.Unmarshal(list.Content, &contents[i]); err != nil {
			return err
		}
	}
	var picture string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM files WHERE company_id = ? AND kind = 'picture'`, companyID).Scan(&picture); err != nil {
		return err
	}
	dice := rand.New(rand.NewPCG(1, 2)) // the same audits every time
	for n := range count {
		// The hundred questions come up once in fifty, the others in turn.
		i := n % len(lists)
		if lists[i].Name == BulkChecklist && n%50 != 0 {
			i = (i + 1) % len(lists)
		}
		at := now.Add(-time.Duration(n) * 13 * time.Hour)
		values := model.Answers{}
		for _, section := range contents[i].Sections {
			for _, group := range section.Groups {
				for _, q := range group.Questions {
					choice := 0
					if roll := dice.IntN(100); roll < 4 {
						choice = 1
					} else if roll < 8 {
						choice = 2
					}
					values[q.ID] = q.Answers[choice].ID
				}
			}
		}
		if err := addAudit(ctx, tx, lists[i].VersionID, sites[n%len(sites)], people[n%len(people)], at, scoring.Score(contents[i], values), values, picture); err != nil {
			return err
		}
	}
	return nil
}

func addAudit(ctx context.Context, tx *sql.Tx, versionID, siteID, auditorID string, at time.Time, outcome model.Outcome, values model.Answers, picture string) error {
	critical, err := json.Marshal(outcome.Critical)
	if err != nil {
		return err
	}
	sections, err := json.Marshal(outcome.Sections)
	if err != nil {
		return err
	}
	id, started, finished := newID(), db.Time(at), db.Time(at.Add(40*time.Minute))
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, status, signed_name, signed_at, started_at, finished_at, rounds, first_finished_at, rev,
		   score, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'finished', 'Signed for a test', ?, ?, ?, 1, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, companyID, versionID, siteID, auditorID, at.UTC().Format(time.DateOnly), finished, started, finished, finished,
		outcome.Score, outcome.Result, outcome.Passed, outcome.Failed, outcome.NotApplicable, outcome.Unanswered, string(critical), string(sections), started, finished); err != nil {
		return err
	}
	for questionID, value := range values {
		if _, err := tx.ExecContext(ctx, `INSERT INTO answers (audit_id, question_id, value, rev, updated_at) VALUES (?, ?, json_quote(?), 1, ?)`,
			id, questionID, value, finished); err != nil {
			return err
		}
	}
	if err := addPhotos(ctx, tx, id, auditorID, finished, values, picture); err != nil {
		return err
	}
	if err := audits.KeepResults(ctx, tx, id); err != nil {
		return err
	}
	return audits.Freeze(ctx, tx, companyID, id, nil)
}

// addPhotos gives an audit its photos. They all show the example picture of the sample company and share its
// copies. Deleting one of these audits for good takes the pictures of the others with it.
func addPhotos(ctx context.Context, tx *sql.Tx, auditID, auditorID, at string, values model.Answers, picture string) error {
	questions := slices.Sorted(maps.Keys(values))
	for n := range bulkPhotos {
		id := newID()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO files (id, company_id, kind, audit_id, question_id, name, type, size, sha256, width, height, taken_at, storage_id, stored_at, created_by, rev, created_at, updated_at)
			 SELECT ?, company_id, 'photo', ?, ?, ?, type, size, sha256, width, height, ?, storage_id, ?, ?, 1, ?, ? FROM files WHERE id = ?`,
			id, auditID, questions[n%len(questions)], fmt.Sprintf("Photo %d.jpg", n+1), at, at, auditorID, at, at, picture); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO file_copies (file_id, copy, storage_id, key, type, size, sha256)
			 SELECT ?, copy, storage_id, key, type, size, sha256 FROM file_copies WHERE file_id = ?`, id, picture); err != nil {
			return err
		}
	}
	return nil
}

// addActions gives the finished audits actions with a history, the way they are after they were given. The reports
// say nothing about them, so that those measure the same as before.
func addActions(ctx context.Context, tx *sql.Tx) error {
	people, err := idsOf(ctx, tx, `SELECT id FROM users WHERE company_id = ? ORDER BY id`)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, priority, due_date, status, rev, created_at, updated_at, approval_required,
		   given_at, given_by, question, search_key, source_answer, priority_id, priority_name, priority_colour, department_id, fixed_on, closed_at, closed_by)
		 SELECT new_id(), t.company_id, t.id, t.question_id, 'Put it right and say when it is done. Point ' || t.n, t.fixer, iif(t.fixer IS NULL, 'cafes@outside.example', NULL),
		   p.standard, date(t.finished_at, '+7 days'), t.status, iif(t.status = 'open', 1, 3), t.finished_at, t.finished_at, t.n % 2, t.finished_at, t.auditor_id, t.question, fold(t.question || char(10) || 'Put it right and say when it is done. Point ' || t.n), t.value,
		   p.id, p.name, p.colour, t.department_id, iif(t.status IN ('waiting', 'closed'), date(t.finished_at, '+3 days'), NULL),
		   iif(t.status = 'closed', strftime('%Y-%m-%dT%H:%M:%fZ', t.finished_at, '+4 days'), NULL), iif(t.status = 'closed', t.auditor_id, NULL)
		 FROM (
		   SELECT a.id, a.company_id, a.auditor_id, a.finished_at, s.department_id, w.question_id, w.value, w.n,
		     (SELECT q.value ->> '$.text' FROM checklist_versions v, json_each(v.content, '$.sections') c, json_each(c.value, '$.groups') g, json_each(g.value, '$.questions') q
		      WHERE v.id = a.checklist_version_id AND q.value ->> '$.id' = w.question_id) AS question,
		     -- Everybody of the company in turn, and somebody outside.
		     (SELECT value FROM json_each(?2) WHERE key = (a.place * 3 + w.n) % (json_array_length(?2) + 1)) AS fixer,
		     CASE WHEN a.place > 150 AND (a.place + w.n) % 12 > 0 THEN 'closed' WHEN w.n % 5 = 4 THEN 'waiting' WHEN w.n % 3 = 0 THEN 'in_progress' ELSE 'open' END AS status
		   FROM (SELECT *, row_number() OVER (ORDER BY finished_at DESC, id) AS place FROM audits WHERE company_id = ?1 AND signed_name = 'Signed for a test') a
		   JOIN sites s ON s.id = a.site_id
		   JOIN (SELECT audit_id, question_id, value, row_number() OVER (PARTITION BY audit_id ORDER BY question_id) - 1 AS n FROM answers) w ON w.audit_id = a.id AND w.n < ?3
		 ) t JOIN priorities p ON p.company_id = t.company_id AND p.place = 1 + t.n % 3`, companyID, "["+quoted(people)+"]", bulkActions); err != nil {
		return err
	}
	for _, event := range []struct {
		what, status, by, after string
		rev                     int
		where                   string
	}{
		{"given", "open", "given_by", "+0 days", 1, `1`},
		{"start", "in_progress", "coalesce(fixer_user_id, given_by)", "+1 days", 2, `status = 'in_progress'`},
		{"comment", "in_progress", "coalesce(fixer_user_id, given_by)", "+2 days", 3, `status = 'in_progress'`},
		{"fixed", "waiting", "coalesce(fixer_user_id, given_by)", "+3 days", 2, `status IN ('waiting', 'closed')`},
		{"comment", "waiting", "given_by", "+4 days", 3, `status = 'waiting'`},
		{"approve", "closed", "given_by", "+4 days", 3, `status = 'closed'`},
	} {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO action_events (id, action_id, company_id, rev, what, status, text, date, user_id, at)
			 SELECT iif(?1 = 'given', id, new_id()), id, company_id, ?2, ?1, ?3, iif(?1 IN ('given', 'approve'), '', 'Done as agreed'), iif(?1 = 'given', due_date, NULL), `+event.by+`,
			   strftime('%Y-%m-%dT%H:%M:%fZ', given_at, ?4) FROM actions WHERE company_id = ?5 AND text LIKE 'Put it right and say when it is done.%' AND `+event.where,
			event.what, event.rev, event.status, event.after, companyID); err != nil {
			return err
		}
	}
	return nil
}

// addApprovals makes one audit in ten wait for the owner, or for somebody else when it is the owner's, and one in forty
// sent back. As many as wait were approved.
func addApprovals(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audit_approvals (audit_id, round, approver_id, signature, asked_id, asked_at, auditor_id, decision, decided_by, decided_name, decided_at, comment, report)
		 SELECT a.id, 1, u.id, 0, u.id, a.finished_at, a.auditor_id, a.decision, iif(a.decision IS NULL, NULL, u.id), iif(a.decision IS NULL, '', trim(u.first_name || ' ' || u.last_name)),
		   iif(a.decision IS NULL, NULL, strftime('%Y-%m-%dT%H:%M:%fZ', a.finished_at, '+1 days')), iif(a.decision = 'sent_back', 'The photos do not show the point.', ''), iif(a.decision = 'sent_back', a.snapshot, NULL)
		 FROM (SELECT *, CASE WHEN place % 40 = 7 THEN 'sent_back' WHEN place % 10 = 5 THEN 'approved' END AS decision
		       FROM (SELECT *, row_number() OVER (ORDER BY finished_at DESC, id) AS place FROM audits WHERE company_id = ?1 AND signed_name = 'Signed for a test')) a
		 JOIN users u ON u.id = (SELECT id FROM users WHERE company_id = ?1 AND id <> a.auditor_id ORDER BY email <> ?2, id LIMIT 1)
		 WHERE a.decision IS NOT NULL OR a.place % 10 = 3`, companyID, OwnerEmail); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE files SET kept = 1 WHERE audit_id IN (SELECT audit_id FROM audit_approvals WHERE decision = 'sent_back')`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE audits SET status = iif(p.decision IS NULL, 'waiting', 'sent_back'), snapshot = iif(p.decision IS NULL, snapshot, NULL), finished_at = iif(p.decision IS NULL, finished_at, NULL),
		   signed_name = iif(p.decision IS NULL, signed_name, ''), signed_at = iif(p.decision IS NULL, signed_at, NULL)
		 FROM audit_approvals p WHERE p.audit_id = audits.id AND p.decision IS NOT 'approved'`)
	return err
}

// addSchedules adds schedules with a year behind them. Everything older than a week was skipped, and the rest is late.
func addSchedules(ctx context.Context, tx *sql.Tx, count int, now time.Time) error {
	sites, err := idsOf(ctx, tx, `SELECT id FROM sites WHERE company_id = ? AND archived_at IS NULL ORDER BY id DESC LIMIT `+strconv.Itoa(auditedSites))
	if err != nil {
		return err
	}
	// The one who signs in for the measurements comes first.
	people, err := idsOf(ctx, tx, `SELECT id FROM users WHERE company_id = ? ORDER BY email <> '`+OwnerEmail+`', id`)
	if err != nil {
		return err
	}
	lists, err := checklists.Current(ctx, tx, access.App(companyID), nil)
	if err != nil {
		return err
	}
	at := db.Time(now)
	for n := range count {
		first := now.UTC().AddDate(0, 0, n%7-364)
		rule, err := json.Marshal(model.Rule{Frequency: model.FrequencyWeekly, Weekdays: []int{(int(first.Weekday())+6)%7 + 1}, Start: first.Format(time.DateOnly), Ends: model.EndsNever})
		if err != nil {
			return err
		}
		id, version, title, person := newID(), newID(), fmt.Sprintf("Weekly round %d", n+1), people[0]
		if n >= ownSchedules && len(people) > 1 {
			person = people[1+n%(len(people)-1)]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedules (id, company_id, title, title_key, category, rev, created_by, created_at, updated_at) VALUES (?, ?, ?, fold(?), 'Rounds', 1, ?, ?, ?)`,
			id, companyID, title, title, people[0], at, at); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, locks, swaps, early_days, early_hours, created_at) VALUES (?, ?, ?, ?, ?, '', '17:00', 0, 0, 0, 0, ?)`,
			version, id, first.Format(time.DateOnly), lists[n%len(lists)].ID, string(rule), at); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_people (version_id, user_id) VALUES (?, ?)`, version, person); err != nil {
			return err
		}
		for place := range bulkPlaces {
			site := sites[(n*bulkPlaces+place)%len(sites)]
			if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_sites (version_id, site_id) VALUES (?, ?)`, version, site); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`WITH RECURSIVE days (day) AS (SELECT ?1 UNION ALL SELECT date(day, '+7 days') FROM days WHERE date(day, '+7 days') < ?2)
				 INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason)
				 SELECT new_id(), ?3, ?4, ?5, ?6, day, day || 'T00:00:00.000Z', day || 'T17:00:00.000Z', iif(day < ?7, 'skipped', 'planned'), ?8, iif(day < ?7, 'The site was closed', '') FROM days`,
				first.Format(time.DateOnly), now.UTC().Format(time.DateOnly), companyID, id, version, site, now.UTC().AddDate(0, 0, -7).Format(time.DateOnly), at); err != nil {
				return err
			}
		}
	}
	return nil
}

// addMessages adds messages that everybody got, which began on one day after the other, half of them for three weeks each day.
// All were read and some were confirmed.
func addMessages(ctx context.Context, tx *sql.Tx, count int, now time.Time) error {
	at, days := db.Time(now), func(n int) string { return now.UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	for n := range count {
		id, first, last, frequency := newID(), -n, 7-n, model.MessageOnce
		if n%2 == 1 {
			last, frequency = 21-n, model.MessageDaily
		}
		for _, query := range []string{
			`INSERT INTO messages (id, company_id, author_id, rev, place, send_to, title, text, frequency, start_on, end_on, start_time, must_confirm, published_at, created_at, updated_at)
			 SELECT ?1, company_id, id, 2, 'all', iif(?3 = 'daily', 'people', 'sites'), 'Notice ' || ?2, 'Please read what is new at the sites this week.', ?3, ?4, ?5, '06:00', ?3 = 'daily', ?4 || 'T05:00:00.000Z', ?6, ?6 FROM users WHERE company_id = ?7 AND email = ?8`,
			`INSERT INTO message_targets (message_id, site_id) SELECT ?1, id FROM (SELECT id FROM sites WHERE ?3 = 'once' AND company_id = ?7 AND archived_at IS NULL ORDER BY id DESC LIMIT 50)`,
			`INSERT INTO message_targets (message_id, user_id) SELECT ?1, id FROM users WHERE ?3 = 'daily' AND company_id = ?7`,
			`INSERT INTO message_people (message_id, user_id, added_at) SELECT ?1, id, ?4 || 'T05:00:00.000Z' FROM users WHERE company_id = ?7`,
			`WITH RECURSIVE days (day) AS (SELECT ?4 UNION ALL SELECT date(day, '+1 day') FROM days WHERE ?3 = 'daily' AND day < min(?5, date(?6)))
			 INSERT INTO message_reads (message_id, day, user_id, read_at, confirmed_at) SELECT ?1, day, id, day || 'T08:00:00.000Z', iif(?3 = 'daily' AND email <> ?8, day || 'T08:01:00.000Z', NULL) FROM days, users WHERE company_id = ?7`,
		} {
			if _, err := tx.ExecContext(ctx, query, id, n+1, frequency, days(first), days(last), at, companyID, OwnerEmail); err != nil {
				return err
			}
		}
	}
	return nil
}

func quoted(ids []string) string { return `"` + strings.Join(ids, `","`) + `"` }

func idsOf(ctx context.Context, tx *sql.Tx, query string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
