package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"audit/internal/model"
	"audit/internal/testkit"
)

func question(id, text string) model.Question {
	return model.Question{ID: id, Text: text, Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1, Answers: []model.Answer{
		{ID: id + "-yes", Name: "Yes", Score: new(100), Colour: "#2E6B4F"}, {ID: id + "-no", Name: "No", Score: new(0), Colour: "#A8322A", CountsAsFailed: true},
	}}
}

func contentOf(questions ...model.Question) model.Content {
	return model.Content{Sections: []model.Section{{ID: "s", Name: "Doors", Groups: []model.Group{{ID: "g", Questions: questions}}}}}
}

// newChecklist starts one with only a name and returns its address.
func (a *app) newChecklist(cookie, name string) (id, path string) {
	a.t.Helper()
	id = testkit.NewID()
	path = "/api/setup/checklists/" + id
	a.send(cookie, "PUT", path, model.NewChecklist{Name: name}, &model.Draft{})
	return id, path
}

func (a *app) onPhones(cookie, id string) *model.Checklist {
	a.t.Helper()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	for _, list := range boot.Checklists {
		if list.ID == id {
			return &list
		}
	}
	return nil
}

func TestChecklistFromNameToPhone(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	id := testkit.NewID()
	path := "/api/setup/checklists/" + id
	e := refused(t, a.send(cookie, "PUT", path, model.NewChecklist{Name: " "}, nil), http.StatusUnprocessableEntity, "invalid_fields")
	if e.Fields["name"] == "" {
		t.Errorf("a checklist without a name is refused with %+v", e)
	}
	// Sent twice, and the second time with another name.
	var draft model.Draft
	a.send(cookie, "PUT", path, model.NewChecklist{Name: " Night  round "}, &draft)
	a.send(cookie, "PUT", path, model.NewChecklist{Name: "Other"}, &draft)
	if draft.Name != "Night round" || draft.Rev != 0 || draft.Published != nil || draft.Content.Sections == nil || len(draft.Content.Sections) != 0 {
		t.Errorf("a new checklist is %+v", draft)
	}
	if a.onPhones(cookie, id) != nil {
		t.Error("the phones have a checklist that was never published")
	}
	e = refused(t, a.send(cookie, "POST", path+"/publish", model.Publish{}, nil), http.StatusUnprocessableEntity, "not_ready")
	if len(e.Faults) != 1 || e.Faults[0].Field != "questions" {
		t.Errorf("faults %+v", e.Faults)
	}

	// An unfinished draft is kept, and says where it is not finished when it is published.
	var saved model.SavedDraft
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("q", ""))}, &saved)
	e = refused(t, a.send(cookie, "POST", path+"/publish", model.Publish{Rev: saved.Rev}, nil), http.StatusUnprocessableEntity, "not_ready")
	if want := []model.Fault{{SectionID: "s", QuestionID: "q", Field: "text", Message: "Write the question."}}; !reflect.DeepEqual(e.Faults, want) {
		t.Errorf("faults %+v", e.Faults)
	}
	if a.onPhones(cookie, id) != nil {
		t.Error("the phones have a checklist that could not be published")
	}

	content := contentOf(question("q", "Door locked"))
	content.Sections[0].Groups[0].Questions[0].Answers[1].FailsAudit = true
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: content, Rev: 1}, &saved)
	var published model.Published
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 2}, &published)
	if saved.Rev != 2 || !published.New || published.Number != 1 || published.Rev != 2 {
		t.Errorf("saved %+v, published %+v", saved, published)
	}
	onPhones := a.onPhones(cookie, id)
	if onPhones == nil {
		t.Fatal("the phones do not have the checklist")
	}
	var there model.Content
	if err := json.Unmarshal(onPhones.Content, &there); err != nil || !there.Sections[0].Groups[0].Questions[0].Critical {
		t.Errorf("the server did not work out that the question is critical: %v", err)
	}
	var rows []model.ChecklistRow
	a.send(cookie, "GET", "/api/setup/checklists", nil, &rows)
	if len(rows) != 4 || rows[2].Name != "Night round" || !rows[2].Published || rows[2].Changed {
		t.Errorf("the list is %+v", rows)
	}
}

func TestDraftSavedFromTwoPages(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	_, path := a.newChecklist(cookie, "Doors")
	one, two := contentOf(question("q", "One")), contentOf(question("q", "Two"))
	var saved model.SavedDraft
	// The answer got lost, so the page sends the same again.
	for range 2 {
		a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: one}, &saved)
		if saved.Rev != 1 {
			t.Errorf("rev %d, want 1", saved.Rev)
		}
	}
	refused(t, a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: two}, nil), http.StatusConflict, "changed")
	refused(t, a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 0}, nil), http.StatusConflict, "changed")
	var draft model.Draft
	a.send(cookie, "GET", path, nil, &draft)
	if draft.Rev != 1 || draft.Content.Sections[0].Groups[0].Questions[0].Text != "One" || draft.ChangedBy != "Amara Osei" || draft.ChangedAt == "" {
		t.Errorf("the draft is %+v", draft)
	}
	// "Keep mine" saves on top of the other one.
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: two, Rev: draft.Rev}, &saved)
	if a.send(cookie, "GET", path, nil, &draft); saved.Rev != 2 || draft.Content.Sections[0].Groups[0].Questions[0].Text != "Two" {
		t.Errorf("rev %d, the draft is %+v", saved.Rev, draft)
	}
}

