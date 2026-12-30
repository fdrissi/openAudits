package audits_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

func untold(int, int) error { return nil }

// export returns the rows of a file as our own import reads them, the first with the headings.
func (k *kit) export(who access.Person, f model.AuditFilter, what model.ExportWhat, kind sheets.Kind) [][]string {
	k.t.Helper()
	var out bytes.Buffer
	if err := k.audits.Export(k.t.Context(), who, f, what, kind, &out, untold); err != nil {
		k.t.Fatal(err)
	}
	table, err := sheets.Read(k.t.Context(), out.Bytes())
	if err != nil {
		k.t.Fatal(err)
	}
	var rows [][]string
	for _, row := range table.Rows {
		cells := slices.Clone(row.Cells)
		for len(cells) < len(table.Rows[0].Cells) {
			cells = append(cells, "")
		}
		rows = append(rows, cells)
	}
	return rows
}

func sameRows(t *testing.T, name string, got, want [][]string) {
	t.Helper()
	for i := range max(len(got), len(want)) {
		var a, b []string
		if i < len(got) {
			a = got[i]
		}
		if i < len(want) {
			b = want[i]
		}
		if !slices.Equal(a, b) {
			t.Errorf("%s, row %d:\n%q, want\n%q", name, i, a, b)
		}
	}
}

