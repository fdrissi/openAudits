package db_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"audit/internal/db"
	"audit/internal/testkit"
)

func TestMigrateFromEmpty(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "a folder with spaces"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if applied, err := database.Migrate(ctx); err != nil || applied == 0 {
		t.Fatalf("applied %d, %v", applied, err)
	}
	if applied, err := database.Migrate(ctx); err != nil || applied != 0 {
		t.Errorf("a second run applied %d, %v", applied, err)
	}
	var tables []string
	rows, err := database.Read.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'goose_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	want := []string{"access_before", "access_rule_places", "access_rules", "action_events", "action_link_sessions", "action_links", "action_mails", "action_requests", "actions", "answer_results", "answers", "approval_link_sessions", "approval_links", "approval_mails", "approval_rule_places", "approval_rules", "audit_approvals", "audit_changes", "audit_fields", "audits", "checklist_drafts", "checklist_versions", "checklists", "companies", "connections", "deleted_audits", "departments", "downloads", "extra_field_versions", "extra_fields", "file_copies", "files", "fixers", "jobs", "link_tries", "logos", "message_mails", "message_people", "message_reads", "message_reminders", "message_targets", "messages", "occurrences", "password_asks", "password_links", "person_mails", "priorities", "reminder_actions", "reminder_mails", "reminders", "removed_audits", "report_designs", "report_settings", "report_tags", "role_access_rules", "roles", "schedule_mail_items", "schedule_mails", "schedule_people", "schedule_sites", "schedule_versions", "schedules", "send_recipients", "sends", "sessions", "sign_in_attempts", "site_departments_before", "site_recipients", "site_tags", "sites", "storage_move_failures", "storage_moves", "storages", "tag_categories", "tags", "user_places", "user_tags", "users"}
	if !slices.Equal(tables, want) {
		t.Errorf("tables %v, want %v", tables, want)
	}
}

func TestSettings(t *testing.T) {
	database := testkit.Database(t)
	for pragma, want := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "synchronous": "1"} {
		for name, pool := range map[string]db.Queryer{"write": database.Write, "read": database.Read} {
			var got string
			if err := pool.QueryRowContext(t.Context(), "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Errorf("%s of the %s pool is %q, want %q (%v)", pragma, name, got, want, err)
			}
		}
	}
	if _, err := database.Read.ExecContext(t.Context(), `DELETE FROM companies`); err == nil {
		t.Error("the read pool can write")
	}
}

func TestPublishedVersionNeverChanges(t *testing.T) {
	database := testkit.Sample(t)
	for name, change := range map[string]string{
		"update":  `UPDATE checklist_versions SET content = '{}'`,
		"delete":  `DELETE FROM checklist_versions`,
		"replace": `INSERT OR REPLACE INTO checklist_versions SELECT id, checklist_id, number, '{}', published_at FROM checklist_versions`,
	} {
		if _, err := database.Write.ExecContext(t.Context(), change); err == nil || !strings.Contains(err.Error(), "a published checklist version") {
			t.Errorf("%s: got %v, want the trigger to refuse it", name, err)
		}
	}
}
