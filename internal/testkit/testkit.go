// Package testkit gives the Go tests a database of their own.
package testkit

import (
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/storages"
)

// Password signs in the owner of the sample company. It exists only inside a test.
const Password = "seven grey boats at noon"

// Secret stands in for APP_SECRET. It exists only inside a test.
const Secret = "a secret for tests"

// Start is when the sample data is made.
var Start = time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)

// Database returns an empty, migrated database that goes away with the test.
func Database(t *testing.T) *db.DB {
	t.Helper()
	m, err := empty()
	if err != nil {
		t.Fatal(err)
	}
	return open(t, m)
}

func open(t *testing.T, m made) *db.DB {
	t.Helper()
	dir := t.TempDir()
	if err := m.database.writeTo(dir); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})
	return database
}

// Sample returns a database with the sample company.
func Sample(t *testing.T) *db.DB {
	t.Helper()
	database, _, _ := SampleWithFiles(t)
	return database
}

// SampleWithFiles also returns what keeps its files, and in which folder.
func SampleWithFiles(t *testing.T) (*db.DB, *files.Service, string) {
	t.Helper()
	m, err := sample()
	if err != nil {
		t.Fatal(err)
	}
	database, dir := open(t, m), t.TempDir()
	if err := m.kept.writeTo(dir); err != nil {
		t.Fatal(err)
	}
	return database, Files(t, database, dir), dir
}

// Files keeps the files of a database in a folder until the test ends.
func Files(t *testing.T, database *db.DB, dir string) *files.Service {
	t.Helper()
	kept, _ := FilesIn(t, storages.Options{DB: database, Dir: dir, Log: slog.New(slog.DiscardHandler), Now: time.Now})
	return kept
}

// FilesIn also returns the storages that the files are in.
func FilesIn(t *testing.T, o storages.Options) (*files.Service, *storages.Service) {
	t.Helper()
	o.Secret = Secret
	places, err := storages.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := places.Close(); err != nil {
			t.Error(err)
		}
	})
	kept, err := files.New(files.Options{DB: o.DB, Storages: places, Dir: o.Dir, Now: o.Now})
	if err != nil {
		t.Fatal(err)
	}
	return kept, places
}

// Who returns a person with what they may do now.
func Who(t *testing.T, database *db.DB, id string) access.Person {
	t.Helper()
	who := access.Person{ID: id}
	err := database.Read.QueryRowContext(t.Context(), `SELECT company_id FROM users WHERE id = ?`, id).Scan(&who.CompanyID)
	if err == nil {
		who, err = access.Now(t.Context(), database.Read, who)
	}
	if err != nil {
		t.Fatal(err)
	}
	return who
}

