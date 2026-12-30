package migrations_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/seed"
	"audit/internal/testkit"
	"audit/migrations"
)

// A database from before a day could be handed over. Its planned audits stay as they are, also when the step is taken back.
func TestPlannedAuditsFromBeforeHandingOver(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`,
		`INSERT INTO users (id, company_id, email, first_name, time_zone, created_at, updated_at) VALUES ('person', 'one', 'someone@before.example', 'Before', 'Europe/Paris', ?1, ?1)`,
		`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`,
		`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`,
		`INSERT INTO schedules (id, company_id, title, title_key, rev, created_by, created_at, updated_at) VALUES ('schedule', 'one', 'S', 's', 1, 'person', ?1, ?1)`,
		`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, warn_number, locks, swaps, early_days, early_hours, created_at)
			VALUES ('from', 'schedule', '2027-01-11', 'list', '{}', '', '15:00', 24, 0, 0, 0, 0, ?1)`,
		`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, reason)
			VALUES ('occurrence', 'one', 'schedule', 'from', 'site', '2027-01-11', 'a', 'b', 'skipped', ?1, 'Closed')`,
	} {
		if _, err := database.Write.ExecContext(ctx, query, db.Time(testkit.Start)); err != nil {
			t.Fatal(query, err)
		}
	}
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		var got string
		if err := database.Read.QueryRowContext(ctx, `SELECT concat_ws('|', id, opens_at, due_at, state, reason, rev, coalesce(assigned_to, assigned_by, warn_at, warned_at, late_told_at, done_told_at, 'none'),
			(SELECT coalesce(weekly_after, 'off') FROM companies), (SELECT count(*) FROM pragma_foreign_key_check)) FROM occurrences`).Scan(&got); err != nil || got != "occurrence|a|b|skipped|Closed|0|none|off|0" {
			t.Errorf("%s: %s, %v", step, got, err)
		}
		if _, err := provider.DownTo(ctx, 11); err != nil {
			t.Fatal(step, err)
		}
	}
}

// A database from before there were roles. Everybody can do afterwards what they could do before, a company has one
// owner, and a company that is added later has its two roles as well.
func TestPeopleFromBeforeRoles(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	insert := func(query string) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, db.Time(testkit.Start)); err != nil {
			t.Fatal(query, err)
		}
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1), ('two', 'Two', ?1, ?1)`)
	insert(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, created_at, updated_at) VALUES
		('auditor', 'one', 'auditor@before.example', 'A', 'Europe/Paris', 0, '1', ?1), ('owner', 'one', 'owner@before.example', 'O', 'Europe/Paris', 1, '2', ?1),
		('second', 'one', 'second@before.example', 'S', 'Europe/Paris', 1, '3', ?1), ('other', 'two', 'other@before.example', 'T', 'Europe/Paris', 1, ?1, ?1)`)
	insert(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`)
	insert(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`)
	insert(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, '{"sections":[]}', ?1)`)
	insert(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		VALUES ('audit', 'one', 'version', 'site', 'auditor', '2027-01-11', ?1, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`)
	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
	}
	const people = `SELECT group_concat(u.id || ' ' || is_owner || ' ' || coalesce(r.name || iif(r.company_id = u.company_id, '', ' of another company'), 'none'), ', ' ORDER BY u.id) FROM users u LEFT JOIN roles r ON r.id = u.role_id`
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		// Taking the step back takes the roles away, so that nobody is more than an auditor after it.
		second := map[string]string{"brought up to date": "Admin"}[step]
		check(step, people, "auditor 0 Auditor, other 1 none, owner 1 none, second 0 "+cmp.Or(second, "Auditor"))
		check(step, `SELECT group_concat(r.company_id || ' ' || r.name || ' ' || json_array_length(a.gives), ', ' ORDER BY r.company_id, r.name) FROM roles r JOIN role_access_rules x ON x.role_id = r.id
			JOIN access_rules a ON a.id = x.rule_id AND a.company_id = r.company_id`, "one Admin 8, one Auditor 3, two Admin 8, two Auditor 3")
		check(step, `SELECT created_by FROM audits`, "auditor")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		if _, err := database.Write.ExecContext(ctx, `UPDATE users SET is_owner = 1 WHERE id = 'auditor'`); err == nil {
			t.Error(step, "a company got a second owner")
		}
		if _, err := provider.DownTo(ctx, 12); err != nil {
			t.Fatal(step, err)
		}
	}
	if _, err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	insert(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('three', 'Three', ?1, ?1)`)
	check("a company made later", `SELECT group_concat(r.name || ' ' || a.gives, ', ' ORDER BY r.name) FROM roles r JOIN role_access_rules x ON x.role_id = r.id JOIN access_rules a ON a.id = x.rule_id WHERE r.company_id = 'three'`,
		`Admin ["do_audits","remove_audits","set_up","manage_people","see_results","see_all_actions","approve_actions","approve_audits"], Auditor ["do_audits","remove_audits","see_results"]`)
}

