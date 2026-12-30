package audits_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (k *approving) archive(archived bool, ids ...string) model.ArchivedAudits {
	k.t.Helper()
	got, err := k.audits.Archive(k.t.Context(), k.me(), model.ArchiveAudits{IDs: ids, Archived: archived})
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

func (k *approving) listed(f model.AuditFilter) int {
	k.t.Helper()
	list, err := k.audits.List(k.t.Context(), k.me(), f, "")
	if err != nil || list.All != len(list.Audits) {
		k.t.Fatal(list, err)
	}
	return list.All
}

func TestArchiveAndBringBack(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	var heard []string
	k.audits.OnArchive(func(_ context.Context, _ *sql.Tx, _, id string, status model.AuditStatus, archived bool) error {
		heard = append(heard, fmt.Sprint(status, " ", archived))
		return nil
	})
	k.rule(k.tom, "", false)
	waiting, open := k.waiting(k.joel), k.by(k.joel, k.joel)
	k.exec(`UPDATE approval_rules SET archived_at = 'x'`)
	done := k.by(k.joel, k.joel)
	k.finish(k.joel, done, round(0, map[string]int{"plain": 1}, nil))
	k.exec(`UPDATE approval_rules SET archived_at = NULL`)
	k.exec(`INSERT INTO approval_links (token_hash, audit_id, round, user_id, created_at, ends_at) VALUES (x'01', ?, 1, ?, 'x', 'x')`, waiting, k.tom)
	was := jsonOf(t, k.report(done))
	reminders := func() (n int) {
		k.get(`SELECT count(*) FROM jobs WHERE kind = ? AND done_at IS NULL`, &n, audits.RemindJob)
		return n
	}
	links := func() (n int) {
		k.get(`SELECT count(*) FROM approval_links`, &n)
		return n
	}
	if k.asked(waiting) != "Tom" || reminders() != 1 || links() != 1 {
		t.Fatalf("%q is asked, %d reminders, %d links", k.asked(waiting), reminders(), links())
	}

	missing := testkit.NewID()
	for range 2 {
		got := k.archive(true, waiting, done, open, missing, k.other.Audit)
		if !slices.Equal(got.Done, []string{waiting, done}) || len(got.LeftOut) != 3 {
			t.Fatalf("%+v", got)
		}
		if got.LeftOut[0].Name != "Rules, Harbour Street, 11 Jan 2027" || got.LeftOut[0].Reason != audits.Reason(audits.ErrOnPhone) {
			t.Errorf("%+v", got.LeftOut[0])
		}
		for _, one := range got.LeftOut[1:] {
			if one.Name != "" || one.Reason != audits.Reason(audits.ErrNotFound) {
				t.Errorf("%+v", one)
			}
		}
	}
	if want := []string{"waiting true", "finished true"}; !slices.Equal(heard, want) {
		t.Errorf("heard %v, want %v", heard, want)
	}
	if n, archived := k.listed(model.AuditFilter{}), k.listed(model.AuditFilter{Archived: true}); n != 1 || archived != 2 {
		t.Errorf("%d in the list and %d archived", n, archived)
	}
	if k.asked(waiting) != "" || reminders() != 0 || links() != 0 {
		t.Errorf("%q is still asked, %d reminders, %d links", k.asked(waiting), reminders(), links())
	}
	k.askAgain()
	if k.asked(waiting) != "" {
		t.Error("somebody is asked about an archived one")
	}
	if _, err := k.decide(k.tom, waiting, 1, yes); !errors.Is(err, audits.ErrArchived) {
		t.Errorf("deciding: %v", err)
	}
	if _, err := k.audits.Rebuild(t.Context(), k.me(), done); !errors.Is(err, audits.ErrArchived) {
		t.Errorf("rebuilding: %v", err)
	}
	if got := k.report(done); got.Archived == nil || got.Archived.ByName != "Amara Osei" {
		t.Errorf("its page says %+v", got.Archived)
	}
	mails := k.mails(waiting)

	k.now = k.now.Add(time.Hour)
	for range 2 {
		if got := k.archive(false, waiting, done); len(got.Done) != 2 || len(got.LeftOut) != 0 {
			t.Errorf("%+v", got)
		}
	}
	if k.listed(model.AuditFilter{}) != 3 || k.listed(model.AuditFilter{Archived: true}) != 0 {
		t.Error("they are not back")
	}
	if after := jsonOf(t, k.report(done)); after != was {
		t.Errorf("it came back as %s\nwant %s", after, was)
	}
	if k.asked(waiting) != "Tom" || reminders() != 1 || k.mails(waiting) == mails {
		t.Errorf("%q is asked, %d reminders, emails %s", k.asked(waiting), reminders(), k.mails(waiting))
	}
	if r, err := k.decide(k.tom, waiting, 1, yes); err != nil || r.Status != model.AuditStatusFinished {
		t.Errorf("%s, %v", r.Status, err)
	}
}

func TestWhoMayArchive(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	id := k.by(k.joel, k.joel)
	k.finish(k.joel, id, round(0, map[string]int{"plain": 1}, nil))
	in := model.ArchiveAudits{IDs: []string{id}, Archived: true}
	k.exec(`UPDATE users SET keeps_audits = 1 WHERE id = ?`, k.tom)
	if got, err := k.audits.Archive(t.Context(), k.who(k.tom), in); !errors.Is(err, access.ErrNotAllowed) || len(got.Done) > 0 {
		t.Errorf("somebody who keeps audits: %+v, %v", got, err)
	}
	k.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE code <> 'HS' AND company_id = ? LIMIT 1`, k.priya, k.company)
	if got, err := k.audits.Archive(t.Context(), k.who(k.priya), in); err != nil || len(got.Done) > 0 || got.LeftOut[0].Name != "" {
		t.Errorf("somebody of another site: %+v, %v", got, err)
	}
	if k.listed(model.AuditFilter{}) != 1 {
		t.Error("it went to the archive")
	}
}

// everywhere finds the tables that have a word in one of their columns.
func (k *kit) everywhere(word string) string {
	k.t.Helper()
	rows, err := k.db.Read.QueryContext(k.t.Context(), `SELECT m.name, p.name FROM sqlite_schema m JOIN pragma_table_info(m.name) p WHERE m.type = 'table' ORDER BY 1`)
	if err != nil {
		k.t.Fatal(err)
	}
	defer rows.Close()
	columns := map[string][]string{}
	var tables, found []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			k.t.Fatal(err)
		}
		if columns[table] == nil {
			tables = append(tables, table)
		}
		columns[table] = append(columns[table], `instr(coalesce("`+column+`", ''), ?1)`)
	}
	for _, table := range tables {
		var n int
		k.get(`SELECT count(*) FROM "`+table+`" WHERE `+strings.Join(columns[table], " OR "), &n, word)
		if n > 0 {
			found = append(found, table)
		}
	}
	return strings.Join(found, " ")
}

func TestDeleteForGood(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	var heard int
	k.audits.OnDelete(func(context.Context, *sql.Tx, string, string) error { heard++; return nil })
	k.rule(k.tom, "", false)
	id, stays := k.by(k.joel, k.joel), k.finished()
	who := k.who(k.joel)
	first, second, action := testkit.NewID(), testkit.NewID(), testkit.NewID()
	k.fileOf(who, first, photo(id, "plain", 1))
	k.arrive(first)
	if _, err := k.audits.SaveAction(t.Context(), who, action, k.action(id, "plain")); err != nil {
		t.Fatal(err)
	}
	f := round(0, map[string]int{"plain": 1}, map[string]int{action: 1})
	f.Files = map[string]model.FileState{first: {Rev: 1, SHA256: someHash}}
	k.finish(k.joel, id, f)
	at := db.Time(k.now)
	// One that shows how the action was fixed.
	k.file(second, photo(k.start(), "plain", 1))
	k.exec(`UPDATE files SET audit_id = NULL, question_id = '', action_id = ? WHERE id = ?`, action, second)
	k.exec(`INSERT INTO sends (id, company_id, audit_id, created_by, subject, message, attach_pdf, highlights, combined, created_at) VALUES ('send', ?2, ?1, ?3, 'S', 'M', 1, 1, 1, ?4)`, id, k.company, k.joel, at)
	k.exec(`INSERT INTO send_recipients (send_id, kind, email, place) VALUES ('send', 'to', 'tom@northside.example', 0)`)
	k.exec(`INSERT INTO jobs (id, kind, key, payload, run_at, created_at) VALUES ('j', 'mail', 'mail:send', '{}', ?1, ?1)`, at)

	in := model.DeleteAudit{ChecklistName: " rules "}
	delete := func(who string, in model.DeleteAudit) error {
		return k.audits.DeleteForGood(t.Context(), k.who(who), id, in)
	}
	if err := delete(k.kit.by, in); !errors.Is(err, audits.ErrNotArchived) {
		t.Errorf("one that is not archived: %v", err)
	}
	k.archive(true, id)
	if err := delete(k.tom, in); !errors.Is(err, access.ErrNotAllowed) {
		t.Errorf("an admin: %v", err)
	}
	if f := fields(t, delete(k.kit.by, model.DeleteAudit{ChecklistName: "Rule"})); f.Fields["checklistName"] == "" {
		t.Errorf("%+v", f)
	}
	if got, err := k.audits.Deletion(t.Context(), k.me(), id); err != nil || got.Photos != 2 || got.SiteName != "Harbour Street" || got.ChecklistName != "Rules" {
		t.Errorf("%+v, %v", got, err)
	}
	before := k.everywhere(id)
	for _, table := range []string{"answers", "actions", "approval_mails", "audit_approvals", "files", "sends"} {
		if !strings.Contains(before, table) {
			t.Fatalf("the test has nothing in %s: %s", table, before)
		}
	}
	for range 2 {
		if err := delete(k.kit.by, in); err != nil {
			t.Fatal(err)
		}
	}
	if heard != 1 {
		t.Errorf("told %d times", heard)
	}
	// Its photos stay until the job has deleted what they are.
	if got := k.everywhere(id); got != "deleted_audits files jobs" {
		t.Errorf("it is still in %s", got)
	}
	if got := k.everywhere(action); got != "files" {
		t.Errorf("its action is still in %s", got)
	}
	var files, broken int
	k.get(`SELECT count(*) FROM files WHERE audit_id = ?1 AND (archived_at IS NULL OR kept = 1 OR name <> '')`, &files, id)
	k.get(`SELECT count(*) FROM pragma_foreign_key_check`, &broken)
	if files != 0 || broken != 0 {
		t.Errorf("%d files are not on their way out, %d rows refer to nothing", files, broken)
	}
	if k.listed(model.AuditFilter{}) != 2 || k.report(stays).ID != stays {
		t.Error("another one went with it")
	}

	// Its phone is told so. Nobody else learns that there was one.
	var gone *audits.DeletedError
	_, err := k.audits.Save(t.Context(), who, id, k.details(2))
	if !errors.As(err, &gone) || gone.ByName != "Amara Osei" || gone.At != db.Time(k.now) {
		t.Errorf("its audit: %v", err)
	}
	if _, err := k.audits.Finish(t.Context(), who, id, f); !errors.As(err, &gone) {
		t.Errorf("its finish: %v", err)
	}
	if err := k.audits.Delete(t.Context(), who, id); err != nil {
		t.Errorf("deleting it there: %v", err)
	}
	if _, err := k.audits.Save(t.Context(), k.who(k.tom), id, k.details(1)); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("somebody else: %v", err)
	}
	if _, err := k.audits.Report(t.Context(), k.me(), id); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("its page: %v", err)
	}
}

// What the history of an action says cannot be deleted in any other way.
func TestHistoryOfAnActionStays(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	id, action := k.by(k.joel, k.joel), testkit.NewID()
	if _, err := k.audits.SaveAction(t.Context(), k.who(k.joel), action, k.action(id, "plain")); err != nil {
		t.Fatal(err)
	}
	k.exec(`INSERT INTO action_events (id, action_id, company_id, rev, what, status, user_id, at) VALUES ('e', ?, ?, 9, 'comment', 'open', ?, 'x')`, action, k.company, k.joel)
	if _, err := k.db.Write.ExecContext(t.Context(), `DELETE FROM action_events`); err == nil {
		t.Error("it was deleted")
	}
}

func TestAway(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	archived, deleted, back, stays := k.finished(), k.finished(), k.finished(), k.finished()
	away := func(who access.Person) string {
		t.Helper()
		ids, err := audits.Away(t.Context(), k.db.Read, who, k.now)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, id := range ids {
			names = append(names, map[string]string{archived: "archived", deleted: "deleted", back: "back", stays: "stays"}[id])
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	k.archive(true, archived, deleted, back)
	k.archive(false, back)
	if err := k.audits.DeleteForGood(t.Context(), k.me(), deleted, model.DeleteAudit{ChecklistName: "Rules"}); err != nil {
		t.Fatal(err)
	}
	if got := away(k.me()); got != "archived deleted" {
		t.Errorf("away: %q", got)
	}
	if got := away(k.who(k.tom)); got != "" {
		t.Errorf("for somebody else: %q", got)
	}
	k.now = k.now.Add(31 * 24 * time.Hour)
	if got := away(k.me()); got != "archived deleted" {
		t.Errorf("a month later: %q", got)
	}
	k.now = k.now.Add(2 * 24 * time.Hour)
	if got := away(k.me()); got != "deleted" {
		t.Errorf("after that: %q", got)
	}
}
