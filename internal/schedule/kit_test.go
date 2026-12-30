package schedule_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

// kit is the sample company on Monday 11 January 2027, 07:00 in the time zone of its sites, without a schedule.
type kit struct {
	t                               *testing.T
	db                              *db.DB
	schedule                        *schedule.Service
	audits                          *audits.Service
	now                             time.Time
	company, list, version, archive string
	harbour, mill, kiosk            string
	amara, tom, priya, joel         string
	other                           testkit.Other
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, db: testkit.Sample(t), now: testkit.Start}
	k.other = testkit.Elsewhere(t, k.db)
	clock := func() time.Time { return k.now }
	k.schedule = schedule.New(k.db, clock)
	k.audits = audits.New(k.db, slog.New(slog.DiscardHandler), clock)
	k.audits.OnBegin(k.schedule.Start)
	k.audits.OnFinish(k.schedule.Finish)
	k.audits.OnRemove(k.schedule.Remove)
	k.scan(`SELECT c.company_id, c.id, v.id FROM checklists c JOIN checklist_versions v ON v.id = c.current_version_id WHERE v.content LIKE '%Fire log up to date%'`, &k.company, &k.list, &k.version)
	for code, id := range map[string]*string{"HS": &k.harbour, "MR": &k.mill, "SK": &k.kiosk} {
		k.scan(`SELECT id FROM sites WHERE code = '`+code+`'`, id)
	}
	for name, id := range map[string]*string{"Amara": &k.amara, "Tom": &k.tom, "Priya": &k.priya, "Joel": &k.joel} {
		k.scan(`SELECT id FROM users WHERE first_name = '`+name+`'`, id)
	}
	return k
}

// who is a person, with what they may do now.
func (k *kit) who(id string) access.Person {
	k.t.Helper()
	return testkit.Who(k.t, k.db, id)
}

// stranger is the owner of another company.
func stranger() access.Person { return access.App("other") }

// auditor is who started an audit.
func (k *kit) auditor(audit string) access.Person {
	k.t.Helper()
	return k.who(k.text(`SELECT created_by FROM audits WHERE id = '` + audit + `'`))
}

func (k *kit) exec(query string, args ...any) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), query, args...); err != nil {
		k.t.Fatal(query, err)
	}
}

func (k *kit) scan(query string, into ...any) {
	k.t.Helper()
	if err := k.db.Read.QueryRowContext(k.t.Context(), query).Scan(into...); err != nil {
		k.t.Fatal(query, err)
	}
}

func (k *kit) text(query string) string {
	k.t.Helper()
	var text string
	k.scan(query, &text)
	return text
}

// daily is an audit at Mill Road on every day from tomorrow on, for Amara and Tom, by 15:00.
func (k *kit) daily(set func(*model.ScheduleChange)) model.ScheduleChange {
	c := model.ScheduleChange{Rev: 1, ScheduleDetails: model.ScheduleDetails{
		Title: "Food safety", ChecklistID: k.list, SiteIDs: []string{k.mill}, PeopleIDs: []string{k.amara, k.tom}, StartTime: "08:00", FinishBy: "15:00", WarnUnit: model.WarnUnitHours,
		Rule: model.Rule{Frequency: model.FrequencyDaily, Every: 1, Unit: model.RuleUnitDays, Weekdays: []int{}, MonthDay: model.MonthDayLast, Day: 1, Week: 1, Weekday: 1, Start: "2027-01-12", Ends: model.EndsNever, Times: 1},
	}}
	if set != nil {
		set(&c)
	}
	return c
}

func (k *kit) save(id string, c model.ScheduleChange) model.ScheduleView {
	k.t.Helper()
	got, err := k.schedule.Save(k.t.Context(), k.who(k.amara), id, c)
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

// add saves a new schedule and returns its id.
func (k *kit) add(set func(*model.ScheduleChange)) string {
	k.t.Helper()
	id := testkit.NewID()
	k.save(id, k.daily(set))
	return id
}

// job does the job that plans, which always wants to come back.
func (k *kit) job() {
	k.t.Helper()
	var again jobs.Again
	if err := k.schedule.PlanAll(k.t.Context(), nil); !errors.As(err, &again) || !again.At.Equal(k.now.Add(time.Hour)) {
		k.t.Fatal(err)
	}
}

// days are the days of a schedule with their state, such as "12 planned, 13 started", of January 2027.
func (k *kit) days(id, until string) string {
	k.t.Helper()
	return k.text(`SELECT coalesce(group_concat(substr(day, 9) || ' ' || state, ', ' ORDER BY day, site_id), '') FROM occurrences WHERE schedule_id = '` + id + `' AND state <> 'dropped' AND day <= '` + until + `'`)
}

func (k *kit) count(id string) (n int) {
	k.t.Helper()
	k.scan(`SELECT count(*) FROM occurrences WHERE state <> 'dropped' AND schedule_id = '`+id+`'`, &n)
	return n
}

func (k *kit) at(id, day string) string {
	k.t.Helper()
	return k.text(`SELECT id FROM occurrences WHERE schedule_id = '` + id + `' AND day = '` + day + `'`)
}

func (k *kit) state(occurrence string) string {
	k.t.Helper()
	return k.text(`SELECT state FROM occurrences WHERE id = '` + occurrence + `'`)
}

// details are what a phone sends when somebody starts an audit from the schedule at a time.
func (k *kit) details(occurrence, person string, at time.Time) model.AuditDetails {
	k.t.Helper()
	var site string
	k.scan(`SELECT site_id FROM occurrences WHERE id = '`+occurrence+`'`, &site)
	return model.AuditDetails{ChecklistVersionID: k.version, SiteID: site, AuditorID: person, Date: at.Format(time.DateOnly), StartedAt: db.Time(at), Rev: 1, OccurrenceID: occurrence, SentAt: db.Time(k.now)}
}

func (k *kit) begin(id string, person string, d model.AuditDetails) model.AuditPlan {
	k.t.Helper()
	if _, err := k.audits.Save(k.t.Context(), k.who(person), id, d); err != nil {
		k.t.Fatal(err)
	}
	return k.of(id)
}

// start starts a planned audit now and returns the audit and what the schedule says of it.
func (k *kit) start(occurrence, person string) (string, model.AuditPlan) {
	k.t.Helper()
	id := testkit.NewID()
	return id, k.begin(id, person, k.details(occurrence, person, k.now))
}

func (k *kit) remove(audit string) {
	k.t.Helper()
	if err := k.audits.Delete(k.t.Context(), k.auditor(audit), audit); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) name(person string) string {
	k.t.Helper()
	return k.text(`SELECT first_name || ' ' || last_name FROM users WHERE id = '` + person + `'`)
}

func (k *kit) of(audit string) model.AuditPlan {
	k.t.Helper()
	plan, err := k.schedule.Of(k.t.Context(), k.company, audit)
	if err != nil {
		k.t.Fatal(err)
	}
	if plan == nil {
		return model.AuditPlan{}
	}
	return *plan
}

func (k *kit) mine(person string) []model.Occurrence {
	k.t.Helper()
	all, err := schedule.Mine(k.t.Context(), k.db.Read, k.who(person), k.now)
	if err != nil {
		k.t.Fatal(err)
	}
	return all
}

// on moves the clock to a time in UTC, such as "2027-01-12 09:00".
func (k *kit) on(at string) {
	k.t.Helper()
	now, err := time.Parse("2006-01-02 15:04", at)
	if err != nil {
		k.t.Fatal(err)
	}
	k.now = now
}