// Finished audits from before approvals are finished once and stay so. Taking the step back leaves an audit that waited
// finished, and its report where it is.
func TestAuditsFromBeforeApprovals(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 13); err != nil {
		t.Fatal(err)
	}
	run := func(query string) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, db.Time(testkit.Start)); err != nil {
			t.Fatal(query, err)
		}
	}
	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
	}
	run(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`)
	run(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, created_at, updated_at) VALUES ('owner', 'one', 'owner@before.example', 'O', 'Europe/Paris', 1, ?1, ?1)`)
	run(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`)
	run(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`)
	run(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, '{"sections":[]}', ?1)`)
	run(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, status, audit_date, started_at, finished_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at) VALUES
		('done', 'one', 'version', 'site', 'owner', 'owner', 'finished', '2027-01-11', ?1, '2027-01-11T09:00:00.000Z', 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1),
		('begun', 'one', 'version', 'site', 'owner', 'owner', 'in_progress', '2027-01-11', ?1, NULL, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`)
	const audits = `SELECT group_concat(concat_ws(' ', id, status, finished_at, rounds, first_finished_at), ', ' ORDER BY id) FROM audits`
	const gives = `SELECT group_concat(name || ' ' || json_array_length(gives), ', ' ORDER BY name) FROM access_rules`
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		check(step, audits, "begun in_progress 0, done finished 2027-01-11T09:00:00.000Z 1 2027-01-11T09:00:00.000Z")
		check(step, gives, "Audits and reports 3, Everything 8")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		run(`INSERT INTO approval_rules (id, company_id, kind, approver_id, created_at, updated_at) VALUES ('rule', 'one', 'audits', 'owner', ?1, ?1)`)
		run(`INSERT INTO approval_rule_places (rule_id, site_id) VALUES ('rule', 'site')`)
		run(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, status, audit_date, started_at, finished_at, rounds, first_finished_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at) VALUES
			('waits', 'one', 'version', 'site', 'owner', 'owner', 'waiting', '2027-01-11', ?1, ?1, 1, ?1, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1),
			('back', 'one', 'version', 'site', 'owner', 'owner', 'sent_back', '2027-01-11', ?1, NULL, 1, ?1, 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`)
		run(`INSERT INTO audit_approvals (audit_id, round, rule_id, approver_id, signature, asked_id, asked_at, auditor_id) VALUES ('waits', 1, 'rule', 'owner', 0, 'owner', ?1, 'owner')`)
		run(`INSERT INTO sends (id, company_id, audit_id, created_by, subject, message, attach_pdf, highlights, combined, status, attempts, last_error, held, created_at) VALUES ('send', 'one', 'waits', 'owner', 'S', 'M', 1, 0, 0, 'waiting', 0, '', 1, ?1)`)
		run(`INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES ('job', 'approval-mail', 'approval-mail:x', '{}', ?1, ?1)`)
		if _, err := provider.DownTo(ctx, 13); err != nil {
			t.Fatal(step, err)
		}
		check(step, `SELECT group_concat(id || ' ' || status, ', ' ORDER BY id) FROM audits`, "back in_progress, begun in_progress, done finished, waits finished")
		check(step, `SELECT status || ' ' || last_error FROM sends`, "failed It waited for approval when approvals were taken away. Send the report again.")
		check(step, gives, "Audits and reports 3, Everything 7")
		check(step, `SELECT count(*) FROM jobs`, "0")
		run(`DELETE FROM sends WHERE created_at = ?1`)
		run(`DELETE FROM audits WHERE id IN ('waits', 'back') AND created_at = ?1`)
	}
}

// Reports from before the archive are none of them in it, and planned audits keep their audits and their emails. Taking
// the step back leaves what was in the archive a report like any other, and keeps away what was deleted for good.
func TestReportsFromBeforeTheArchive(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 15); err != nil {
		t.Fatal(err)
	}
	run := func(query string) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, db.Time(testkit.Start)); err != nil {
			t.Fatal(query, err)
		}
	}
	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
	}
	run(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`)
	run(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, created_at, updated_at) VALUES ('owner', 'one', 'owner@before.example', 'O', 'Europe/Paris', 1, ?1, ?1)`)
	run(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`)
	run(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`)
	run(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, '{"sections":[]}', ?1)`)
	run(`INSERT INTO schedules (id, company_id, title, title_key, rev, created_by, created_at, updated_at) VALUES ('schedule', 'one', 'S', 's', 1, 'owner', ?1, ?1)`)
	run(`INSERT INTO schedule_versions (id, schedule_id, from_on, checklist_id, rule, start_time, finish_by, locks, swaps, early_days, early_hours, created_at)
		VALUES ('from', 'schedule', '2027-01-11', 'list', '{}', '', '15:00', 0, 0, 0, 0, ?1)`)
	run(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, status, audit_date, started_at, finished_at, rounds, first_finished_at, occurrence_id, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		VALUES ('done', 'one', 'version', 'site', 'owner', 'owner', 'finished', '2027-01-11', ?1, ?1, 1, ?1, 'monday', 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`)
	run(`INSERT INTO occurrences (id, company_id, schedule_id, version_id, site_id, day, opens_at, due_at, state, state_at, audit_id, warned_at, rev) VALUES
		('monday', 'one', 'schedule', 'from', 'site', '2027-01-11', 'a', 'b', 'done', ?1, 'done', ?1, 3),
		('tuesday', 'one', 'schedule', 'from', 'site', '2027-01-12', 'c', 'd', 'planned', ?1, NULL, NULL, 0)`)
	run(`INSERT INTO schedule_mails (id, company_id, user_id, kind, email, created_at, updated_at) VALUES ('mail', 'one', 'owner', 'before', 'owner@before.example', ?1, ?1)`)
	run(`INSERT INTO schedule_mail_items (mail_id, occurrence_id) VALUES ('mail', 'monday')`)

	const days = `SELECT group_concat(concat_ws(' ', id, day, opens_at, due_at, state, audit_id, rev, warned_at), ', ' ORDER BY id) FROM occurrences`
	const before = "monday 2027-01-11 a b done done 3 2027-01-11T07:00:00.000Z, tuesday 2027-01-12 c d planned 0"
	const guard = `SELECT sql FROM sqlite_schema WHERE name = 'action_events_no_delete'`
	var guarded string
	if err := database.Read.QueryRowContext(ctx, guard).Scan(&guarded); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		check(step, days, before)
		check(step, `SELECT count(*) FROM schedule_mail_items WHERE occurrence_id = 'monday'`, "1")
		check(step, `SELECT count(*) FROM audits WHERE archived_at IS NULL AND archived_by IS NULL AND in_charge_id IS NULL`, "1")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		for _, query := range []string{
			`UPDATE occurrences SET late = 1`, `UPDATE occurrences SET audit_id = NULL WHERE id = 'monday'`, `UPDATE occurrences SET state = 'done' WHERE id = 'tuesday'`,
		} {
			if _, err := database.Write.ExecContext(ctx, query); err == nil {
				t.Errorf("%s: %s was allowed", step, query)
			}
		}
		run(`UPDATE audits SET archived_at = ?1, archived_by = 'owner', in_charge_id = 'owner'`)
		run(`UPDATE occurrences SET state = 'done', late = 1, state_at = ?1 WHERE id = 'tuesday'`)
		run(`INSERT INTO deleted_audits (id, company_id, checklist_name, site_name, audit_date, own, deleted_by, deleted_at) VALUES ('gone', 'one', 'List', 'Site', '2027-01-12', '["owner"]', 'owner', ?1)`)
		run(`INSERT INTO downloads (id, company_id, user_id, kind, request, created_at) VALUES ('zip', 'one', 'owner', 'pdfs', '{}', ?1)`)
		run(`INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES ('job', 'download-pdfs', 'download:zip', '{}', ?1, ?1)`)
		if _, err := provider.DownTo(ctx, 15); err != nil {
			t.Fatal(step, err)
		}
		check(step, days, strings.Replace(before, "planned", "dropped", 1))
		check(step, `SELECT group_concat(id) FROM removed_audits`, "gone")
		check(step, guard, guarded)
		check(step, `SELECT count(*) FROM jobs`, "0")
		check(step, `SELECT count(*) FROM schedule_mail_items`, "1")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		run(`UPDATE occurrences SET state = 'planned' WHERE id = 'tuesday' AND state_at = ?1`)
		run(`DELETE FROM removed_audits WHERE removed_at = ?1`)
	}
}

// The texts that the questions had as tags become the report tags of their checklist. What was published stays as it is.
func TestTagsFromBeforeThereWereCodes(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, append([]any{db.Time(testkit.Start)}, args...)...); err != nil {
			t.Fatal(query, err)
		}
	}
	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s\ngot  %s, %v\nwant %s", step, query, got, err, want)
		}
	}
	content := func(tags string) string {
		return `{"sections":[{"id":"tags","name":"tags","groups":[{"id":"g","name":"","questions":[{"id":"q","text":"Q","tags":` + tags + `,"links":["no tag"]}]}]}]}`
	}
	run(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1), ('two', 'Two', ?1, ?1)`)
	run(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('live', 'one', 'Live', 'live', ?1, ?1), ('draft', 'one', 'Draft', 'draft', ?1, ?1), ('theirs', 'two', 'Live', 'live', ?1, ?1), ('plain', 'one', 'Plain', 'plain', ?1, ?1)`)
	run(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('old', 'live', 1, ?2, ?1), ('new', 'live', 2, ?3, ?1), ('other', 'theirs', 1, ?3, ?1), ('none', 'plain', 1, ?4, ?1)`,
		content(`["Long gone"]`), content(`["Allergens","Temperature of the food"," "]`), content(`[]`))
	run(`UPDATE checklists SET current_version_id = 'new', updated_at = ?1 WHERE id = 'live'`)
	run(`UPDATE checklists SET current_version_id = 'other', updated_at = ?1 WHERE id = 'theirs'`)
	run(`UPDATE checklists SET current_version_id = 'none', updated_at = ?1 WHERE id = 'plain'`)
	run(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, created_at, updated_at) VALUES ('owner', 'one', 'owner@before.example', 'O', 'Europe/Paris', 1, ?1, ?1)`)
	run(`INSERT INTO checklist_drafts (checklist_id, content, rev, updated_by, updated_at) VALUES ('live', ?2, 1, 'owner', ?1), ('draft', ?3, 1, 'owner', ?1)`, content(`["allergens ","ÜBER","über"]`), content(`["F1"]`))
	const versions = `SELECT group_concat(id || content, '' ORDER BY id) FROM checklist_versions`
	var before string
	if err := database.Read.QueryRowContext(ctx, versions).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		check(step, `SELECT group_concat(concat_ws(' ', company_id, checklist_id, code, code_key, description), ', ' ORDER BY company_id, checklist_id, code_key) FROM report_tags WHERE archived_at IS NULL`,
			"one draft F1 f1 F1, one live Allergens allergens Allergens, one live Temperature of the food temperature of the food Temperature of the food, one live ÜBER über ÜBER, two theirs Allergens allergens Allergens, two theirs Temperature of the food temperature of the food Temperature of the food")
		check(step, versions, before)
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		run(`INSERT INTO extra_fields (id, company_id, name, name_key, version, in_list, required, place, created_at, updated_at) VALUES ('field', 'one', 'F', 'f', 1, 1, 1, 1, ?1, ?1)`)
		run(`INSERT INTO extra_field_versions (field_id, version, label, type, choices) VALUES ('field', 1, substr(?1, 1, 4), 'text', '[]')`)
		if _, err := provider.DownTo(ctx, 16); err != nil {
			t.Fatal(step, err)
		}
		check(step, versions, before)
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
	}
}

// Audits that were finished before figures were kept get them, from the answers that they have. An answer to a question
// that was not asked in the end is not among them. Files that were asked for are still there.
func TestAuditsFromBeforeFigures(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, append([]any{db.Time(testkit.Start)}, args...)...); err != nil {
			t.Fatal(query, err)
		}
	}
	check := func(step, query, want string) {
		t.Helper()
		var got string
		if err := database.Read.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v\nwant %s", step, got, err, want)
		}
	}
	const question = `{"id":"%","text":"Q","type":"buttons","active":true,"weight":1,"answers":[{"id":"P","name":"Pass","score":100},{"id":"F","name":"Fail","score":0,"countsAsFailed":true,"failsAudit":true},{"id":"N","name":"N/A"}]`
	ask := func(id, more string) string { return strings.Replace(question, "%", id, 1) + more + `}` }
	content := `{"sections":[{"id":"first","name":"First","groups":[{"id":"g","name":"","questions":[` + ask("floor", "") + `,` + ask("mop", `,"showIf":{"questionId":"floor","is":true,"answerId":"F"}`) + `]}]},
		{"id":"last","name":"Last","groups":[{"id":"h","name":"","questions":[` + ask("door", "") + `,` + ask("lamp", "") + `,{"id":"note","text":"Note","type":"text","active":true}]}]}]}`
	run(`INSERT INTO companies (id, name, created_at, updated_at) VALUES ('one', 'One', ?1, ?1)`)
	run(`INSERT INTO users (id, company_id, email, first_name, time_zone, is_owner, created_at, updated_at) VALUES ('owner', 'one', 'owner@before.example', 'O', 'Europe/Paris', 1, ?1, ?1)`)
	run(`INSERT INTO sites (id, company_id, name, name_key, time_zone, created_at, updated_at) VALUES ('site', 'one', 'Site', 'site', 'Europe/Paris', ?1, ?1)`)
	run(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES ('list', 'one', 'List', 'list', ?1, ?1)`)
	run(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES ('version', 'list', 1, ?2, ?1)`, content)
	for id, status := range map[string]string{"done": "finished", "asked": "waiting", "back": "sent_back", "going": "in_progress", "put away": "finished"} {
		run(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, status, audit_date, started_at, finished_at, rounds, first_finished_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
			VALUES (?2, 'one', 'version', 'site', 'owner', 'owner', ?3, '2027-01-11', ?1, iif(?3 = 'in_progress', NULL, ?1), ?3 <> 'in_progress', iif(?3 = 'in_progress', NULL, ?1), 1, 'none', 0, 0, 0, 0, '[]', '[]', ?1, ?1)`, id, status)
		run(`INSERT INTO answers (audit_id, question_id, value, rev, updated_at) VALUES (?2, 'floor', '"P"', 1, ?1), (?2, 'mop', '"F"', 1, ?1), (?2, 'door', '"F"', 1, ?1), (?2, 'lamp', '"N"', 1, ?1), (?2, 'note', '"Fine"', 1, ?1)`, id)
	}
	run(`UPDATE answers SET value = '"F"', updated_at = ?1 WHERE audit_id = 'asked' AND question_id = 'floor'`)
	run(`UPDATE audits SET archived_at = ?1 WHERE id = 'put away'`)
	run(`INSERT INTO downloads (id, company_id, user_id, kind, request, status, total, done, name, size, until, created_at) VALUES ('zip', 'one', 'owner', 'pdfs', '{"ids":["done"]}', 'ready', 1, 1, 'Reports.zip', 5, ?1, ?1), ('soon', 'one', 'owner', 'export', '{}', 'waiting', 0, 0, '', 0, NULL, ?1)`)
	const kept = "soon export waiting 0 {}, zip pdfs ready 5 2027-01-11T07:00:00.000Z {\"ids\":[\"done\"]}"
	const each = `first floor 1000, last door 0101, last lamp 0010, last note 0000`
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		for id, want := range map[string]string{"done": each, "put away": each, "asked": `first floor 0101, first mop 0101, last door 0101, last lamp 0010, last note 0000`, "back": "", "going": ""} {
			check(step, `SELECT coalesce(group_concat(concat_ws(' ', section_id, question_id, passed || failed || not_applicable || critical), ', ' ORDER BY place), '') FROM answer_results WHERE audit_id = '`+id+`'`, want)
		}
		check(step, `SELECT group_concat(concat_ws(' ', id, kind, status, size, until, request), ', ' ORDER BY id) FROM downloads`, kept)
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		run(`INSERT INTO downloads (id, company_id, user_id, kind, request, created_at) VALUES ('photos', 'one', 'owner', 'photos', '{}', ?1)`)
		run(`INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES ('job', 'download-photos', 'download:photos', '{}', ?1, ?1)`)
		if _, err := provider.DownTo(ctx, 17); err != nil {
			t.Fatal(step, err)
		}
		check(step, `SELECT group_concat(concat_ws(' ', id, kind, status, size, until, request), ', ' ORDER BY id) FROM downloads`, kept)
		check(step, `SELECT count(*) FROM jobs`, "0")
		check(step, `SELECT count(*) FROM sqlite_schema WHERE name LIKE 'answer_results%'`, "0")
		check(step, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
	}
}

