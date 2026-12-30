package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"audit/internal/model"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

func (a *app) listOf(cookie string) (rows []model.ChecklistRow) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/setup/checklists", nil, &rows)
	return rows
}

// listed returns the row of a checklist in the list.
func (a *app) listed(cookie, id string) model.ChecklistRow {
	a.t.Helper()
	for _, row := range a.listOf(cookie) {
		if row.ID == id {
			return row
		}
	}
	a.t.Fatalf("%s is not in the list", id)
	return model.ChecklistRow{}
}

func (a *app) checklistOf(versionID string) (id string) {
	a.t.Helper()
	if err := a.db.Read.QueryRowContext(a.t.Context(), `SELECT checklist_id FROM checklist_versions WHERE id = ?`, versionID).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

func TestListOfChecklists(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	id, path := a.newChecklist(cookie, "Doors")
	want := a.listed(cookie, id)
	if want.Name != "Doors" || want.Published || want.Changed || want.Archived || want.Questions != 0 || want.Sites != 0 || want.ChangedBy != "Amara Osei" || want.ChangedAt == "" {
		t.Errorf("a new one is %+v", want)
	}
	off := question("off", "Not asked any more")
	off.Active = false
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("one", "One"), off, question("two", "Two"))}, &model.SavedDraft{})
	if row := a.listed(cookie, id); row.Questions != 2 || !row.Changed || row.Published {
		t.Errorf("with a draft it is %+v", row)
	}
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 1}, &model.Published{})
	if row := a.listed(cookie, id); row.Questions != 2 || row.Changed || !row.Published {
		t.Errorf("published it is %+v", row)
	}

	// Two audits at one site are one site.
	first, second := a.started(cookie), a.started(cookie)
	if first.details.SiteID != second.details.SiteID {
		t.Fatal("two sites")
	}
	used := a.listed(cookie, a.checklistOf(first.details.ChecklistVersionID))
	if used.Sites != 1 || used.Questions != 18 || used.ChangedBy != "" {
		t.Errorf("a used one is %+v", used)
	}
}