func TestEveryFieldComesBack(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	_, path := a.newChecklist(cookie, "Doors")
	full := question("b", "Second")
	full.Colour, full.Help, full.Picture, full.DefaultAnswer, full.DefaultComment, full.Critical = "#2F5D8C", "Look twice", "p", "b-yes", "As before", true
	full.Answers[1].CommentRequired, full.Answers[1].PhotoRequired, full.Answers[1].FailsAudit = true, true, true
	full.Min, full.Max, full.Unit, full.PhotoRequired, full.Weight = new(1.5), new(8.0), "°C", true, 7
	full.ShowIf = &model.ShowIf{QuestionID: "a", Is: true, AnswerID: "a-no"}
	full.Action = model.Action{On: true, Required: true, AnswerIDs: []string{"b-no"}, DefaultFixer: "someone@outside.example", DefaultText: "Repair it"}
	full.Tags, full.Links, full.EmailOnFail = []string{"Safety"}, []string{"https://example.com"}, "manager"
	first := question("a", "First")
	first.Tags, first.Links, first.Action.AnswerIDs = []string{}, []string{}, []string{}
	want := contentOf(first, full)
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: want}, &model.SavedDraft{})
	var draft model.Draft
	a.send(cookie, "GET", path, nil, &draft)
	if !reflect.DeepEqual(draft.Content, want) {
		t.Errorf("got  %+v\nwant %+v", draft.Content, want)
	}
}

func TestPublishingAtTheSameTime(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	id, path := a.newChecklist(cookie, "Doors")
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("q", "Door locked"))}, &model.SavedDraft{})
	var wait sync.WaitGroup
	var mu sync.Mutex
	made := 0
	for range 8 {
		wait.Go(func() {
			var out model.Published
			r := a.do(call{method: "POST", path: path + "/publish", cookie: cookie, body: `{"rev":1}`})
			if err := json.NewDecoder(r.Body).Decode(&out); err != nil || r.StatusCode != http.StatusOK || out.Number != 1 {
				t.Errorf("status %d, %+v, %v", r.StatusCode, out, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if out.New {
				made++
			}
		})
	}
	wait.Wait()
	if n := a.count(`SELECT count(*) FROM checklist_versions WHERE checklist_id = ?`, id); n != 1 || made != 1 {
		t.Errorf("%d versions, %d answers say that they made one", n, made)
	}
	// Changed there and back again: nothing to publish.
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("q", "Door open")), Rev: 1}, &model.SavedDraft{})
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(question("q", "Door locked")), Rev: 2}, &model.SavedDraft{})
	var out model.Published
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: 3}, &out)
	if n := a.count(`SELECT count(*) FROM checklist_versions WHERE checklist_id = ?`, id); n != 1 || out.New || out.Number != 1 {
		t.Errorf("%d versions, %+v", n, out)
	}
}