// Everything that was there before messages stays as it was, also when they are taken back.
func TestEverythingFromBeforeMessages(t *testing.T) {
	t.Parallel()
	ctx, database := t.Context(), testkit.Sample(t)
	if err := seed.Bulk(ctx, database, seed.Size{Sites: 30, Audits: 40, OldChecklists: 2, Schedules: 4}, testkit.Start); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Add(ctx, database.Write, "test", "kept", "", testkit.Start); err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	back := func(step string) {
		t.Helper()
		if _, err := provider.DownTo(ctx, 18); err != nil {
			t.Fatal(step, err)
		}
	}
	back("before")
	before := everyRow(t, database)
	for _, table := range []string{"sites", "audits", "answers", "answer_results", "actions", "action_events", "audit_approvals", "schedules", "occurrences", "files", "roles", "jobs"} {
		if len(before[table]) == 0 {
			t.Errorf("no %s to look at", table)
		}
	}
	for _, step := range []string{"brought up to date", "taken back and brought up to date again"} {
		if _, err := database.Migrate(ctx); err != nil {
			t.Fatal(step, err)
		}
		after := everyRow(t, database)
		for _, table := range []string{"message_mails", "message_people", "message_reads", "message_reminders", "message_targets", "messages", "user_tags"} {
			if rows, ok := after[table]; !ok || len(rows) > 0 {
				t.Errorf("%s: %s has %d rows, and is there: %v", step, table, len(rows), ok)
			}
			delete(after, table)
		}
		same(t, step, after, before)
		at := db.Time(testkit.Start)
		if _, err := database.Write.ExecContext(ctx, `INSERT INTO messages (id, company_id, author_id, rev, place, send_to, title, text, frequency, start_on, end_on, start_time, must_confirm, created_at, updated_at)
			SELECT 'm', company_id, id, 1, '', 'people', 'T', '', 'once', '', '', '', 0, ?1, ?1 FROM users WHERE is_owner LIMIT 1`, at); err != nil {
			t.Fatal(step, err)
		}
		if _, err := database.Write.ExecContext(ctx, `INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES ('m1', 'message-mail', 'message:1', '{}', ?1, ?1), ('m2', 'message-people', 'message-people', '{}', ?1, ?1)`, at); err != nil {
			t.Fatal(step, err)
		}
		back(step)
		same(t, step+", then taken back", everyRow(t, database), before)
	}
}

