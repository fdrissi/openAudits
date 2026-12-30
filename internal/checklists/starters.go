package checklists

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/model"
)

//go:embed starters/*.json
var starterFiles embed.FS

// The starters in the order the person sees them.
var starterIDs = []string{"food", "fire", "workplace", "cleaning", "vehicle"}

// starter is a ready-made checklist in short form.
type starter struct {
	ID       string `json:"-"`
	Name     string `json:"name"`
	About    string `json:"about"`
	Sections []struct {
		Name      string            `json:"name"`
		Questions []starterQuestion `json:"questions"`
	} `json:"sections"`
}

type starterQuestion struct {
	Text string `json:"text"`
	Help string `json:"help"`
	// Type is for a question without set answers. The others are buttons with a ready set: Pass, Fail, N/A when
	// Answers is left out.
	Type     model.QuestionType `json:"type"`
	Answers  string             `json:"answers"`
	Optional bool               `json:"optional"`
	Min      *float64           `json:"min"`
	Max      *float64           `json:"max"`
	Unit     string             `json:"unit"`
	// These are for the answers that count as failed.
	Critical bool   `json:"critical"`
	Comment  bool   `json:"comment"`
	Photo    bool   `json:"photo"`
	Action   string `json:"action"`
	// OnlyIf points to an earlier question by its text.
	OnlyIf *struct {
		Question string `json:"question"`
		Is       bool   `json:"is"`
		Answer   string `json:"answer"`
	} `json:"onlyIf"`
}

var starters = sync.OnceValue(func() []starter {
	all := make([]starter, len(starterIDs))
	for i, id := range starterIDs {
		body, err := starterFiles.ReadFile("starters/" + id + ".json")
		if err == nil {
			err = json.Unmarshal(body, &all[i])
		}
		if err != nil {
			panic(fmt.Sprintf("starter %s: %v", id, err))
		}
		all[i].ID = id
	}
	return all
})

// Starters lists the ready-made checklists with what they ask.
func (s *Service) Starters(ctx context.Context, who access.Person) ([]model.Starter, error) {
	out := make([]model.Starter, 0, len(starterIDs))
	for _, one := range starters() {
		name, err := freeName(ctx, s.db.Read, who.CompanyID, one.Name)
		if err != nil {
			return nil, err
		}
		shown := model.Starter{ID: one.ID, Name: one.Name, About: one.About, NewName: name}
		for _, section := range one.Sections {
			part := model.StarterSection{Name: section.Name}
			for _, q := range section.Questions {
				part.Questions = append(part.Questions, q.Text)
			}
			shown.Questions += len(part.Questions)
			shown.Sections = append(shown.Sections, part)
		}
		out = append(out, shown)
	}
	return out, nil
}

// fromStarter makes the content of a starter, and refuses one that does not exist.
func fromStarter(id string) (*model.Content, error) {
	i := slices.IndexFunc(starters(), func(one starter) bool { return one.ID == id })
	if i < 0 {
		return nil, audits.ErrNotFound
	}
	content, asked := &model.Content{}, map[string]model.Question{}
	for _, section := range starters()[i].Sections {
		group := model.Group{ID: newID()}
		for _, short := range section.Questions {
			q := short.whole(asked)
			asked[q.Text] = q
			group.Questions = append(group.Questions, q)
		}
		content.Sections = append(content.Sections, model.Section{ID: newID(), Name: section.Name, Groups: []model.Group{group}})
	}
	return content, nil
}

func (short starterQuestion) whole(asked map[string]model.Question) model.Question {
	set := short.Answers
	if set == "" {
		set = "pass"
	}
	q := NewQuestion(set)
	q.Text, q.Help, q.Required = short.Text, short.Help, !short.Optional
	q.Min, q.Max, q.Unit = short.Min, short.Max, short.Unit
	if short.Type != "" {
		q.Type = short.Type
		setAnswers(&q, nil)
	}
	for i := range q.Answers {
		if a := &q.Answers[i]; a.CountsAsFailed {
			a.FailsAudit, a.CommentRequired, a.PhotoRequired = short.Critical, short.Comment, short.Photo
		}
	}
	q.Action.On, q.Action.DefaultText = short.Action != "", short.Action
	if short.OnlyIf != nil {
		q.ShowIf = &model.ShowIf{QuestionID: asked[short.OnlyIf.Question].ID, Is: short.OnlyIf.Is, AnswerID: answerNamed(asked[short.OnlyIf.Question], short.OnlyIf.Answer)}
	}
	return q
}

// answerNamed gives the id of an answer, or nothing when there is none with this name.
func answerNamed(q model.Question, name string) string {
	for _, a := range q.Answers {
		if a.Name == name {
			return a.ID
		}
	}
	return ""
}
