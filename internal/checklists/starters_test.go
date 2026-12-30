package checklists

import (
	"slices"
	"testing"

	"audit/internal/audits"
	"audit/internal/validation"
)

func TestStarters(t *testing.T) {
	for _, one := range starters() {
		t.Run(one.ID, func(t *testing.T) {
			content, err := fromStarter(one.ID)
			if err != nil {
				t.Fatal(err)
			}
			tidy(content)
			if err := check(*content); err != nil {
				t.Error(err)
			}
			if faults := validation.Faults(*content); len(faults) > 0 {
				t.Errorf("it cannot be published: %+v", faults)
			}
			if one.Name == "" || one.About == "" {
				t.Errorf("it is called %q, for %q", one.Name, one.About)
			}
			if n := active(*content); n < 15 || n > 30 {
				t.Errorf("%d questions", n)
			}
			var texts []string
			critical, asking := 0, 0
			for _, section := range content.Sections {
				for _, q := range section.Groups[0].Questions {
					texts = append(texts, q.Text)
					if q.Critical {
						critical++
					}
					for _, a := range q.Answers {
						if a.CountsAsFailed && (a.CommentRequired || a.PhotoRequired) {
							asking++
						}
					}
					if q.ShowIf != nil && (q.ShowIf.QuestionID == "" || q.ShowIf.AnswerID == "") {
						t.Errorf("%q waits for an answer that does not exist", q.Text)
					}
					if q.Action.On && len(q.Action.AnswerIDs) == 0 {
						t.Errorf("no answer to %q creates its action", q.Text)
					}
				}
			}
			if critical < 1 || critical > 2 || asking == 0 {
				t.Errorf("%d critical questions, and %d that ask for more", critical, asking)
			}
			slices.Sort(texts)
			if len(slices.Compact(texts)) != active(*content) {
				t.Error("a question is there twice")
			}
		})
	}
	if _, err := fromStarter("nothing"); err != audits.ErrNotFound {
		t.Error(err)
	}
}