// Elsewhere adds a second company with a site, a person, a checklist and an audit in progress with one answer,
// one action, one photo, one bucket, a schedule with one planned audit, a message, and one of everything it is set up with, and returns their ids. Nobody of the sample company may ever learn about them.
func Elsewhere(t *testing.T, database *db.DB) Other {
	t.Helper()
	other := Other{Site: NewID(), Person: NewID(), Version: NewID(), Audit: NewID(), Action: NewID(), File: NewID(), Send: NewID(), Storage: NewID(),
		Department: NewID(), Fixer: NewID(), Tag: NewID(), TagCategory: NewID(), Logo: NewID(), Priority: NewID(), Schedule: NewID(), Occurrence: NewID(), Message: NewID()}
	at := db.Time(Start)
	for _, insert := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('other', 'Elsewhere', ?, ?)`, []any{at, at}},
		{`INSERT INTO logos (id, company_id, type, content, created_at) VALUES (?, 'other', 'image/png', x'00', ?)`, []any{other.Logo, at}},
		{`INSERT INTO departments (id, company_id, name, name_key, logo_id, created_at, updated_at) VALUES (?, 'other', 'Elsewhere department', 'elsewhere department', ?, ?, ?)`, []any{other.Department, other.Logo, at, at}},
		{`INSERT INTO fixers (id, company_id, name, name_key, email, is_default, created_at, updated_at) VALUES (?, 'other', 'Elsewhere fixer', 'elsewhere fixer', 'fixer@elsewhere.example', 1, ?, ?)`, []any{other.Fixer, at, at}},
		{`INSERT INTO tag_categories (id, company_id, name, name_key, shown_on, created_at, updated_at) VALUES (?, 'other', 'Elsewhere tags', 'elsewhere tags', 'sites', ?, ?)`, []any{other.TagCategory, at, at}},
		{`INSERT INTO tags (id, company_id, category_id, name, name_key, created_at, updated_at) VALUES (?, 'other', ?, 'Elsewhere tag', 'elsewhere tag', ?, ?)`, []any{other.Tag, other.TagCategory, at, at}},
		{`INSERT INTO sites (id, company_id, name, name_key, code, time_zone, department_id, usual_fixer_id, created_at, updated_at)
		  VALUES (?, 'other', 'Elsewhere site', 'elsewhere site', 'ELSE', 'Europe/Paris', ?, ?, ?, ?)`, []any{other.Site, other.Department, other.Fixer, at, at}},
		{`INSERT INTO site_tags (site_id, tag_id) VALUES (?, ?)`, []any{other.Site, other.Tag}},
		{`INSERT INTO users (id, company_id, email, first_name, time_zone, role_id, created_at, updated_at)
		  VALUES (?, 'other', 'someone@elsewhere.example', 'Elsewhere person', 'Europe/Paris', (SELECT id FROM roles WHERE company_id = 'other' AND type = 'auditor'), ?, ?)`, []any{other.Person, at, at}},
		{`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('other-list', 'other', 'Elsewhere list', 'elsewhere list', ?, ?)`, []any{at, at}},
		{`INSERT INTO priorities (id, company_id, checklist_id, name, name_key, due_in_days, colour, is_default, place, created_at, updated_at)
		  VALUES (?, 'other', 'other-list', 'Elsewhere priority', 'elsewhere priority', 3, 'green', 1, 4, ?, ?)`, []any{other.Priority, at, at}},
		{`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES (?, 'other-list', 1, '{"sections":[]}', ?)`, []any{other.Version, at}},
		{`UPDATE checklists SET current_version_id = ? WHERE id = 'other-list'`, []any{other.Version}},
		{`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		  VALUES (?, 'other', ?, ?, ?4, ?4, '2027-01-11', ?, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?, ?)`, []any{other.Audit, other.Version, other.Site, other.Person, at, at, at}},
		{`INSERT INTO answers (audit_id, question_id, value, rev, updated_at) VALUES (?, 'q', '"Elsewhere answer"', 1, ?)`, []any{other.Audit, at}},
		{`INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, priority, due_date, rev, created_at, updated_at)
		  VALUES (?, 'other', ?, 'q', 'Elsewhere action', ?, 'low', '2027-01-12', 1, ?, ?)`, []any{other.Action, other.Audit, other.Person, at, at}},
		{`INSERT INTO files (id, company_id, kind, audit_id, question_id, name, type, size, sha256, taken_at, created_by, rev, created_at, updated_at)
		  VALUES (?, 'other', 'photo', ?, 'q', 'Elsewhere photo', 'image/jpeg', 1, '', ?, ?, 1, ?, ?)`, []any{other.File, other.Audit, at, other.Person, at, at}},
		{`INSERT INTO connections (company_id, kind, settings, updated_at)
		  VALUES ('other', 'mail', '{"server":"127.0.0.1","port":1,"security":"none","fromAddress":"audits@elsewhere.example"}', ?)`, []any{at}},
		{`INSERT INTO storages (id, company_id, provider, name, settings, active, created_at)
		  VALUES (?, 'other', 'other', 'Elsewhere photos', '{"endpoint":"http://127.0.0.1:1","region":"us-east-1","bucket":"elsewhere"}', 1, ?)`, []any{other.Storage, at}},
		{`INSERT INTO report_settings (checklist_id, company_id, site_recipients, "to", cc, bcc, subject, message, attach_pdf, highlights, combined, updated_at)
		  VALUES ('other-list', 'other', 1, '[]', '[]', '[]', 'Elsewhere subject', '', 1, 1, 1, ?)`, []any{at}},
		{`INSERT INTO site_recipients (site_id, company_id, kind, email) VALUES (?, 'other', 'to', 'someone@elsewhere.example')`, []any{other.Site}},
		{`INSERT INTO sends (id, company_id, audit_id, created_by, subject, message, attach_pdf, highlights, combined, created_at)
		  VALUES (?, 'other', ?, ?, 'Elsewhere subject', '', 1, 1, 1, ?)`, []any{other.Send, other.Audit, other.Person, at}},
		{`INSERT INTO send_recipients (send_id, email, kind, place) VALUES (?, 'someone@elsewhere.example', 'to', 0)`, []any{other.Send}},
		{`INSERT INTO schedules (id, company_id, title, title_key, category, rev, created_by, created_at, updated_at) VALUES (?, 'other', 'Elsewhere schedule', 'elsewhere schedule', 'Elsewhere category', 1, ?, ?, ?)`, []any{other.Schedule, other.Person, at, at}},
		{`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, locks, swaps, early_days, early_hours, created_at)
		  VALUES ('other-schedule', ?, '2027-01-11', 'other-list', '{"frequency":"daily","every":1,"unit":"days","weekdays":[],"monthDay":"last","day":1,"week":1,"weekday":1,"start":"2027-01-11","ends":"date","times":1,"until":"2027-01-11"}', '', '17:00', 0, 0, 0, 0, ?)`, []any{other.Schedule, at}},
		{`INSERT INTO schedule_sites (version_id, site_id) VALUES ('other-schedule', ?)`, []any{other.Site}},
		{`INSERT INTO schedule_people (version_id, user_id) VALUES ('other-schedule', ?)`, []any{other.Person}},
		{`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state_at) VALUES (?, 'other', ?, 'other-schedule', ?, '2027-01-11', '2027-01-10T23:00:00.000Z', '2027-01-11T16:00:00.000Z', ?)`,
			[]any{other.Occurrence, other.Schedule, other.Site, at}},
		{`INSERT INTO messages (id, company_id, author_id, rev, title, text, place, send_to, frequency, start_on, end_on, start_time, must_confirm, published_at, created_at, updated_at)
		  VALUES (?, 'other', ?, 1, 'Elsewhere message', 'Elsewhere words', 'all', 'people', 'daily', '2027-01-11', '2027-12-31', '00:00', 1, ?, ?, ?)`, []any{other.Message, other.Person, at, at, at}},
		{`INSERT INTO message_targets (message_id, user_id) VALUES (?, ?)`, []any{other.Message, other.Person}},
		{`INSERT INTO message_people (message_id, user_id, added_at) VALUES (?, ?, ?)`, []any{other.Message, other.Person, at}},
	} {
		if _, err := database.Write.ExecContext(t.Context(), insert.query, insert.args...); err != nil {
			t.Fatal(err)
		}
	}
	return other
}

// Other holds the ids of what the second company has.
type Other struct {
	Site, Person, Version, Audit, Action, File, Send, Storage string
	Department, Fixer, Tag, TagCategory, Logo, Priority       string
	Schedule, Occurrence, Message                             string
}

// NewID makes an id the way a phone does.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }
