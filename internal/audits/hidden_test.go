package audits_test

import (
	"slices"
	"testing"

	"audit/internal/checklists"
	"audit/internal/model"
	"audit/internal/testkit"
)

// withRules is a kit whose checklist asks more about a door that is open, and about nothing else than that.
func withRules(t *testing.T) *kit {
	t.Helper()
	k := newKit(t)
	open := &model.ShowIf{QuestionID: "door", Is: true, AnswerID: "bad"}
	critical := answers("good", "bad critical")
	critical[1].FailsAudit = true
	content := model.Content{Sections: []model.Section{
		{ID: "s", Name: "Room", Groups: []model.Group{{ID: "g", Questions: []model.Question{
			{ID: "door", Text: "Door closed", Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1, Answers: answers("good", "bad")},
			{ID: "off", Text: "Not asked", Type: model.QuestionTypeButtons, Weight: 1, Answers: answers("good")},
			{ID: "why", Text: "Lock works", Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1, Answers: critical, ShowIf: open,
				Action: model.Action{On: true, Required: true, AnswerIDs: []string{"bad critical"}}},
		}}}},
		{ID: "more", Name: "The lock", Groups: []model.Group{{ID: "h", Questions: []model.Question{
			{ID: "picture", Text: "Photo of the lock", Type: model.QuestionTypePhoto, Required: true, Active: true, Weight: 1, ShowIf: open},
		}}}},
	}}
	if err := checklists.Add(t.Context(), k.db.Write, k.company, "Doors", content, testkit.Start); err != nil {
		t.Fatal(err)
	}
	k.get(`SELECT current_version_id FROM checklists WHERE name = 'Doors'`, &k.version)
	return k
}

func TestWhatIsHiddenIsKeptAndShownNowhere(t *testing.T) {
	t.Parallel()
	k := withRules(t)
	id, action, picture := k.start(), testkit.NewID(), testkit.NewID()
	k.answer(id, "door", "bad", "", 1)
	k.answer(id, "why", "bad critical", "It is broken", 1)
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "why")); err != nil {
		t.Fatal(err)
	}
	k.file(picture, photo(id, "picture", 1))
	k.arrive(picture)

	report, err := k.audits.Report(t.Context(), k.me(), id)
	if err != nil || len(report.Answers) != 2 || len(report.Actions) != 1 || len(report.Files) != 1 {
		t.Fatalf("before: %d answers, %d actions, %d files, %v", len(report.Answers), len(report.Actions), len(report.Files), err)
	}
	k.answer(id, "door", "good", "", 2)
	report, err = k.audits.Report(t.Context(), k.me(), id)
	if err != nil || len(report.Answers) != 1 || len(report.Actions) != 0 || len(report.Files) != 0 {
		t.Fatalf("hidden: %d answers, %d actions, %d files, %v", len(report.Answers), len(report.Actions), len(report.Files), err)
	}

	// The phone still sends the state of everything, and says that the audit failed.
	f := finish(map[string]int{"door": 2, "why": 1}, map[string]int{action: 1})
	f.Files = map[string]model.FileState{picture: {Rev: 1, SHA256: photo(id, "picture", 1).SHA256}}
	f.Result, f.Score = model.ResultFailed, new(0)
	first, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil {
		t.Fatal(err)
	}
	if first.Outcome.Result != model.ResultPassed || *first.Outcome.Score != 100 || first.Outcome.Failed != 0 || len(first.Outcome.Critical) != 0 {
		t.Errorf("a hidden answer counted: %+v", first.Outcome)
	}
	if len(first.Outcome.Sections) != 1 || len(first.Answers) != 1 || len(first.Actions) != 0 || len(first.Files) != 0 {
		t.Errorf("the report shows what is hidden: %+v", first)
	}

	// Everything is still there, and nobody has to do the action.
	var archived string
	k.get(`SELECT coalesce(archived_at, '') FROM actions WHERE id = ?`, &archived, action)
	var answers, files int
	k.get(`SELECT count(*) FROM answers WHERE audit_id = ?`, &answers, id)
	k.get(`SELECT count(*) FROM files WHERE audit_id = ?`, &files, id)
	if archived == "" || answers != 2 || files != 1 {
		t.Errorf("archived %q, %d answers, %d files", archived, answers, files)
	}

	again, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil || len(again.Answers) != 1 || len(again.Actions) != 0 {
		t.Errorf("the second time: %+v, %v", again, err)
	}
}

