package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

var (
	// ErrChanged is for a change that somebody made from an older state.
	ErrChanged = errors.New("somebody changed the schedule meanwhile")
	ErrStopped = errors.New("the schedule is stopped")
	// ErrOtherSites is for somebody who has access to some of the sites of a schedule only.
	ErrOtherSites = errors.New("the schedule has sites that this person has no access to")
)

type Service struct {
	db  *db.DB
	now func() time.Time
	// reading lets one file be read at a time, because a file can fill a lot of memory once it is unpacked.
	reading chan struct{}
}

func New(database *db.DB, now func() time.Time) *Service {
	return &Service{db: database, now: now, reading: make(chan struct{}, 1)}
}

// Save adds a schedule or changes it from a day on, and plans its audits.
func (s *Service) Save(ctx context.Context, who access.Person, id string, in model.ScheduleChange) (model.ScheduleView, error) {
	tidy(&in.ScheduleDetails)
	sent := func(tx *sql.Tx, now model.ScheduleView) (bool, error) {
		if now.StoppedFrom != "" || !sameDetails(now.ScheduleDetails, in.ScheduleDetails) {
			return false, nil
		}
		return has(ctx, tx, `SELECT 1 FROM schedule_versions v JOIN schedules s ON v.id = `+latest+` WHERE s.id = ? AND (s.rev = 1 OR v.from_on = ?)`, id, in.From)
	}
	return s.change(ctx, who, id, in.Rev, sent, func(tx *sql.Tx, who access.Person, before *model.ScheduleView) error {
		if err := s.check(ctx, tx, who, before, &in); err != nil {
			return err
		}
		now := db.Time(s.now())
		if before == nil {
			return add(ctx, tx, who, id, in.ScheduleDetails, now)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedules SET title = ?, title_key = fold(?), category = ?, description = ?, rev = ?, updated_at = ? WHERE id = ?`,
			in.Title, in.Title, in.Category, in.Description, in.Rev, now, id); err != nil {
			return err
		}
		if err := end(ctx, tx, id, in.From); err != nil {
			return err
		}
		return addVersion(ctx, tx, id, in.From, in.ScheduleDetails, now)
	})
}

// add writes a new schedule, from its first day on.
func add(ctx context.Context, tx *sql.Tx, who access.Person, id string, d model.ScheduleDetails, now string) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schedules (id, company_id, title, title_key, category, description, rev, created_by, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, ?, 1, ?, ?, ?)`,
		id, who.CompanyID, d.Title, d.Title, d.Category, d.Description, who.ID, now, now); err != nil {
		return err
	}
	return addVersion(ctx, tx, id, d.Rule.Start, d, now)
}

// Stop ends a schedule: there are no audits from a day on.
func (s *Service) Stop(ctx context.Context, who access.Person, id string, in model.ScheduleStop) (model.ScheduleView, error) {
	sent := func(_ *sql.Tx, now model.ScheduleView) (bool, error) { return now.StoppedFrom == in.From, nil }
	return s.change(ctx, who, id, in.Rev, sent, func(tx *sql.Tx, who access.Person, before *model.ScheduleView) error {
		if before == nil {
			return audits.ErrNotFound
		}
		today, err := s.today(ctx, tx, who.CompanyID, before.SiteIDs)
		if err != nil {
			return err
		}
		if _, err := time.Parse(time.DateOnly, in.From); err != nil || in.From < today {
			r := &audits.Refusal{}
			r.Add("from", "Pick today or a later date.")
			return r
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedules SET stopped_from = ?, rev = ?, updated_at = ? WHERE id = ?`, in.From, in.Rev, db.Time(s.now()), id); err != nil {
			return err
		}
		return end(ctx, tx, id, in.From)
	})
}

// change does one change of a schedule and brings the planned audits in line with it. sent says whether the schedule is
// what the same change made of it already. before is nil for a new one.
func (s *Service) change(ctx context.Context, who access.Person, id string, rev int, sent func(tx *sql.Tx, now model.ScheduleView) (bool, error),
	work func(tx *sql.Tx, who access.Person, before *model.ScheduleView) error) (model.ScheduleView, error) {
	var out model.ScheduleView
	if !audits.ValidID(id) {
		return out, audits.ErrNotFound
	}
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		before, err := view(ctx, tx, who, id)
		if errors.Is(err, audits.ErrNotFound) {
			theirs, err := has(ctx, tx, `SELECT 1 FROM schedules WHERE id = ?`, id)
			if err != nil {
				return err
			}
			if theirs || rev != 1 {
				return audits.ErrNotFound
			}
			if err := work(tx, who, nil); err != nil {
				return err
			}
			out, err = view(ctx, tx, who, id)
			return err
		}
		if err != nil {
			return err
		}
		if before.OtherSites > 0 {
			return ErrOtherSites
		}
		if before.Rev == rev {
			again, err := sent(tx, before)
			if err != nil {
				return err
			}
			if again {
				out = before
				return nil
			}
		}
		if before.Rev != rev-1 {
			return ErrChanged
		}
		if before.StoppedFrom != "" {
			return ErrStopped
		}
		if err := work(tx, who, &before); err != nil {
			return err
		}
		out, err = view(ctx, tx, who, id)
		return err
	})
	if err != nil {
		return out, err
	}
	return out, s.plan(ctx, id)
}

// end takes everything the schedule says from a day on away.
func end(ctx context.Context, tx *sql.Tx, id, from string) error {
	_, err := tx.ExecContext(ctx, `UPDATE schedule_versions SET until_on = ? WHERE schedule_id = ? AND (until_on IS NULL OR until_on > ?)`, from, id, from)
	return err
}

func addVersion(ctx context.Context, tx *sql.Tx, id, from string, in model.ScheduleDetails, now string) error {
	rule, err := json.Marshal(in.Rule)
	if err != nil {
		return err
	}
	versionID := uuid.Must(uuid.NewV7()).String()
	warn := any(nil)
	if in.Warns {
		warn = in.WarnNumber
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, warn_number, warn_unit, notify, locks, swaps, early_days, early_hours, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		versionID, id, from, in.ChecklistID, string(rule), in.StartTime, in.FinishBy, warn, in.WarnUnit, in.Notify, in.Locks, in.Swaps, in.EarlyDays, in.EarlyHours, now); err != nil {
		return err
	}
	for _, list := range []struct {
		query string
		ids   []string
	}{
		{`INSERT INTO schedule_sites (version_id, site_id) VALUES (?, ?)`, in.SiteIDs},
		{`INSERT INTO schedule_people (version_id, user_id) VALUES (?, ?)`, in.PeopleIDs},
	} {
		for _, chosen := range list.ids {
			if _, err := tx.ExecContext(ctx, list.query, versionID, chosen); err != nil {
				return err
			}
		}
	}
	return nil
}

func sameDetails(a, b model.ScheduleDetails) bool {
	for _, d := range []*model.ScheduleDetails{&a, &b} {
		d.SiteIDs, d.PeopleIDs = slices.Sorted(slices.Values(d.SiteIDs)), slices.Sorted(slices.Values(d.PeopleIDs))
	}
	return reflect.DeepEqual(a, b)
}

// tidy takes off spaces, and what belongs to a choice that was not made.
func tidy(d *model.ScheduleDetails) {
	d.Title, d.Category, d.Description, d.Notify = oneLine(d.Title), oneLine(d.Category), strings.TrimSpace(d.Description), strings.TrimSpace(d.Notify)
	d.SiteIDs, d.PeopleIDs = unique(d.SiteIDs), unique(d.PeopleIDs)
	d.Rule.Weekdays = slices.Compact(slices.Sorted(slices.Values(d.Rule.Weekdays)))
	if d.Rule.Weekdays == nil {
		d.Rule.Weekdays = []int{}
	}
	if !d.Warns {
		d.WarnNumber, d.WarnUnit = 0, model.WarnUnitHours
	}
	if !d.Notifies {
		d.Notify = ""
	}
	if !d.Early {
		d.EarlyDays, d.EarlyHours = 0, 0
	}
}

// check looks at every field, also at what only the database knows. What was chosen before can stay, also when nobody
// could choose it now. What somebody has no access to is as if it was not there.
func (s *Service) check(ctx context.Context, tx *sql.Tx, who access.Person, before *model.ScheduleView, in *model.ScheduleChange) error {
	today, err := s.today(ctx, tx, who.CompanyID, in.SiteIDs)
	if err != nil {
		return err
	}
	from, had := "", model.ScheduleView{}
	if before != nil {
		from, had = in.From, *before
		if from == "" {
			from = "none"
		}
	}
	r := &audits.Refusal{}
	wrong := Check(in.ScheduleDetails, today, from, had.Rule.Start)
	for _, field := range []string{"title", "category", "description", "checklistId", "siteIds", "peopleIds", "frequency", "every", "weekdays", "monthDay", "day", "week", "start",
		"ends", "times", "until", "from", "rule", "startTime", "finishBy", "warnNumber", "notify", "early"} {
		if wrong[field] != "" {
			r.Add(field, wrong[field])
		}
	}
	// More than the form offers is not looked up.
	if len(in.SiteIDs) <= maxChosen && len(in.PeopleIDs) <= maxChosen {
		departments, err := departmentsOf(ctx, tx, who.CompanyID, in.SiteIDs)
		if err != nil {
			return err
		}
		for _, list := range []struct {
			field, query, message string
			ids, before           []string
			covered               func(id string) bool
		}{
			{"checklistId", `SELECT 1 FROM checklists WHERE company_id = ? AND id = ? AND (archived_at IS NULL AND current_version_id IS NOT NULL OR ?)`, "Choose a checklist from the list.", []string{in.ChecklistID}, []string{had.ChecklistID},
				func(id string) bool { return who.Covers(access.Thing{Checklist: id}) }},
			{"siteIds", `SELECT 1 FROM sites WHERE company_id = ? AND id = ? AND (archived_at IS NULL OR ?)`, "Choose the sites from the list.", in.SiteIDs, had.SiteIDs,
				func(id string) bool { return who.Covers(access.Thing{Site: id, Department: departments[id]}) }},
			{"peopleIds", `SELECT 1 FROM users u WHERE company_id = ? AND id = ? AND (disabled_at IS NULL AND ` + access.Has(model.MayDoAudits, `u`) + ` OR ?)`, "Choose the people from the list.", in.PeopleIDs, had.PeopleIDs,
				func(string) bool { return true }},
		} {
			for _, id := range list.ids {
				ok, err := has(ctx, tx, list.query, who.CompanyID, id, slices.Contains(list.before, id))
				if err != nil {
					return err
				}
				if !ok || !list.covered(id) {
					r.Add(list.field, list.message)
				}
			}
		}
		if r.Fields["checklistId"] == "" && slices.ContainsFunc(in.SiteIDs, func(id string) bool {
			return !who.Covers(access.Thing{Site: id, Department: departments[id], Checklist: in.ChecklistID})
		}) {
			r.Add("siteIds", notTogether)
		}
	}
	if len(r.Fields) > 0 {
		return r
	}
	return nil
}

// notTogether is for a site and a checklist that somebody has access to, but not to the two together.
const notTogether = "You do not have access to this checklist at all of these sites."

// departmentsOf returns the department of each of these sites, or an empty text.
func departmentsOf(ctx context.Context, q db.Queryer, companyID string, siteIDs []string) (map[string]string, error) {
	ids, err := json.Marshal(siteIDs)
	if err != nil {
		return nil, err
	}
	var found string
	var departments map[string]string
	if err := q.QueryRowContext(ctx, `SELECT json_group_object(id, coalesce(department_id, '')) FROM sites WHERE company_id = ? AND id IN (SELECT value FROM json_each(?))`, companyID, string(ids)).Scan(&found); err != nil {
		return nil, err
	}
	return departments, json.Unmarshal([]byte(found), &departments)
}

// today is the earliest day it is at one of these sites, or at the owner of the company without any.
func (s *Service) today(ctx context.Context, q db.Queryer, companyID string, siteIDs []string) (string, error) {
	ids, err := json.Marshal(siteIDs)
	if err != nil {
		return "", err
	}
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT time_zone FROM sites WHERE company_id = ? AND id IN (SELECT value FROM json_each(?))`, companyID, string(ids))
	zones, err := scanAll(rows, err, func(rows *sql.Rows, zone *string) error { return rows.Scan(zone) })
	if err != nil {
		return "", err
	}
	if len(zones) == 0 {
		rows, err := q.QueryContext(ctx, `SELECT time_zone FROM users WHERE company_id = ? AND is_owner = 1 ORDER BY created_at, id LIMIT 1`, companyID)
		if zones, err = scanAll(rows, err, func(rows *sql.Rows, zone *string) error { return rows.Scan(zone) }); err != nil {
			return "", err
		}
	}
	return earliest(s.now(), zones), nil
}

// earliest is the first of the days it is now in some time zones.
func earliest(now time.Time, zones []string) string {
	today := ""
	for _, name := range zones {
		if there := now.In(zoneOf(name)).Format(time.DateOnly); today == "" || there < today {
			today = there
		}
	}
	if today == "" {
		today = now.UTC().Format(time.DateOnly)
	}
	return today
}

// latest is the last version of a schedule s: what the form shows and the list. Of a stopped one it is the last there was.
const latest = `(SELECT id FROM schedule_versions WHERE schedule_id = s.id ORDER BY created_at DESC, id DESC LIMIT 1)`

// Get returns one schedule, or audits.ErrNotFound when there is none with that id or somebody has access to none of its sites.
func (s *Service) Get(ctx context.Context, who access.Person, id string) (model.ScheduleView, error) {
	return view(ctx, s.db.Read, who, id)
}

func view(ctx context.Context, q db.Queryer, who access.Person, id string) (model.ScheduleView, error) {
	found, err := views(ctx, q, who, `s.id = ?`, id)
	if err != nil {
		return model.ScheduleView{}, err
	}
	if len(found) == 0 {
		return model.ScheduleView{}, audits.ErrNotFound
	}
	return found[0], nil
}

// at is an SQL condition for the sites x of a version v that somebody sets up. The plus keeps SQLite with the few sites of
// the version, instead of going through every site of a department for each one.
func at(who access.Person) (string, []any) {
	return who.Filter(model.MaySetUp, `+x.site_id`, `v.checklist_id`)
}

// shown is an SQL condition for the schedules with a last version v that somebody can see: with one of these sites.
func shown(who access.Person) (string, []any) {
	covered, args := at(who)
	if covered == `true` {
		return covered, nil
	}
	return `EXISTS (SELECT 1 FROM schedule_sites x WHERE x.version_id = v.id AND ` + covered + `)`, args
}

// views returns the schedules that somebody can see and a condition is true for, with the sites that they have access to.
func views(ctx context.Context, q db.Queryer, who access.Person, where string, args ...any) ([]model.ScheduleView, error) {
	covered, places := at(who)
	some, one := shown(who)
	rows, err := q.QueryContext(ctx,
		`SELECT s.id, s.rev, s.title, s.category, s.description, coalesce(s.stopped_from, ''), v.checklist_id, v.rule, v.start_time, v.finish_by,
		   v.warn_number IS NOT NULL, coalesce(v.warn_number, 0), v.warn_unit, v.notify <> '', v.notify, v.locks, v.swaps, v.early_days + v.early_hours > 0, v.early_days, v.early_hours,
		   (SELECT json_group_array(x.id) FROM (SELECT i.id FROM schedule_sites x JOIN sites i ON i.id = x.site_id WHERE x.version_id = v.id AND `+covered+` ORDER BY i.name_key, i.id) x),
		   (SELECT count(*) FROM schedule_sites x WHERE x.version_id = v.id AND NOT `+covered+`),
		   (SELECT json_group_array(x.id) FROM (SELECT u.id FROM schedule_people c JOIN users u ON u.id = c.user_id WHERE c.version_id = v.id ORDER BY fold(u.first_name || ' ' || u.last_name), u.id) x),
		   (SELECT json_group_object(x.id, x.name) FROM (
		      SELECT i.id, i.name FROM schedule_sites x JOIN sites i ON i.id = x.site_id WHERE x.version_id = v.id AND i.archived_at IS NOT NULL AND `+covered+`
		      UNION ALL SELECT u.id, trim(u.first_name || ' ' || u.last_name) FROM schedule_people c JOIN users u ON u.id = c.user_id WHERE c.version_id = v.id AND u.id NOT IN (`+able+`)
		      UNION ALL SELECT l.id, l.name FROM checklists l WHERE l.id = v.checklist_id AND l.archived_at IS NOT NULL) x)
		 FROM schedules s JOIN schedule_versions v ON v.id = `+latest+` WHERE s.company_id = ? AND `+some+` AND `+where, slices.Concat(places, places, places, []any{who.CompanyID, who.CompanyID}, one, args)...)
	return scanAll(rows, err, func(rows *sql.Rows, v *model.ScheduleView) error {
		var rule, sites, people, gone string
		if err := rows.Scan(&v.ID, &v.Rev, &v.Title, &v.Category, &v.Description, &v.StoppedFrom, &v.ChecklistID, &rule, &v.StartTime, &v.FinishBy,
			&v.Warns, &v.WarnNumber, &v.WarnUnit, &v.Notifies, &v.Notify, &v.Locks, &v.Swaps, &v.Early, &v.EarlyDays, &v.EarlyHours, &sites, &v.OtherSites, &people, &gone); err != nil {
			return err
		}
		return errors.Join(json.Unmarshal([]byte(rule), &v.Rule), json.Unmarshal([]byte(sites), &v.SiteIDs), json.Unmarshal([]byte(people), &v.PeopleIDs), json.Unmarshal([]byte(gone), &v.Gone))
	})
}

// PageSize is how many schedules the list shows at a time.
const PageSize = 50

// List returns one page of the schedules that match, by title: the ones that go on, or the ones that were stopped. What
// it says of them is about the sites that somebody has access to.
func (s *Service) List(ctx context.Context, who access.Person, search string, stopped bool, page int) (model.ScheduleList, error) {
	var out model.ScheduleList
	covered, places := at(who)
	some, one := shown(who)
	from := ` FROM schedules s JOIN schedule_versions v ON v.id = ` + latest + ` JOIN checklists c ON c.id = v.checklist_id
		WHERE s.company_id = ? AND (s.stopped_from IS NOT NULL) = ? AND ` + some
	args := append([]any{who.CompanyID, stopped}, one...)
	for _, word := range strings.Fields(search) {
		from += ` AND instr(fold(s.title || char(10) || s.category || char(10) || c.name || char(10) ||
			coalesce((SELECT group_concat(i.name, char(10)) FROM schedule_sites x JOIN sites i ON i.id = x.site_id WHERE x.version_id = v.id AND ` + covered + `), '')), fold(?)) > 0`
		args = append(append(args, places...), word)
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*)`+from, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	now := s.now()
	next, theirs := who.Covered(`o.site_id`, `w.checklist_id`)
	rows, err := tx.QueryContext(ctx,
		`SELECT s.id, s.title, s.category, coalesce(s.stopped_from, ''), c.name, c.archived_at IS NOT NULL, v.rule, v.finish_by,
		   (SELECT json_array(count(*), count(i.archived_at), coalesce(min(i.name), '')) FROM schedule_sites x JOIN sites i ON i.id = x.site_id WHERE x.version_id = v.id AND `+covered+`),
		   (SELECT json_array(count(*), count(*) FILTER (WHERE u.id NOT IN (`+able+`)), coalesce(min(trim(u.first_name || ' ' || u.last_name)), '')) FROM schedule_people x JOIN users u ON u.id = x.user_id WHERE x.version_id = v.id),
		   coalesce((SELECT min(day) FROM (SELECT (SELECT o.day FROM occurrences o WHERE o.version_id = w.id AND o.day >= ? AND o.state = 'planned' AND o.due_at > ? AND `+next+` ORDER BY o.day LIMIT 1) AS day
		     FROM schedule_versions w WHERE w.schedule_id = s.id)), '')`+from+` ORDER BY s.title_key, s.id LIMIT ? OFFSET ?`,
		slices.Concat(places, []any{who.CompanyID, now.UTC().AddDate(0, 0, -1).Format(time.DateOnly), db.Time(now)}, theirs, args, []any{PageSize, max(page, 0) * PageSize})...)
	out.Schedules, err = scanAll(rows, err, func(rows *sql.Rows, r *model.ScheduleRow) error {
		var archived bool
		var rule, sites, people string
		if err := rows.Scan(&r.ID, &r.Title, &r.Category, &r.StoppedFrom, &r.ChecklistName, &archived, &rule, &r.FinishBy, &sites, &people, &r.Next); err != nil {
			return err
		}
		var sitesGone, peopleGone int
		err := errors.Join(json.Unmarshal([]byte(rule), &r.Rule),
			json.Unmarshal([]byte(sites), &[]any{&r.Sites, &sitesGone, &r.SiteName}), json.Unmarshal([]byte(people), &[]any{&r.People, &peopleGone, &r.PersonName}))
		switch {
		case r.StoppedFrom != "":
		case archived:
			r.Problem = model.ScheduleProblemChecklist
		case sitesGone == r.Sites:
			r.Problem = model.ScheduleProblemSites
		case peopleGone == r.People:
			r.Problem = model.ScheduleProblemPeople
		case sitesGone > 0:
			r.Problem = model.ScheduleProblemSite
		case peopleGone > 0:
			r.Problem = model.ScheduleProblemPerson
		}
		return err
	})
	return out, err
}

// Choices returns the titles and categories used before, and the tags of the sites and the people in use, as far as somebody can see them.
func (s *Service) Choices(ctx context.Context, who access.Person) (model.ScheduleChoices, error) {
	var out model.ScheduleChoices
	text := func(rows *sql.Rows, text *string) error { return rows.Scan(text) }
	some, one := shown(who)
	from := ` FROM schedules s JOIN schedule_versions v ON v.id = ` + latest + ` WHERE s.company_id = ? AND ` + some
	args := append([]any{who.CompanyID}, one...)
	rows, err := s.db.Read.QueryContext(ctx, `SELECT s.title`+from+` GROUP BY s.title_key ORDER BY s.title_key LIMIT 200`, args...)
	if out.Titles, err = scanAll(rows, err, text); err != nil {
		return out, err
	}
	rows, err = s.db.Read.QueryContext(ctx, `SELECT s.category`+from+` AND s.category <> '' GROUP BY fold(s.category) ORDER BY fold(s.category) LIMIT 200`, args...)
	if out.Categories, err = scanAll(rows, err, text); err != nil {
		return out, err
	}
	sites, places := who.Covered(`i.id`, ``)
	rows, err = s.db.Read.QueryContext(ctx,
		`SELECT t.name, json_group_array(i.id) FROM tags t JOIN tag_categories c ON c.id = t.category_id JOIN site_tags x ON x.tag_id = t.id JOIN sites i ON i.id = x.site_id AND i.archived_at IS NULL
		 WHERE t.company_id = ? AND t.archived_at IS NULL AND c.archived_at IS NULL AND c.shown_on = 'sites' AND `+sites+` GROUP BY t.id ORDER BY fold(t.name), t.id`, append([]any{who.CompanyID}, places...)...)
	if out.SiteTags, err = scanAll(rows, err, readTag); err != nil {
		return out, err
	}
	rows, err = s.db.Read.QueryContext(ctx,
		`SELECT t.name, json_group_array(u.id) FROM tags t JOIN tag_categories c ON c.id = t.category_id JOIN user_tags x ON x.tag_id = t.id JOIN users u ON u.id = x.user_id AND u.disabled_at IS NULL
		 WHERE t.company_id = ? AND t.archived_at IS NULL AND c.archived_at IS NULL AND c.shown_on = 'people' GROUP BY t.id ORDER BY fold(t.name), t.id`, who.CompanyID)
	out.PeopleTags, err = scanAll(rows, err, readTag)
	return out, err
}

func readTag(rows *sql.Rows, tag *model.ScheduleTag) error {
	var ids string
	if err := rows.Scan(&tag.Name, &ids); err != nil {
		return err
	}
	return json.Unmarshal([]byte(ids), &tag.IDs)
}

// Look returns what the form tells before a schedule is saved: which days have the same audit from another schedule
// already, and which ones of its own stay as they are.
func (s *Service) Look(ctx context.Context, who access.Person, id string, in model.ScheduleChange) (model.ScheduleLook, error) {
	out := model.ScheduleLook{Clashes: []model.ScheduleClash{}, Kept: []model.ScheduleKept{}}
	in.SiteIDs = unique(in.SiteIDs)
	if len(in.SiteIDs) > maxChosen {
		return out, nil
	}
	now := s.now()
	first, last := max(in.From, now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)), now.UTC().AddDate(0, 0, ahead+1).Format(time.DateOnly)
	ruleWrong := false
	checkRule(in.Rule, "", "", func(string, string) { ruleWrong = true })
	if !ruleWrong {
		var err error
		if out.Clashes, err = clashing(ctx, s.db.Read, who, id, in.ChecklistID, in.SiteIDs, Days(in.Rule, first, last), now); err != nil {
			return out, err
		}
	}
	if in.From == "" {
		return out, nil
	}
	covered, places := sets(who)
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT i.name, o.day, o.state, iif(o.state = 'planned', coalesce(trim(u.first_name || ' ' || u.last_name), ''), '') FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN sites i ON i.id = o.site_id LEFT JOIN users u ON u.id = o.assigned_to
		 WHERE o.schedule_id = ? AND o.company_id = ? AND o.day >= ? AND (o.state IN ('started', 'done', 'skipped') OR o.state = 'planned' AND (o.due_at <= ? OR o.assigned_to IS NOT NULL)) AND `+covered+`
		 ORDER BY o.day, i.name_key LIMIT 100`, append([]any{id, who.CompanyID, in.From, db.Time(now)}, places...)...)
	out.Kept, err = scanAll(rows, err, func(rows *sql.Rows, k *model.ScheduleKept) error {
		return rows.Scan(&k.SiteName, &k.Day, &k.State, &k.AssignedTo)
	})
	return out, err
}

// sameAudit are the audits of other schedules with a checklist at some sites on some days. The ones that nobody did
// in time do not count.
const sameAudit = `SELECT i.name, o.day, s.title FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id JOIN schedules s ON s.id = o.schedule_id JOIN sites i ON i.id = o.site_id
	WHERE o.company_id = ? AND o.site_id IN (SELECT value FROM json_each(?)) AND o.day IN (SELECT value FROM json_each(?)) AND o.schedule_id <> ? AND v.checklist_id = ?
	AND o.state <> 'dropped' AND (o.state <> 'planned' OR o.due_at > ?) AND `

func clashing(ctx context.Context, q db.Queryer, who access.Person, exceptID, checklistID string, siteIDs, days []string, now time.Time) ([]model.ScheduleClash, error) {
	sites, err := json.Marshal(siteIDs)
	if err != nil {
		return nil, err
	}
	on, err := json.Marshal(days)
	if err != nil {
		return nil, err
	}
	covered, places := sets(who)
	rows, err := q.QueryContext(ctx, sameAudit+covered+` ORDER BY o.day, i.name_key, s.title_key LIMIT 100`, append([]any{who.CompanyID, string(sites), string(on), exceptID, checklistID, db.Time(now)}, places...)...)
	return scanAll(rows, err, func(rows *sql.Rows, c *model.ScheduleClash) error { return rows.Scan(&c.SiteName, &c.Day, &c.Title) })
}

func has(ctx context.Context, q db.Queryer, query string, args ...any) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (`+query+`)`, args...).Scan(&found)
	return found, err
}

// scanAll reads every row with a function that says where its columns go.
func scanAll[T any](rows *sql.Rows, err error, scan func(rows *sql.Rows, into *T) error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []T{}
	for rows.Next() {
		var one T
		if err := scan(rows, &one); err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, rows.Err()
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// unique leaves out the ids that are there twice.
func unique(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