// everyRow has the rows of each table as text, in an order that only depends on what is in them.
func everyRow(t *testing.T, database *db.DB) map[string][]string {
	t.Helper()
	list := func(query string) (texts []string) {
		rows, err := database.Read.QueryContext(t.Context(), query)
		if err != nil {
			t.Fatal(query, err)
		}
		defer rows.Close()
		for rows.Next() {
			var text string
			if err := rows.Scan(&text); err != nil {
				t.Fatal(query, err)
			}
			texts = append(texts, text)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(query, err)
		}
		return texts
	}
	if broken := list(`SELECT "table" FROM pragma_foreign_key_check`); len(broken) > 0 {
		t.Error("rows that point nowhere in", broken)
	}
	all := map[string][]string{}
	for _, table := range list(`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version'`) {
		quoted := list(`SELECT group_concat('quote("' || name || '")', ' || char(10) || ') FROM pragma_table_info('` + table + `')`)
		all[table] = list(`SELECT ` + quoted[0] + ` AS line FROM "` + table + `" ORDER BY line`)
	}
	return all
}

func same(t *testing.T, step string, got, want map[string][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d tables, want %d", step, len(got), len(want))
	}
	for table, rows := range want {
		if !slices.Equal(got[table], rows) {
			t.Errorf("%s: %s changed", step, table)
		}
	}
}