func TestExport(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	yes := []model.Answer{{ID: "y", Name: "=Yes", Score: new(100)}, {ID: "n", Name: "No", Score: new(0), CountsAsFailed: true}, {ID: "x", Name: "Danger", Score: new(0), FailsAudit: true}, {ID: "na", Name: "N/A"}}
	question := func(id string, kind model.QuestionType) model.Question {
		q := model.Question{ID: id, Text: "Q " + id, Type: kind, Active: true, Weight: 1}
		if kind == model.QuestionTypeButtons || kind == model.QuestionTypeList {
			q.Answers = yes
		}
		return q
	}
	one, two, off := question("one", model.QuestionTypeButtons), question("two", model.QuestionTypeList), question("off", model.QuestionTypeText)
	one.Tags, off.Active = []string{"F1", "H2"}, false
	hidden := question("hidden", model.QuestionTypeText)
	hidden.ShowIf = &model.ShowIf{QuestionID: "one", Is: true, AnswerID: "y"}
	warm := question("warm", model.QuestionTypeTemperature)
	warm.Unit, warm.Min = "°C", new(5.0)
	content := model.Content{Sections: []model.Section{
		{ID: "a", Name: "Yard", Groups: []model.Group{{ID: "a1", Questions: []model.Question{one, hidden, off}}, {ID: "a2", Name: "Back", Questions: []model.Question{two}}}},
		{ID: "b", Name: "Kitchen", Groups: []model.Group{{ID: "b1", Questions: []model.Question{
			warm, question("day", model.QuestionTypeDate), question("moment", model.QuestionTypeDatetime), question("text", model.QuestionTypeText), question("photo", model.QuestionTypePhoto),
			question("signature", model.QuestionTypeSignature), question("nothing", model.QuestionTypeButtons),
		}}}},
	}}
	if err := checklists.Add(t.Context(), k.db.Write, k.company, "+Yard", content, testkit.Start); err != nil {
		t.Fatal(err)
	}
	k.get(`SELECT current_version_id FROM checklists WHERE name = '+Yard'`, &k.version)
	department := testkit.NewID()
	k.exec(`INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES (?, ?, 'North', 'north', '', '')`, department, k.company)
	k.exec(`UPDATE sites SET department_id = ?, time_zone = 'Pacific/Auckland' WHERE id = ?`, department, k.site)

	id := k.start()
	image := testkit.NewID()
	k.file(image, photo(id, "two", 1))
	k.arrive(image)
	late := testkit.NewID()
	k.file(late, photo(id, "two", 1)) // its bytes are not here yet, so the report has it not either
	given := map[string]any{"one": "n", "hidden": "Nobody sees this", "two": "x", "warm": 4.5, "day": "2027-01-09", "moment": "2027-01-09T14:20", "text": "Late", "photo": image, "signature": "[[[1,2],[3,4]]]"}
	for name, value := range given {
		comment := ""
		if name == "one" {
			comment = " -5 of them\nbroken "
		}
		k.answer(id, name, value, comment, 1)
	}
	if _, err := k.audits.SaveAction(t.Context(), k.me(), testkit.NewID(), k.action(id, "two")); err != nil {
		t.Fatal(err)
	}
	open := [][]string{
		{"Date", "Checklist", "Site", "Department", "Auditor", "Person in charge", "Status", "Result", "Score", "Passed", "Failed", "Not applicable", "Not answered", "Critical failures", "Actions", "Finished"},
		{"2027-01-11", "+Yard", "Harbour Street", "North", "Amara Osei", "", "In progress", "Critical failure", "0%", "0", "3", "0", "1", "1", "1", ""},
	}
	sameRows(t, "in progress", k.export(k.me(), model.AuditFilter{}, model.ExportWhatSummary, sheets.CSV), open)

	k.exec(`DELETE FROM files WHERE id = ?`, late)
	f := finish(map[string]int{}, map[string]int{})
	for name := range given {
		f.Answers[name] = 1
	}
	var action string
	k.get(`SELECT id FROM actions WHERE audit_id = ?`, &action, id)
	f.Actions[action], f.Score, f.Result = 1, new(0), model.ResultFailed
	f.Files = map[string]model.FileState{image: {Rev: 1, SHA256: someHash}}
	f.FinishedAt = db.Time(time.Date(2027, 1, 11, 11, 30, 0, 0, time.UTC)) // half past midnight at the site
	if _, err := k.audits.Finish(t.Context(), k.me(), id, f); err != nil {
		t.Fatal(err)
	}
	if _, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{Rev: 0, AuditorID: k.by, InChargeID: k.named("Priya"), Date: "2027-01-11"}); err != nil {
		t.Fatal(err)
	}

	finished := slices.Clone(open[1])
	finished[5], finished[6], finished[15] = "Priya Nair", "Finished", "2027-01-12"
	row := func(section, question, tags, answer, unit, score, failed, comment, photos string) []string {
		return []string{"2027-01-11", "+Yard", "Harbour Street", "Amara Osei", "Finished", section, question, tags, answer, unit, score, failed, comment, photos}
	}
	every := [][]string{
		{"Date", "Checklist", "Site", "Auditor", "Status", "Section", "Question", "Tags", "Answer", "Unit", "Score", "Failed", "Comment", "Photos"},
		row("Yard", "Q one", "F1, H2", "No", "", "0%", "Yes", "-5 of them\nbroken", "0"),
		row("Yard", "Q two", "", "Danger", "", "0%", "Critical", "", "1"),
		row("Kitchen", "Q warm", "", "4.5", "°C", "0%", "Yes", "", "0"),
		row("Kitchen", "Q day", "", "2027-01-09", "", "", "", "", "0"),
		row("Kitchen", "Q moment", "", "2027-01-09 14:20", "", "", "", "", "0"),
		row("Kitchen", "Q text", "", "Late", "", "", "", "", "0"),
		row("Kitchen", "Q photo", "", "Photo", "", "", "", "", "0"),
		row("Kitchen", "Q signature", "", "Signed", "", "", "", "", "0"),
		row("Kitchen", "Q nothing", "", "Not answered", "", "", "", "", "0"),
	}
	sameRows(t, "summary", k.export(k.me(), model.AuditFilter{}, model.ExportWhatSummary, sheets.CSV), [][]string{open[0], finished})
	sameRows(t, "answers", k.export(k.me(), model.AuditFilter{}, model.ExportWhatAnswers, sheets.CSV), every)
	excel := k.export(k.me(), model.AuditFilter{}, model.ExportWhatAnswers, sheets.Excel)
	if got := []string{excel[1][8], excel[3][8], excel[3][9], excel[4][8], excel[1][10]}; got[0] != "No" || got[1] != "4.5" || got[2] != "°C" || !strings.Contains(got[3], "2027") || excel[1][12] != "-5 of them\nbroken" {
		t.Errorf("Excel: %q", got)
	}
	// The 11 with the hidden one: whether it is asked is known only from the answers.
	if size, err := k.audits.ExportSize(t.Context(), k.me(), model.AuditFilter{}); err != nil || size != (model.ExportSize{Audits: 1, Answers: 10}) {
		t.Errorf("%+v, %v", size, err)
	}
}

// named is the id of somebody by their first name.
func (k *kit) named(first string) string {
	k.t.Helper()
	var id string
	k.get(`SELECT id FROM users WHERE first_name = ?`, &id, first)
	return id
}