func TestNameOfAChecklist(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	done, open := a.started(cookie), a.started(cookie)
	a.send(cookie, "PUT", "/api/audits/"+done.id+"/finish", done.finish, nil)
	id := a.checklistOf(done.details.ChecklistVersionID)
	path := "/api/setup/checklists/" + id + "/name"
	for name, message := range map[string]string{" ": "Give the checklist a name.", strings.Repeat("é", 201): "Use up to 200 characters.", "FIRE  safety": "Another checklist has this name. Use a different one."} {
		if e := refused(t, a.send(cookie, "PUT", path, model.ChecklistName{Name: name}, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["name"] != message {
			t.Errorf("%q is refused with %+v", name, e)
		}
	}
	// Its own name in other letters is not taken. Sent twice it is the same.
	for _, name := range []string{"OPENING checks", "Morning  round", "Morning round"} {
		var out model.ChecklistName
		a.send(cookie, "PUT", path, model.ChecklistName{Name: name}, &out)
		if want := strings.Join(strings.Fields(name), " "); out.Name != want || a.listed(cookie, id).Name != want {
			t.Errorf("%q became %q", name, out.Name)
		}
	}
	if onPhones := a.onPhones(cookie, id); onPhones == nil || onPhones.Name != "Morning round" || onPhones.VersionID != done.details.ChecklistVersionID {
		t.Errorf("the phones have %+v", onPhones)
	}
	var list model.AuditList
	if a.send(cookie, "GET", "/api/audits?search=morning", nil, &list); list.All != 2 || list.Audits[0].ChecklistName != "Morning round" {
		t.Errorf("searching finds %+v", list)
	}
	for id, want := range map[string]string{done.id: "Opening checks", open.id: "Morning round"} {
		var report model.AuditReport
		if a.send(cookie, "GET", "/api/audits/"+id, nil, &report); report.ChecklistName != want {
			t.Errorf("the report is of %q, want %q", report.ChecklistName, want)
		}
	}
}

func TestOneNameAtTheSameTime(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	var wait sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	for range 6 {
		wait.Go(func() {
			r := a.do(call{method: "PUT", path: "/api/setup/checklists/" + testkit.NewID(), cookie: cookie, body: `{"name":"Doors"}`})
			mu.Lock()
			defer mu.Unlock()
			statuses[r.StatusCode]++
		})
	}
	wait.Wait()
	if n := a.count(`SELECT count(*) FROM checklists WHERE name = 'Doors'`); n != 1 || statuses[http.StatusOK] != 1 || statuses[http.StatusUnprocessableEntity] != 5 {
		t.Errorf("%d checklists, answers %v", n, statuses)
	}
	// The same one, sent again before the answer came.
	path := "/api/setup/checklists/" + testkit.NewID()
	for range 6 {
		wait.Go(func() {
			if r := a.do(call{method: "PUT", path: path, cookie: cookie, body: `{"name":"Windows"}`}); r.StatusCode != http.StatusOK {
				t.Errorf("sending it again is %d", r.StatusCode)
			}
		})
	}
	wait.Wait()
	if n := a.count(`SELECT count(*) FROM checklists WHERE name = 'Windows'`); n != 1 {
		t.Errorf("%d checklists", n)
	}
}

func TestCopyOfAChecklist(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	testkit.Elsewhere(t, a.db)
	cookie := a.cookie()
	id, path := a.newChecklist(cookie, "Doors")
	first, second, words := question("a", "First"), question("b", "Second"), question("c", "In words")
	second.DefaultAnswer, second.Picture = "b-yes", "picture"
	second.Tags = []string{"HYG", "An old text", "an OLD text"}
	a.send(cookie, "PUT", "/api/setup/report-tags/"+testkit.NewID(), model.ReportTagDetails{ChecklistID: id, Code: "HYG", Description: "Hygiene"}, &model.SetUp{})
	second.ShowIf = &model.ShowIf{QuestionID: "a", Is: true, AnswerID: "a-no"}
	second.Action = model.Action{On: true, AnswerIDs: []string{"b-no"}, DefaultText: "Repair it"}
	words.Type, words.Answers, words.DefaultAnswer = model.QuestionTypeText, nil, "a"
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(first, second, words)}, &model.SavedDraft{})
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 1}, nil)
	delivery := model.Delivery{Subject: "Of the doors", To: []string{"tom@northside.example"}, Cc: []string{}, Bcc: []string{}, AttachPDF: true}
	a.send(cookie, "PUT", "/api/checklists/"+id+"/delivery", delivery, &model.Delivery{})
	a.send(cookie, "PUT", "/api/checklists/"+id+"/design", model.ReportDesign{Title: "About the doors", PhotoSize: model.PhotoSizeLarge}, &model.ChecklistDesign{})
	// What the builder shows is copied, also when it is not published.
	third := question("d", "Not published yet")
	third.ShowIf = &model.ShowIf{QuestionID: "gone", AnswerID: "gone too"}
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(first, second, words, third), Rev: 1}, &model.SavedDraft{})
	var original model.Draft
	a.send(cookie, "GET", path, nil, &original)

	copyID := testkit.NewID()
	copyPath := "/api/setup/checklists/" + copyID
	var made, again model.Draft
	a.send(cookie, "PUT", copyPath, model.NewChecklist{CopyOf: id}, &made)
	a.send(cookie, "PUT", copyPath, model.NewChecklist{CopyOf: id}, &again)
	if made.Name != "Copy of Doors" || made.Rev != 1 || made.Published != nil || made.ChangedBy != "Amara Osei" || !reflect.DeepEqual(made, again) {
		t.Errorf("the copy is %+v\nand again %+v", made, again)
	}
	if n := a.count(`SELECT count(*) FROM checklists WHERE name LIKE 'Copy of%'`); n != 1 {
		t.Errorf("%d copies", n)
	}
	old := idsIn(t, original.Content)
	for id := range idsIn(t, made.Content) {
		if old[id] {
			t.Errorf("the copy has the id %s of the original", id)
		}
	}
	questions := made.Content.Sections[0].Groups[0].Questions
	a1, b1, c1, d1 := questions[0], questions[1], questions[2], questions[3]
	if *b1.ShowIf != (model.ShowIf{QuestionID: a1.ID, Is: true, AnswerID: a1.Answers[1].ID}) || b1.Action.AnswerIDs[0] != b1.Answers[1].ID || b1.DefaultAnswer != b1.Answers[0].ID || b1.Picture != "picture" || b1.Action.DefaultText != "Repair it" {
		t.Errorf("the second question is %+v", b1)
	}
	if c1.DefaultAnswer != "a" || d1.ShowIf.QuestionID == "" || d1.ShowIf.QuestionID == "gone" {
		t.Errorf("the others are %+v and %+v", c1, d1)
	}
	if row := a.listed(cookie, copyID); row.Questions != 4 || row.Published || row.Sites != 0 {
		t.Errorf("in the list it is %+v", row)
	}
	if n := a.count(`SELECT count(*) FROM report_settings a JOIN report_settings b ON a."to" = b."to" AND a.subject = b.subject AND a.attach_pdf = b.attach_pdf WHERE a.checklist_id = ? AND b.checklist_id = ?`, id, copyID); n != 1 {
		t.Error("the copy has not the delivery settings")
	}
	if n := a.count(`SELECT count(DISTINCT design) FROM report_designs WHERE checklist_id IN (?, ?) GROUP BY company_id HAVING count(*) = 2`, id, copyID); n != 1 {
		t.Error("the copy has not the report design")
	}

	const tags = `SELECT group_concat(code || '=' || description, ', ' ORDER BY code) FROM report_tags WHERE checklist_id = ?`
	if got := a.text(tags, copyID); got != "An old text=An old text, HYG=Hygiene" {
		t.Errorf("the copy has the tags %s", got)
	}
	if got := a.text(tags, id); got != "HYG=Hygiene" {
		t.Errorf("the original has the tags %s", got)
	}

	// The next one, one of an archived checklist, and one with a name of its own.
	for _, want := range []string{"Copy of Doors (2)", "Copy of Doors (3)"} {
		if a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{CopyOf: id}, &made); made.Name != want {
			t.Errorf("the next copy is %q, want %q", made.Name, want)
		}
		a.send(cookie, "PUT", path+"/archived", model.ArchiveChecklist{Archived: true}, &model.ChecklistRow{})
	}
	e := refused(t, a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{Name: "fire safety", CopyOf: id}, nil), http.StatusUnprocessableEntity, "invalid_fields")
	if e.Fields["name"] == "" {
		t.Errorf("a name that is taken is refused with %+v", e)
	}
	refused(t, a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{CopyOf: "other-list"}, nil), http.StatusNotFound, "not_found")

	// A name at the longest gets a number that fits.
	long, _ := a.newChecklist(cookie, strings.Repeat("é", 200))
	for _, end := range []string{"é", "é (2)"} {
		if a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{CopyOf: long}, &made); len([]rune(made.Name)) != 200 || !strings.HasSuffix(made.Name, end) {
			t.Errorf("the copy of a long name is %q", made.Name)
		}
	}
}

