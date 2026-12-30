package testkit

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// Finished does a fire safety audit of the sample company on Harbour Street, with a Pass for every question but
// those in failed, by their text, and returns its id.
func Finished(t *testing.T, database *db.DB, failed ...string) string {
	t.Helper()
	id, _ := FinishedWith(t, database, audits.New(database, slog.New(slog.DiscardHandler), func() time.Time { return Start }), nil, failed...)
	return id
}

// FinishedWith does the same with a service of the test's own and with actions, whose QuestionID is the text of the
// question here. It returns the ids of those too.
func FinishedWith(t *testing.T, database *db.DB, service *audits.Service, actions []model.ActionDetails, failed ...string) (string, []string) {
	t.Helper()
	var version, content, site, person string
	for _, one := range []struct {
		query string
		into  []any
	}{
		{`SELECT v.id, v.content FROM checklists c JOIN checklist_versions v ON v.id = c.current_version_id WHERE v.content LIKE '%Fire log up to date%'`, []any{&version, &content}},
		{`SELECT id FROM sites WHERE code = 'HS'`, []any{&site}},
		{`SELECT id FROM users WHERE is_owner`, []any{&person}},
	} {
		if err := database.Read.QueryRowContext(t.Context(), one.query).Scan(one.into...); err != nil {
			t.Fatal(err)
		}
	}
	var questions model.Content
	if err := json.Unmarshal([]byte(content), &questions); err != nil {
		t.Fatal(err)
	}
	who := Who(t, database, person)
	id, at, ids := NewID(), db.Time(Start), make([]string, len(actions))
	if _, err := service.Save(t.Context(), who, id, model.AuditDetails{ChecklistVersionID: version, SiteID: site, AuditorID: person, Date: "2027-01-12", StartedAt: at, Rev: 1}); err != nil {
		t.Fatal(err)
	}
	finish := model.Finish{
		Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at, Result: model.ResultPassed,
		Signature: model.Signature{Name: "Amara Osei", SignedAt: at},
	}
	for _, section := range questions.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				answer := q.Answers[0].ID
				for _, text := range failed {
					if q.Text == text {
						answer = q.Answers[1].ID
					}
				}
				if _, err := service.SaveAnswer(t.Context(), who, id, q.ID, model.AnswerChange{Value: answer, Rev: 1}); err != nil {
					t.Fatal(err)
				}
				finish.Answers[q.ID] = 1
				for n, action := range actions {
					if q.Text != action.QuestionID {
						continue
					}
					action.AuditID, action.QuestionID, action.Rev = id, q.ID, 1
					ids[n] = NewID()
					if _, err := service.SaveAction(t.Context(), who, ids[n], action); err != nil {
						t.Fatal(err)
					}
					finish.Actions[ids[n]] = 1
				}
			}
		}
	}
	if _, err := service.Finish(t.Context(), who, id, finish); err != nil {
		t.Fatal(err)
	}
	return id, ids
}