func TestAShownQuestionIsAskedAgain(t *testing.T) {
	t.Parallel()
	k := withRules(t)
	id := k.start()
	k.answer(id, "door", "bad", "", 1)
	k.answer(id, "why", "bad critical", "", 1)
	k.answer(id, "door", "good", "", 2)
	k.answer(id, "door", "bad", "", 3)
	// A phone that thinks nothing is missing.
	_, err := k.audits.Finish(t.Context(), k.me(), id, finish(map[string]int{"door": 3, "why": 1}, nil))
	refused := fields(t, err)
	missing := []string{}
	for question := range refused.Fields {
		missing = append(missing, question)
	}
	slices.Sort(missing)
	if !slices.Equal(missing, []string{"picture", "why"}) || refused.Fields["picture"] != "Question 3, Photo of the lock, needs a photo." {
		t.Errorf("got %v", refused.Fields)
	}
	report, err := k.audits.Report(t.Context(), k.me(), id)
	if err != nil || len(report.Answers) != 2 || report.Status != model.AuditStatusInProgress {
		t.Errorf("the earlier answer is not back: %+v, %v", report.Answers, err)
	}
}

func TestSentBackWithWhatIsHidden(t *testing.T) {
	t.Parallel()
	k := &approving{kit: withRules(t)}
	k.get(`SELECT id FROM users WHERE first_name = 'Tom'`, &k.tom)
	k.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, k.tom)
	k.rule(k.tom, "", false)
	id, action, picture := k.start(), testkit.NewID(), testkit.NewID()
	k.answer(id, "door", "bad", "", 1)
	k.answer(id, "why", "bad critical", "It is broken", 1)
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "why")); err != nil {
		t.Fatal(err)
	}
	k.file(picture, photo(id, "picture", 1))
	k.arrive(picture)
	k.answer(id, "door", "good", "", 2)
	f := finish(map[string]int{"door": 2, "why": 1}, map[string]int{action: 1})
	f.Files = map[string]model.FileState{picture: {Rev: 1, SHA256: photo(id, "picture", 1).SHA256}}
	first, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil || first.Status != model.AuditStatusWaiting || len(first.Answers) != 1 || len(first.Actions) != 0 {
		t.Fatalf("%s with %d answers, %v", first.Status, len(first.Answers), err)
	}
	if _, err := k.decide(k.tom, id, 1, back); err != nil {
		t.Fatal(err)
	}

	whole, err := k.audits.SentBack(t.Context(), k.me(), id)
	if err != nil || len(whole.Answers) != 2 || len(whole.Actions) != 1 || len(whole.Files) != 1 {
		t.Fatalf("the phone gets %d answers, %d actions, %d files, %v", len(whole.Answers), len(whole.Actions), len(whole.Files), err)
	}
	// The door is open after all, so the action that nobody had to do is asked for now.
	k.answer(id, "door", "bad", "", 3)
	f.Answers["door"], f.Round = 3, 1
	again, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil || again.Status != model.AuditStatusWaiting || len(again.Answers) != 2 || len(again.Actions) != 1 || again.Outcome.Result != model.ResultFailed {
		t.Fatalf("finished again: %s, %d answers, %d actions, %v", again.Status, len(again.Answers), len(again.Actions), err)
	}
	var archived string
	k.get(`SELECT coalesce(archived_at, '') FROM actions WHERE id = ?`, &archived, action)
	if archived != "" {
		t.Errorf("the action is not asked for")
	}
}