// idsIn returns every id in a checklist, and every id that something in it points to.
func idsIn(t *testing.T, content model.Content) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	for _, section := range content.Sections {
		ids[section.ID] = true
		for _, group := range section.Groups {
			ids[group.ID] = true
			for _, q := range group.Questions {
				ids[q.ID] = true
				for _, answer := range q.Answers {
					ids[answer.ID] = true
				}
				for _, id := range q.Action.AnswerIDs {
					ids[id] = true
				}
				if q.ShowIf != nil {
					ids[q.ShowIf.QuestionID], ids[q.ShowIf.AnswerID] = true, true
				}
				if q.DefaultAnswer != "" && len(q.Answers) > 0 {
					ids[q.DefaultAnswer] = true
				}
			}
		}
	}
	return ids
}

func TestArchivedChecklist(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	open := a.started(cookie)
	id := a.checklistOf(open.details.ChecklistVersionID)
	path := "/api/setup/checklists/" + id
	var row model.ChecklistRow
	for range 2 {
		if a.send(cookie, "PUT", path+"/archived", model.ArchiveChecklist{Archived: true}, &row); !row.Archived || row.Name != "Opening checks" {
			t.Errorf("archived it is %+v", row)
		}
	}
	if a.onPhones(cookie, id) != nil || !a.listed(cookie, id).Archived {
		t.Error("an archived checklist is still on the phones, or not in the list")
	}
	for _, c := range []struct {
		method, path string
		in           any
	}{{"GET", path, nil}, {"PUT", path, model.NewChecklist{Name: "x"}}, {"PUT", path + "/draft", model.SaveDraft{Content: open.content}}, {"POST", path + "/publish", model.Publish{}}, {"PUT", path + "/name", model.ChecklistName{Name: "x"}}} {
		if e := refused(t, a.send(cookie, c.method, c.path, c.in, nil), http.StatusNotFound, "archived"); !strings.Contains(e.Message, "Bring it back") {
			t.Errorf("%s %s says %q", c.method, c.path, e.Message)
		}
	}

	// The audit under way carries on, and so does one that a phone starts with what it still has.
	late := open
	late.id = testkit.NewID()
	a.send(cookie, "PUT", "/api/audits/"+late.id, late.details, &model.AuditDetails{})
	for _, of := range []audit{open, late} {
		for question := range of.finish.Answers {
			a.send(cookie, "PUT", "/api/audits/"+of.id+"/answers/"+question, model.AnswerChange{Value: valueOf(of, question), Comment: "After it was archived", Rev: 2}, &model.AnswerChange{})
			of.finish.Answers[question] = 2
		}
		var report model.AuditReport
		if err := json.Unmarshal([]byte(body(t, a.send(cookie, "PUT", "/api/audits/"+of.id+"/finish", of.finish, nil))), &report); err != nil || report.Status != model.AuditStatusFinished || report.ChecklistName != "Opening checks" {
			t.Errorf("finished it is %+v, %v", report, err)
		}
		if a.send(cookie, "GET", "/api/audits/"+of.id, nil, &report); report.Answers[0].Comment != "After it was archived" {
			t.Errorf("opened it is %+v", report.Answers[0])
		}
	}

	// Somebody took the name. It comes back under another one.
	a.newChecklist(cookie, "opening CHECKS")
	for _, name := range []string{"", "Fire safety"} {
		e := refused(t, a.send(cookie, "PUT", path+"/archived", model.ArchiveChecklist{Name: name}, nil), http.StatusUnprocessableEntity, "invalid_fields")
		if e.Fields["name"] != "Another checklist has this name. Use a different one." {
			t.Errorf("bringing it back is refused with %+v", e)
		}
	}
	if a.send(cookie, "PUT", path+"/archived", model.ArchiveChecklist{Name: "Opening checks (old)"}, &row); row.Archived || row.Name != "Opening checks (old)" {
		t.Errorf("brought back it is %+v", row)
	}
	if onPhones := a.onPhones(cookie, id); onPhones == nil || onPhones.Name != "Opening checks (old)" {
		t.Errorf("the phones have %+v", onPhones)
	}
}