// An audit keeps the questions it was started with, and a finished one its score and its report.
func TestPublishingLeavesAuditsAsTheyAre(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	done, open := a.started(cookie), a.started(cookie)
	finished := func(of audit) string {
		return body(t, a.send(cookie, "PUT", "/api/audits/"+of.id+"/finish", of.finish, nil))
	}
	before := finished(done)

	id := ""
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT checklist_id FROM checklist_versions WHERE id = ?`, open.details.ChecklistVersionID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := "/api/setup/checklists/" + id
	changed := open.content
	first := &changed.Sections[0].Groups[0].Questions[0]
	first.Text, first.Weight, first.Answers[0].Score = "Another question", 10, new(0)
	changed.Sections = changed.Sections[:1]
	var saved model.SavedDraft
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: changed}, &saved)
	var published model.Published
	a.send(cookie, "POST", path+"/publish", model.Publish{Rev: saved.Rev}, &published)
	if published.Number != 2 || a.onPhones(cookie, id).VersionID == open.details.ChecklistVersionID {
		t.Fatalf("published %+v", published)
	}

	if after := body(t, a.do(call{method: "GET", path: "/api/audits/" + done.id, cookie: cookie})); after != before {
		t.Errorf("the finished report changed\nfrom %s\nto   %s", before, after)
	}
	if again := finished(done); again != before {
		t.Error("finishing again gives another report")
	}
	var report model.AuditReport
	if err := json.Unmarshal([]byte(finished(open)), &report); err != nil || *report.Outcome.Score != 100 || report.Outcome.Passed != 12 {
		t.Errorf("the audit under way was finished with %+v, %v", report.Outcome, err)
	}
}

func TestWhatADraftCannotHold(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	other := testkit.Elsewhere(t, a.db)
	cookie := a.cookie()
	_, path := a.newChecklist(cookie, "Doors")
	many := func(n int) (out []model.Question) {
		for i := range n {
			out = append(out, model.Question{ID: fmt.Sprint(i), Type: model.QuestionTypeText})
		}
		return out
	}
	with := func(change func(*model.Question)) model.Content {
		q := question("q", "Door locked")
		change(&q)
		return contentOf(q)
	}
	for name, content := range map[string]model.Content{
		"twice the same id":         contentOf(question("q", "One"), question("q", "Two")),
		"no id":                     contentOf(question("", "One")),
		"a type there is not":       with(func(q *model.Question) { q.Type = "video" }),
		"a colour that is no one":   with(func(q *model.Question) { q.Colour = "red;background:url(x)" }),
		"1,001 questions":           contentOf(many(1001)...),
		"an answer with a taken id": with(func(q *model.Question) { q.Answers[1].ID = "g" }),
		"51 answers": with(func(q *model.Question) {
			for i := range 49 {
				q.Answers = append(q.Answers, model.Answer{ID: fmt.Sprint(i)})
			}
		}),
	} {
		if r := a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: content}, nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s is %d %s", name, r.StatusCode, body(t, r))
		}
	}
	refused(t, a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: with(func(q *model.Question) { q.Help = strings.Repeat("x", 2<<20) })}, nil), http.StatusRequestEntityTooLarge, "too_large")
	// 1,000 questions are fine, and so is more than one megabyte.
	large := many(1000)
	large[0].Help = strings.Repeat("x", 3<<19)
	var saved model.SavedDraft
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(large...)}, &saved)

	// What is not ours, or nobody's, does not get out in a version.
	theirs := question("q", "Door locked")
	theirs.Picture, theirs.EmailOnFail = other.File, other.Person
	theirs.Action = model.Action{On: true, AnswerIDs: []string{"q-no"}, DefaultFixer: "fixer@elsewhere.example"}
	a.send(cookie, "PUT", path+"/draft", model.SaveDraft{Content: contentOf(theirs), Rev: saved.Rev}, &saved)
	e := refused(t, a.send(cookie, "POST", path+"/publish", model.Publish{Rev: saved.Rev}, nil), http.StatusUnprocessableEntity, "not_ready")
	if len(e.Faults) != 3 || e.Faults[0].Field != "picture" || e.Faults[1].Field != "fixer" || e.Faults[2].Field != "email" {
		t.Errorf("faults %+v", e.Faults)
	}
}

func TestExamplePicture(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	other := testkit.Elsewhere(t, a.db)
	cookie := a.cookie()
	id, picture := testkit.NewID(), testkit.JPEG(t, 800, 600)
	path := "/api/setup/pictures/" + id
	for range 2 {
		if r := a.upload(cookie, "PUT", path, picture); r.StatusCode != http.StatusNoContent {
			t.Fatalf("the picture is refused: %s", body(t, r))
		}
	}
	if r := a.do(call{method: "GET", path: "/api/files/" + id + "/full", cookie: cookie}); r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("the picture is %d", r.StatusCode)
	}
	refused(t, a.upload(cookie, "PUT", path, testkit.JPEG(t, 400, 300)), http.StatusUnprocessableEntity, "mismatch")
	refused(t, a.do(call{method: "PUT", path: "/api/setup/pictures/" + testkit.NewID(), cookie: cookie, body: "x", header: map[string]string{"X-Content-Sha256": "y"}}), http.StatusUnprocessableEntity, "mismatch")
	refused(t, a.upload(cookie, "PUT", "/api/setup/pictures/"+testkit.NewID(), []byte("not a picture")), http.StatusUnprocessableEntity, "invalid_fields")
	refused(t, a.upload(cookie, "PUT", "/api/setup/pictures/"+other.File, picture), http.StatusNotFound, "not_found")

	// It can go out with a question.
	_, list := a.newChecklist(cookie, "Doors")
	q := question("q", "Door locked")
	q.Picture = id
	a.send(cookie, "PUT", list+"/draft", model.SaveDraft{Content: contentOf(q)}, &model.SavedDraft{})
	a.send(cookie, "POST", list+"/publish", model.Publish{Rev: 1}, &model.Published{})
	// It belongs to no audit, so nobody takes it away.
	if r := a.do(call{method: "DELETE", path: "/api/files/" + id, cookie: cookie}); r.StatusCode != http.StatusNotFound {
		t.Errorf("deleting the picture is %d", r.StatusCode)
	}
}
