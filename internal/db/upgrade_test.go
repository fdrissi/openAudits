package db_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/storages"
	"audit/internal/testkit"
	"audit/migrations"
)

// A database from before there were buckets, with files. They stay where they are, and open.
func TestFilesFromBeforeBuckets(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	database, err := db.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}

	company, person, at := testkit.NewID(), testkit.NewID(), db.Time(testkit.Start)
	photo, late := testkit.NewID(), testkit.NewID() // the content of the second one has not arrived yet
	for _, insert := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO companies (id, name, created_at, updated_at) VALUES (?, 'Before', ?, ?)`, []any{company, at, at}},
		{`INSERT INTO users (id, company_id, email, first_name, time_zone, created_at, updated_at) VALUES (?, ?, 'someone@before.example', 'Before', 'Europe/Paris', ?, ?)`, []any{person, company, at, at}},
		{`INSERT INTO files (id, company_id, kind, question_id, name, type, size, sha256, storage_id, stored_at, taken_at, created_by, rev, created_at, updated_at)
		  VALUES (?, ?, 'picture', 'q', 'a.jpg', 'image/jpeg', 9, 'x', 'local', ?, ?, ?, 1, ?, ?)`, []any{photo, company, at, at, person, at, at}},
		{`INSERT INTO files (id, company_id, kind, question_id, name, type, size, sha256, taken_at, created_by, rev, created_at, updated_at)
		  VALUES (?, ?, 'picture', 'q', 'b.jpg', 'image/jpeg', 9, 'x', ?, ?, 1, ?, ?)`, []any{late, company, at, person, at, at}},
	} {
		if _, err := database.Write.ExecContext(ctx, insert.query, insert.args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, copy := range []string{"full", "report", "thumb"} {
		key := "files/" + photo[len(photo)-2:] + "/" + photo + "/" + copy + ".jpg"
		path := filepath.Join(dir, "storage", key)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("the "+copy), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Write.ExecContext(ctx, `INSERT INTO file_copies (file_id, copy, storage_id, key, type, size, sha256) VALUES (?, ?, 'local', ?, 'image/jpeg', ?, 'x')`,
			photo, copy, key, len("the "+copy)); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() string {
		t.Helper()
		var all string
		if err := database.Read.QueryRowContext(ctx, `SELECT (SELECT group_concat(concat_ws(' ', id, storage_id, stored_at, sha256), ', ' ORDER BY id) FROM files) || '; ' ||
			(SELECT group_concat(concat_ws(' ', file_id, copy, storage_id, key, size), ', ' ORDER BY copy) FROM file_copies) || '; ' ||
			(SELECT group_concat(concat_ws(' ', id, created_at), ', ') FROM storages)`).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	before := rows()

	opens := func(step string) {
		t.Helper()
		if got := rows(); got != before {
			t.Errorf("%s: %s\nwant %s", step, got, before)
		}
		var broken int
		if err := database.Read.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken > 0 {
			t.Errorf("%s: %d rows point to nothing, %v", step, broken, err)
		}
	}
	if applied, err := database.Migrate(ctx); err != nil || applied == 0 {
		t.Fatalf("applied %d, %v", applied, err)
	}
	opens("brought up to date")
	kept, places := testkit.FilesIn(t, storages.Options{DB: database, Dir: dir, Log: slog.New(slog.DiscardHandler), Now: time.Now})
	for _, copy := range []string{"full", "report", "thumb"} {
		content, err := kept.Open(ctx, company, photo, copy)
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(content)
		content.Close()
		if string(text) != "the "+copy || err != nil {
			t.Errorf("%s is %q, %v", copy, text, err)
		}
	}
	got, err := places.List(ctx, company)
	if err != nil || len(got.Storages) != 1 || !got.Storages[0].Active || got.Storages[0].Files != 1 || got.Storages[0].Bytes != int64(len("the full"+"the report"+"the thumb")) {
		t.Errorf("storages %+v, %v", got, err)
	}

	// And back, which is for a mistake only.
	if _, err := provider.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	opens("taken back")
	if _, err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	opens("brought up to date again")
}

// The sample company as it was before there were departments, with a finished audit. Its report must not change.
func TestDataFromBeforeDepartments(t *testing.T) {
	t.Parallel()
	const company, audit = "019b6700-0000-7000-8000-000000000001", "01a2bff3-52cb-7df6-876b-73fba199979a"
	ctx := t.Context()
	read := func(name string) string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Write.ExecContext(ctx, read("before-departments.sql")); err != nil {
		t.Fatal(err)
	}
	// Two sites could have one name, also in other letters. An archived one does not count.
	at := db.Time(testkit.Start)
	for n, site := range []struct {
		name     string
		archived any
	}{{"MILL ROAD", nil}, {"Mill Road (2)", nil}, {"mill road", nil}, {"Mill Road", at}, {"Église", nil}, {"église", nil}} {
		if _, err := database.Write.ExecContext(ctx, `INSERT INTO sites (id, company_id, name, time_zone, archived_at, created_at, updated_at) VALUES (?, ?, ?, 'Europe/London', ?, ?, ?)`,
			"site-"+string(rune('a'+n)), company, site.name, site.archived, at, at); err != nil {
			t.Fatal(err)
		}
	}

	opens := func(step string) {
		t.Helper()
		report, err := audits.New(database, slog.New(slog.DiscardHandler), time.Now).Report(ctx, access.App(company), audit)
		if err != nil {
			t.Fatal(step, err)
		}
		body, err := json.Marshal(report)
		if want := read("report-before-departments.json"); err != nil || string(body)+"\n" != want {
			t.Errorf("%s: the report is\n%s\nwant\n%s%v", step, body, want, err)
		}
		var broken int
		if err := database.Read.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken > 0 {
			t.Errorf("%s: %d rows point to nothing, %v", step, broken, err)
		}
		sites, err := companies.Sites(ctx, database.Read, access.App(company), nil)
		if err != nil {
			t.Fatal(step, err)
		}
		var names []string
		for _, site := range sites {
			names = append(names, site.Name)
		}
		if want := []string{"Harbour Street", "Mill Road", "MILL ROAD (2)", "Mill Road (2) (site-b)", "mill road (3)", "Station Kiosk", "Église", "église (2)"}; !slices.Equal(names, want) {
			t.Errorf("%s: sites %q\nwant %q", step, names, want)
		}
	}
	if applied, err := database.Migrate(ctx); err != nil || applied == 0 {
		t.Fatalf("applied %d, %v", applied, err)
	}
	opens("brought up to date")

	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	opens("taken back and brought up to date again")
}

// Until names of checklists were unique, two could have the same one. What the list shows is worked out for the old ones too.
func TestChecklistsFromBeforeUniqueNames(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	at, later := db.Time(testkit.Start), db.Time(testkit.Start.Add(time.Hour))
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1), ('two', 'Two', ?1, ?1)`, at)
	insert(`INSERT INTO users (id, company_id, email, first_name, time_zone, created_at, updated_at) VALUES ('person', 'one', 'someone@before.example', 'Before', 'Europe/Paris', ?1, ?1)`, at)
	for n, list := range []struct {
		company, name string
		archived      any
	}{{"one", "Doors", nil}, {"one", "DOORS", nil}, {"one", "Doors (2)", nil}, {"one", "doors", nil}, {"one", "Doors", at}, {"two", "Doors", nil}, {"one", "Église", nil}, {"one", "église", nil}} {
		id := string(rune('a' + n))
		insert(`INSERT INTO checklists (id, company_id, name, archived_at, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?5)`, id, list.company, list.name, list.archived, at)
		insert(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES (?1 || '-1', ?1, 1, ?2, ?3)`, id,
			`{"sections":[{"groups":[{"questions":[{"active":true},{"active":false}]},{"questions":[{"active":true}]}]},{"groups":[]}]}`, at)
		if n != 1 {
			insert(`UPDATE checklists SET current_version_id = id || '-1' WHERE id = ?`, id)
		}
	}
	insert(`INSERT INTO checklist_drafts (checklist_id, content, rev, updated_by, updated_at) VALUES ('c', '{"sections":[{"groups":[{"questions":[{"active":true}]}]}]}', 1, 'person', ?)`, later)

	want := "a Doors 2, b DOORS (2) 0, c Doors (2) (c) 1 person, d doors (3) 2, e Doors 2 archived, f Doors 2, g Église 2, h église (2) 2"
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		var got string
		if err := database.Read.QueryRowContext(ctx, `SELECT group_concat(concat_ws(' ', id, name, questions, updated_by, iif(archived_at IS NULL, NULL, 'archived')), ', ' ORDER BY id) FROM checklists`).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
		if err := database.Read.QueryRowContext(ctx, `SELECT updated_at FROM checklists WHERE id = 'c'`).Scan(&got); err != nil || got != later {
			t.Errorf("%s: changed at %s, %v", step, got, err)
		}
		if _, err := database.Write.ExecContext(ctx, `INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('x', 'one', 'DOORS', fold('DOORS'), ?1, ?1)`, at); err == nil {
			t.Errorf("%s: two checklists can have the same name", step)
		}
		if _, err := provider.DownTo(ctx, 7); err != nil {
			t.Fatal(step, err)
		}
	}
}

// Actions from before they had steps get a priority, what they are about, and an event that says where they came from.
func TestActionsFromBeforeSteps(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	at, later := db.Time(testkit.Start), db.Time(testkit.Start.Add(time.Hour))
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1), ('two', 'Two', ?1, ?1)`, at)
	insert(`INSERT INTO users (id, company_id, email, first_name, time_zone, created_at, updated_at)
		VALUES ('auditor', 'one', 'a@before.example', 'Auditor', 'Europe/Paris', ?1, ?1), ('fixer', 'one', 'f@before.example', 'Fixer', 'Europe/Paris', ?1, ?1)`, at)
	insert(`INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES ('cafes', 'one', 'Cafes', 'cafes', ?1, ?1), ('kitchens', 'one', 'Kitchens', 'kitchens', ?1, ?1)`, at)
	insert(`INSERT INTO sites (id, company_id, name, name_key, time_zone, department_id, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', 'cafes', ?1, ?1)`, at)
	insert(`INSERT INTO fixers (id, company_id, name, name_key, email, cc, department_id, created_at, updated_at)
		VALUES ('outside', 'one', 'Outside', 'outside', 'out@before.example', '["cc@before.example"]', 'kitchens', ?1, ?1)`, at)
	insert(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`, at)
	insert(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, ?, ?)`,
		`{"sections":[{"groups":[{"questions":[{"id":"q1","text":"Are doors locked?"}]},{"questions":[{"id":"q2","text":"Is it clean?"}]}]}]}`, at)
	for _, audit := range []string{"done", "going on"} {
		insert(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
			VALUES (?1, 'one', 'version', 'site', 'auditor', '2027-01-11', ?2, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?2, ?2)`, audit, at)
	}
	insert(`UPDATE audits SET status = 'finished', finished_at = ? WHERE id = 'done'`, later)
	insert(`INSERT INTO answers (audit_id, question_id, value, rev, updated_at) VALUES ('done', 'q1', '"no"', 1, ?)`, at)
	for _, action := range []struct{ id, audit, question, user, email, priority string }{
		{"a", "done", "q1", "fixer", "", "high"}, {"b", "done", "q2", "", "out@before.example", "low"},
		{"c", "done", "q2", "fixer", "", "medium"}, {"d", "going on", "q1", "fixer", "", "medium"},
	} {
		insert(`INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, priority, due_date, rev, created_at, updated_at)
			VALUES (?1, 'one', ?2, ?3, 'Fix it', nullif(?4, ''), nullif(?5, ''), ?6, '2027-01-14', 3, ?7, ?7)`, action.id, action.audit, action.question, action.user, action.email, action.priority, at)
	}
	insert(`UPDATE actions SET archived_at = ? WHERE id = 'c'`, later) // its question was hidden

	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
	}
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		check(step, `SELECT group_concat(concat_ws('|', id, status, given_by, given_at, question, source_answer, department_id, copy_to, priority_name, priority_colour), ' ' ORDER BY id) FROM actions`,
			`a|open|auditor|`+later+`|Are doors locked?|"no"|cafes|[]|High|red `+
				`b|open|auditor|`+later+`|Is it clean?|kitchens|["cc@before.example"]|Low|blue `+
				`c|open||[]|Medium|amber d|open||[]|Medium|amber`)
		check(step, `SELECT group_concat(concat_ws('|', e.id, action_id, e.rev, what, e.status, e.date, e.user_id, e.at), ' ' ORDER BY e.id) FROM action_events e`,
			`a|a|3|given|open|2027-01-14|auditor|`+later+` b|b|3|given|open|2027-01-14|auditor|`+later)
		check(step, `SELECT group_concat(p.company_id || ' ' || p.name || ' ' || due_in_days || ' ' || is_default, ', ' ORDER BY p.company_id, place) FROM priorities p`,
			"one High 1 0, one Medium 2 1, one Low 7 0, two High 1 0, two Medium 2 1, two Low 7 0")
		check(step, `SELECT count(*) FROM actions a JOIN priorities p ON p.id = a.priority_id AND p.company_id = a.company_id AND p.standard = a.priority`, "4")
		check(step, `SELECT group_concat(id || ' ' || replace(search_key, char(10), '/'), ', ' ORDER BY id) FROM actions`, "a are doors locked?/fix it, b is it clean?/fix it, c , d ")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		for _, query := range []string{`UPDATE action_events SET text = 'x'`, `DELETE FROM action_events`} {
			if _, err := database.Write.ExecContext(ctx, query); err == nil {
				t.Errorf("%s: %s was allowed", step, query)
			}
		}
		if step == "brought up to date" {
			insert(`UPDATE actions SET status = 'waiting' WHERE id = 'a'`)
		}
		if _, err := provider.DownTo(ctx, 8); err != nil {
			t.Fatal(step, err)
		}
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('three', 'Three', ?1, ?1)`, at)
	if _, err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('four', 'Four', ?1, ?1)`, at)
	check("companies made before and after", `SELECT group_concat(company_id || ' ' || standard, ', ' ORDER BY company_id, place) FROM priorities WHERE company_id IN ('three', 'four')`,
		"four high, four medium, four low, three high, three medium, three low")
}

// A database from before there were schedules. Its audits have none, and stay as they are when the step is taken back.
func TestAuditsFromBeforeSchedules(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	insert := func(query string) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, db.Time(testkit.Start)); err != nil {
			t.Fatal(query, err)
		}
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`)
	insert(`INSERT INTO users (id, company_id, email, first_name, time_zone, created_at, updated_at) VALUES ('person', 'one', 'someone@before.example', 'Before', 'Europe/Paris', ?1, ?1)`)
	insert(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`)
	insert(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`)
	insert(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, '{"sections":[]}', ?1)`)
	insert(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		VALUES ('audit', 'one', 'version', 'site', 'person', '2027-01-11', ?1, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`)
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		var got string
		if err := database.Read.QueryRowContext(ctx, `SELECT concat_ws('|', a.id, coalesce(occurrence_id, 'none'), apart, clock_off, (SELECT count(*) FROM occurrences), (SELECT count(*) FROM pragma_foreign_key_check)) FROM audits a`).
			Scan(&got); err != nil || got != "audit|none||0|0|0" {
			t.Errorf("%s: %s, %v", step, got, err)
		}
		insert(`INSERT INTO schedules (id, company_id, title, title_key, rev, created_by, created_at, updated_at) VALUES ('schedule', 'one', 'S', 's', 1, 'person', ?1, ?1)`)
		insert(`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, locks, swaps, early_days, early_hours, created_at)
			VALUES ('from', 'schedule', '2027-01-11', 'list', '{}', '', '15:00', 0, 0, 0, 0, ?1)`)
		insert(`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, audit_id)
			VALUES ('occurrence', 'one', 'schedule', 'from', 'site', '2027-01-11', '', '', 'started', ?1, 'audit')`)
		insert(`UPDATE audits SET occurrence_id = 'occurrence' WHERE updated_at = ?1`)
		for _, query := range []string{
			`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state_at) VALUES ('second', 'one', 'schedule', 'from', 'site', '2027-01-11', '', '', '')`,
			`UPDATE occurrences SET state = 'planned'`, `UPDATE occurrences SET audit_id = NULL`,
		} {
			if _, err := database.Write.ExecContext(ctx, query); err == nil {
				t.Errorf("%s: %s was allowed", step, query)
			}
		}
		if _, err := provider.DownTo(ctx, 10); err != nil {
			t.Fatal(step, err)
		}
	}
}