func valueOf(of audit, question string) string {
	for _, section := range of.content.Sections {
		for _, q := range section.Groups[0].Questions {
			if q.ID == question {
				return q.Answers[0].ID
			}
		}
	}
	return ""
}

func TestChecklistFromAStarter(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	var starters []model.Starter
	a.send(cookie, "GET", "/api/setup/starters", nil, &starters)
	if len(starters) != 5 || starters[0].Name != "Food safety" || starters[0].NewName != "Food safety (2)" || starters[3].NewName != "Cleaning" {
		t.Fatalf("%+v", starters)
	}
	path := "/api/setup/checklists/" + testkit.NewID()
	taken := model.NewChecklist{Name: "Food safety", Starter: "food"}
	if e := refused(t, a.send(cookie, "PUT", path, taken, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["name"] == "" {
		t.Errorf("%+v", e)
	}
	refused(t, a.send(cookie, "PUT", path, model.NewChecklist{Name: "Doors", Starter: "../food"}, nil), http.StatusNotFound, "not_found")
	refused(t, a.send(cookie, "PUT", path, model.NewChecklist{Name: "Doors", Starter: "food", CopyOf: a.listOf(cookie)[0].ID}, nil), http.StatusBadRequest, "bad_request")

	var first, second model.Draft
	a.send(cookie, "PUT", path, model.NewChecklist{Name: "Kitchen", Starter: "food"}, &first)
	a.send(cookie, "PUT", path, model.NewChecklist{Name: "Kitchen", Starter: "food"}, &second)
	if first.Rev != 1 || first.Published != nil || first.Name != "Kitchen" || !reflect.DeepEqual(first, second) || a.count(`SELECT count(*) FROM checklists WHERE name = 'Kitchen'`) != 1 {
		t.Errorf("made %+v and then %+v", first, second)
	}
	if row := a.listed(cookie, first.ID); row.Questions != starters[0].Questions {
		t.Errorf("%d questions, but the starter has %d", row.Questions, starters[0].Questions)
	}
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 1}, &model.Published{})
	if a.onPhones(cookie, first.ID) == nil {
		t.Error("no phone has it")
	}
	// Two from one starter share nothing.
	var other model.Draft
	a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{Name: "Bar", Starter: "food"}, &other)
	mine := idsIn(t, first.Content)
	for id := range idsIn(t, other.Content) {
		if mine[id] {
			t.Fatalf("%s is in both", id)
		}
	}
}