// An export has the rows of the list with the same filter, in the same order, and nothing that the person may not see.
func TestExportIsTheList(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	_, _, sites, lists, people := many(k)
	k.exec(`DELETE FROM user_places WHERE user_id = ?`, people[2])
	k.exec(`INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, people[2], lists[1])
	for _, who := range []string{people[0], people[2]} {
		person := testkit.Who(t, k.db, who)
		for _, f := range []model.AuditFilter{{}, {SiteID: sites[1], Status: model.AuditStatusFinished}, {Result: model.AuditResultFailed, Days: 7}, {Archived: true}, {Search: "nothing like it"}} {
			var want [][]string
			for after := ""; ; {
				page, err := k.audits.List(t.Context(), person, f, after)
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range page.Audits {
					want = append(want, []string{a.Date, a.ChecklistName, a.SiteName, a.AuditorName})
				}
				if after = page.Next; after == "" {
					break
				}
			}
			var got [][]string
			for _, row := range k.export(person, f, model.ExportWhatSummary, sheets.CSV)[1:] {
				got = append(got, []string{row[0], row[1], row[2], row[4]})
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%+v: %d rows, the list has %d", f, len(got), len(want))
			}
			if size, err := k.audits.ExportSize(t.Context(), person, f); err != nil || size.Audits != len(want) {
				t.Errorf("%+v: %+v, %v", f, size, err)
			}
		}
	}
}

type writer func([]byte) error

func (w writer) Write(b []byte) (int, error) { return len(b), w(b) }

// exported is how many audits the large export has. There are fewer with the race detector.
var exported = 2000

// 2,000 audits of 100 questions, with little in memory, nothing held in the database, and a list that is as quick as
// before while it runs.
func TestExportOfMany(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	k := newKit(t)
	questions := make([]model.Question, 100)
	for i := range questions {
		questions[i] = model.Question{ID: fmt.Sprintf("q%d", i), Text: fmt.Sprintf("Question %d about the state of the room", i+1), Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: answers("good", "bad", "na")}
	}
	content := model.Content{Sections: []model.Section{{ID: "s", Name: "Room", Groups: []model.Group{{ID: "g", Questions: questions}}}}}
	if err := checklists.Add(t.Context(), k.db.Write, k.company, "Hundred", content, testkit.Start); err != nil {
		t.Fatal(err)
	}
	k.get(`SELECT current_version_id FROM checklists WHERE name = 'Hundred'`, &k.version)
	first := k.start()
	k.exec(`UPDATE audits SET status = 'finished' WHERE id = ?`, first)
	k.exec(`WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, status, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		SELECT printf('01900000-0000-7000-8000-%012d', i), company_id, checklist_version_id, site_id, auditor_id, audit_date, status, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at FROM audits, n WHERE id = ?`, exported-1, first)
	k.exec(`WITH RECURSIVE q(i) AS (VALUES (0) UNION ALL SELECT i + 1 FROM q WHERE i < 99)
		INSERT INTO answers (audit_id, question_id, value, comment, rev, updated_at) SELECT a.id, 'q' || q.i, iif(q.i % 7 = 0, '"bad"', '"good"'), iif(q.i % 7 = 0, 'It was not as it should be, and somebody has to look at it soon.', ''), 1, '' FROM audits a, q WHERE a.checklist_version_id = ?`, k.version)
	if size, err := k.audits.ExportSize(t.Context(), k.me(), model.AuditFilter{}); err != nil || size.Answers != exported*100 {
		t.Fatalf("%+v, %v", size, err)
	}

	defer debug.SetMemoryLimit(debug.SetMemoryLimit(512 << 20))
	person := k.me()
	for _, kind := range []sheets.Kind{sheets.CSV, sheets.Excel} {
		var most uint64
		var slowest time.Duration
		size, told := 0, 0
		began := time.Now()
		err := k.audits.Export(t.Context(), person, model.AuditFilter{}, model.ExportWhatAnswers, kind, writer(func(b []byte) error { size += len(b); return nil }), func(done, total int) error {
			if total != exported || done <= told {
				t.Errorf("%d of %d after %d", done, total, told)
			}
			told = done
			if done%(exported/4) != 0 {
				return nil
			}
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			most = max(most, stats.HeapInuse+stats.StackInuse)
			asked := time.Now()
			if _, err := k.audits.List(t.Context(), person, model.AuditFilter{}, ""); err != nil {
				return err
			}
			k.exec(`UPDATE audits SET updated_at = 'now' WHERE id = ?`, first)
			slowest = max(slowest, time.Since(asked))
			return nil
		})
		if err != nil || told != exported || size < 1<<20 {
			t.Fatalf("%s: %d bytes, told of %d, %v", kind, size, told, err)
		}
		t.Logf("%s: %d answers in %v, %d MB, at most %d MB in use, a list and a change meanwhile took up to %v", kind, exported*100, time.Since(began).Round(time.Millisecond), size>>20, most>>20, slowest.Round(time.Millisecond))
		if most > 256<<20 {
			t.Errorf("%s took %d MB", kind, most>>20)
		}
	}

	gone := errors.New("gone")
	took := 0
	if err := k.audits.Export(t.Context(), person, model.AuditFilter{}, model.ExportWhatAnswers, sheets.CSV, writer(func(b []byte) error { took += len(b); return gone }), untold); !errors.Is(err, gone) || took > 1<<21 {
		t.Errorf("broken off: %v after %d bytes", err, took)
	}
	if err := k.audits.Export(t.Context(), person, model.AuditFilter{}, model.ExportWhatAnswers, sheets.Excel, io.Discard, func(int, int) error { return gone }); !errors.Is(err, gone) {
		t.Errorf("stopped: %v", err)
	}
	if left, err := os.ReadDir(os.TempDir()); err != nil || len(left) != 0 {
		t.Errorf("%d temporary files are left, %v", len(left), err)
	}
}
