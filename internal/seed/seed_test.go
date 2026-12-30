package seed_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"audit/internal/access"
	"audit/internal/checklists"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/seed"
	"audit/internal/testkit"
)

func count(t *testing.T, database *db.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := database.Read.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSampleChecklists(t *testing.T) {
	database := testkit.Sample(t)
	var companyID string
	if err := database.Read.QueryRowContext(t.Context(), `SELECT id FROM companies`).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	list, err := checklists.Current(t.Context(), database.Read, access.App(companyID), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		questions int
		critical  []int
	}{
		"Food safety":    {18, []int{1, 2, 4, 12, 13, 18}},
		"Fire safety":    {10, []int{1, 2, 3}},
		"Opening checks": {12, nil},
	}
	if len(list) != len(want) {
		t.Fatalf("%d checklists, want %d", len(list), len(want))
	}
	ids := map[string]bool{}
	for _, c := range list {
		var content model.Content
		if err := json.Unmarshal(c.Content, &content); err != nil {
			t.Fatal(err)
		}
		n, critical := 0, []int(nil)
		for _, section := range content.Sections {
			for _, group := range section.Groups {
				for _, q := range group.Questions {
					n++
					if q.Critical {
						critical = append(critical, n)
					}
					if ids[q.ID] || q.Weight != 1 || !q.Required || !q.Active || len(q.Answers) != 3 || q.Action.AnswerIDs[0] != q.Answers[1].ID {
						t.Errorf("%s, question %d: %+v", c.Name, n, q)
					}
					ids[q.ID] = true
				}
			}
		}
		if n != want[c.Name].questions || !slices.Equal(critical, want[c.Name].critical) {
			t.Errorf("%s has %d questions, critical %v, want %+v", c.Name, n, critical, want[c.Name])
		}
	}
}

func TestEverybodyCanSignIn(t *testing.T) {
	database := testkit.Sample(t)
	if n := count(t, database, `SELECT count(*) FROM users`); n != 4 {
		t.Errorf("%d people, want 4", n)
	}
	if n := count(t, database, `SELECT count(*) FROM users WHERE password_hash = ''`); n != 0 {
		t.Errorf("%d people have no password", n)
	}
	if n := count(t, database, `SELECT count(*) FROM users u JOIN roles r ON r.id = u.role_id WHERE r.type = 'auditor' AND u.is_owner = 0`); n != 3 {
		t.Errorf("%d auditors, want 3", n)
	}
}

func TestRunTwice(t *testing.T) {
	database, kept, _ := testkit.SampleWithFiles(t)
	added, err := seed.Run(t.Context(), database, kept, testkit.Password+" again", testkit.Start)
	if added || err != nil {
		t.Errorf("second run: added %v, %v", added, err)
	}
	if n := count(t, database, `SELECT (SELECT count(*) FROM companies) * 100 + (SELECT count(*) FROM sites) * 10 + (SELECT count(*) FROM checklists)`); n != 133 {
		t.Errorf("a second run changed the data: %d", n)
	}
}

func TestRefusesOtherData(t *testing.T) {
	database := testkit.Database(t)
	if err := companies.Add(t.Context(), database.Write, model.Company{ID: "mine", Name: "Mine"}, testkit.Start); err != nil {
		t.Fatal(err)
	}
	if added, err := seed.Run(t.Context(), database, testkit.Files(t, database, t.TempDir()), testkit.Password, testkit.Start); added || !errors.Is(err, seed.ErrNotEmpty) {
		t.Errorf("added %v, %v", added, err)
	}
	if n := count(t, database, `SELECT count(*) FROM companies`); n != 1 {
		t.Errorf("%d companies, want 1", n)
	}
}

func TestNeedsAPassword(t *testing.T) {
	database := testkit.Database(t)
	if _, err := seed.Run(t.Context(), database, testkit.Files(t, database, t.TempDir()), "", testkit.Start); err == nil {
		t.Error("the owner was made with no password")
	}
}

// The race detector takes minutes for the whole of it, and makes a smaller one.
var bulk = seed.Large

func TestBulk(t *testing.T) {
	database := testkit.Database(t)
	if err := seed.Bulk(t.Context(), database, bulk, testkit.Start); err == nil {
		t.Error("the large sample was added to an empty database")
	}
	database = testkit.Sample(t)
	if err := seed.Bulk(t.Context(), database, bulk, testkit.Start); err != nil {
		t.Fatal(err)
	}
	if n := count(t, database, `SELECT count(*) FROM audits`); n != bulk.Audits {
		t.Errorf("%d audits, want %d", n, bulk.Audits)
	}
	if n := count(t, database, `SELECT count(*) FROM sites WHERE department_id IS NOT NULL`); n != bulk.Sites {
		t.Errorf("%d sites with a department, want %d", n, bulk.Sites)
	}
	if n := count(t, database, `SELECT count(*) FROM checklists WHERE questions = 100`); n != bulk.OldChecklists+1 {
		t.Errorf("%d checklists of 100 questions, want %d", n, bulk.OldChecklists+1)
	}
	if n := count(t, database, `SELECT count(*) FROM checklists WHERE archived_at IS NULL`); n != 4 {
		t.Errorf("%d checklists in use, want 4", n)
	}
	if n := count(t, database, `SELECT count(*) FROM files WHERE kind = 'photo' AND stored_at IS NOT NULL`); n != 10*bulk.Audits {
		t.Errorf("%d photos, want %d", n, 10*bulk.Audits)
	}
	if n := count(t, database, `SELECT count(*) FROM audits WHERE json_array_length(snapshot, '$.files') <> 10`); n != 0 {
		t.Errorf("%d audits do not have their 10 photos in the snapshot", n)
	}
	if n := count(t, database, `SELECT max(n) FROM (SELECT count(*) AS n FROM answers GROUP BY audit_id)`); n != 100 {
		t.Errorf("the longest audit has %d answers, want 100", n)
	}
	if n := count(t, database, `SELECT count(*) FROM audits WHERE snapshot ->> '$.checklistName' <> '' AND snapshot ->> '$.site.name' <> '' AND snapshot ->> '$.auditor.name' <> ''`); n != bulk.Audits-bulk.Audits/40 {
		t.Errorf("%d audits have a snapshot, want all but the %d that were sent back", n, bulk.Audits/40)
	}
	if n := count(t, database, `SELECT count(*) FROM audits a WHERE (passed, failed, not_applicable) <> (SELECT sum(passed), sum(failed), sum(not_applicable) FROM answer_results WHERE audit_id = a.id)`); n != 0 {
		t.Errorf("%d audits do not add up from their answers", n)
	}
	for status, want := range map[model.AuditStatus]int{model.AuditStatusWaiting: bulk.Audits / 10, model.AuditStatusSentBack: bulk.Audits / 40} {
		if n := count(t, database, `SELECT count(*) FROM audits a JOIN audit_approvals p ON p.audit_id = a.id AND p.round = a.rounds AND p.approver_id <> a.auditor_id WHERE a.status = '`+string(status)+`'`); n != want {
			t.Errorf("%d audits are %s, want %d", n, status, want)
		}
	}
	if n := count(t, database, `SELECT count(*) FROM actions WHERE given_at IS NOT NULL AND question <> '' AND source_answer <> ''`); n != 10*bulk.Audits {
		t.Errorf("%d actions, want %d", n, 10*bulk.Audits)
	}
	if n := count(t, database, `SELECT count(*) FROM actions a WHERE rev <> (SELECT max(rev) FROM action_events e WHERE e.action_id = a.id)
		OR status <> (SELECT status FROM action_events e WHERE e.action_id = a.id AND e.rev = a.rev)`); n != 0 {
		t.Errorf("%d actions do not match the end of their history", n)
	}
	if n := count(t, database, `SELECT count(*) FROM schedules`); n != bulk.Schedules {
		t.Errorf("%d schedules, want %d", n, bulk.Schedules)
	}
	if n := count(t, database, `SELECT min(n) FROM (SELECT count(*) AS n FROM occurrences WHERE day BETWEEN '2026-01-18' AND '2027-03-07' GROUP BY schedule_id, site_id)`); n < 59 {
		t.Errorf("a site has %d planned audits in 59 weeks, want one a week", n)
	}
	if n := count(t, database, `SELECT count(*) FROM messages m WHERE EXISTS (SELECT 1 FROM message_targets WHERE message_id = m.id) AND EXISTS (SELECT 1 FROM message_reads WHERE message_id = m.id)`); n != bulk.Schedules {
		t.Errorf("%d messages, want %d", n, bulk.Schedules)
	}
	var ownerID string
	if err := database.Read.QueryRowContext(t.Context(), `SELECT id FROM users WHERE email = ?`, seed.OwnerEmail).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	own, err := schedule.Mine(t.Context(), database.Read, testkit.Who(t, database, ownerID), testkit.Start)
	if err != nil || len(own) < 200 || len(own) > 260 {
		t.Errorf("the owner has %d planned audits on the phone (%v), want about 200", len(own), err)
	}
	if err := seed.Bulk(t.Context(), database, bulk, testkit.Start); err == nil {
		t.Error("the large sample was added twice")
	}
}