// look sends a file as the page does that shows what is in it.
func (a *app) look(cookie, name, answers string, data []byte) *http.Response {
	return a.do(call{
		method: "POST", path: "/api/setup/checklists/file?answers=" + answers, cookie: cookie, body: string(data),
		header: map[string]string{"X-Content-Sha256": hash(data), "X-File-Name": url.PathEscape(name)},
	})
}

func TestChecklistFromAFile(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	data := []byte("Section;Question;Type;Answers\nDoors;Is the door shut?;;\n;How warm is it?;Temperature;\n;Is the lamp on?;;\"Yes; No\"\nWindows;Is it clean?;Blue;\n;;;note\n")
	r := a.look(cookie, "Døor checks.csv", "", data)
	var preview model.FilePreview
	if err := json.NewDecoder(r.Body).Decode(&preview); err != nil || r.StatusCode != http.StatusOK {
		t.Fatal(r.StatusCode, err)
	}
	if preview.NewName != "Døor checks" || preview.Sections != 2 || preview.Questions != 4 || preview.Plain != 2 || preview.LeftOut != 1 || preview.ToCheck != 1 {
		t.Errorf("%+v", preview)
	}
	if n := a.count(`SELECT count(*) FROM checklists WHERE name = 'Døor checks'`); n != 0 {
		t.Error("looking made a checklist")
	}

	id := testkit.NewID()
	path := "/api/setup/checklists/" + id
	of := func(name string, data []byte, answers string) model.NewChecklist {
		return model.NewChecklist{Name: name, File: &model.ChecklistFile{Content: data, SHA256: hash(data), Answers: answers}}
	}
	refusedFor := func(field string, in model.NewChecklist) {
		t.Helper()
		if e := refused(t, a.send(cookie, "PUT", path, in, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields[field] == "" {
			t.Errorf("%+v", e)
		}
	}
	refusedFor("name", of("Fire safety", data, "yes"))
	refusedFor("name", of(" ", data, "yes"))
	refusedFor("answers", of("Doors", data, "buttons"))
	refusedFor("file", of("Doors", nil, "yes"))
	refusedFor("file", of("Doors", []byte("%PDF-1.7"), "yes"))
	refusedFor("file", of("Doors", make([]byte, sheets.MaxSize+1), "yes"))
	wrong := of("Doors", data, "yes")
	wrong.File.SHA256 = hash([]byte("x"))
	refused(t, a.send(cookie, "PUT", path, wrong, nil), http.StatusUnprocessableEntity, "mismatch")
	both := of("Doors", data, "yes")
	both.Starter = "food"
	refused(t, a.send(cookie, "PUT", path, both, nil), http.StatusBadRequest, "bad_request")
	refused(t, a.do(call{method: "POST", path: "/api/setup/checklists/file", cookie: cookie, body: string(data)}), http.StatusUnprocessableEntity, "mismatch")
	if e := refused(t, a.look(cookie, "x.xlsx", "", []byte("%PDF-1.7")), http.StatusUnprocessableEntity, "invalid_fields"); !strings.Contains(e.Fields["file"], "PDF") {
		t.Errorf("%+v", e)
	}
	if e := refused(t, a.look(cookie, "x.csv", "nothing", data), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["answers"] == "" {
		t.Errorf("%+v", e)
	}
	if n := a.count(`SELECT count(*) FROM checklists WHERE id = ?`, id); n != 0 {
		t.Fatal("a refused one was made")
	}

	var first, second model.Draft
	a.send(cookie, "PUT", path, of("Doors", data, "yes"), &first)
	a.send(cookie, "PUT", path, of("Doors", data, "yes"), &second)
	if first.Rev != 1 || first.Published != nil || first.Name != "Doors" || !reflect.DeepEqual(first, second) || a.count(`SELECT count(*) FROM checklists WHERE name = 'Doors'`) != 1 {
		t.Errorf("made %+v and then %+v", first, second)
	}
	if len(first.Content.Sections) != 2 || len(first.Content.Sections[0].Groups[0].Questions[0].Answers) != 2 {
		t.Errorf("%+v", first.Content)
	}
	if a.onPhones(cookie, id) != nil {
		t.Error("the phones have it before it is published")
	}
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 1}, &model.Published{})
	if a.onPhones(cookie, id) == nil {
		t.Error("no phone has it")
	}
}

func TestChecklistOutAndInAgain(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	_, path := a.newChecklist(cookie, "Doors / gates")
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("one", "=One"), question("two", "Two"))}, &model.SavedDraft{})
	var before model.Draft
	a.send(cookie, "GET", path, nil, &before)
	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		r := a.do(call{method: "GET", path: path + "/file?type=" + string(kind), cookie: cookie})
		if disposition := r.Header.Get("Content-Disposition"); r.StatusCode != http.StatusOK || !strings.Contains(disposition, "Doors") || !strings.Contains(disposition, "."+string(kind)) {
			t.Fatalf("%s: %d %v", kind, r.StatusCode, r.Header)
		}
		data := []byte(body(t, r))
		var after model.Draft
		a.send(cookie, "PUT", "/api/setup/checklists/"+testkit.NewID(), model.NewChecklist{Name: "Again " + string(kind), File: &model.ChecklistFile{Content: data, SHA256: hash(data)}}, &after)
		if len(after.Content.Sections) != 1 || after.Content.Sections[0].Groups[0].Questions[0].Text != "=One" || len(after.Content.Sections[0].Groups[0].Questions) != 2 {
			t.Errorf("%s: %+v", kind, after.Content)
		}
		r = a.do(call{method: "GET", path: "/api/setup/checklists/template?type=" + string(kind), cookie: cookie})
		if table, err := sheets.Read(t.Context(), []byte(body(t, r))); err != nil || table.Rows[0].Cell(0) != "No." {
			t.Errorf("%s: %+v, %v", kind, table, err)
		}
	}
	for _, path := range []string{path + "/file?type=pdf", "/api/setup/checklists/template", "/api/setup/checklists/" + testkit.NewID() + "/file?type=csv"} {
		refused(t, a.do(call{method: "GET", path: path, cookie: cookie}), http.StatusNotFound, "not_found")
	}
	a.send(cookie, "PUT", path+"/archived", model.ArchiveChecklist{Archived: true}, nil)
	if r := a.do(call{method: "GET", path: path + "/file?type=csv", cookie: cookie}); r.StatusCode != http.StatusOK {
		t.Errorf("an archived one is %d", r.StatusCode)
	}
}
