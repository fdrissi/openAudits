package checklists

import (
	"slices"

	"github.com/google/uuid"

	"audit/internal/model"
)

// What the builder offers for a question. web/src/building.ts holds the same, and testdata/answers keeps the two equal.

// Choice is something to pick by its label.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Set is a ready set of answers. The label is empty for the one that comes with a checkbox.
type Set struct {
	Choice
	Answers []model.Answer `json:"answers"`
}

const (
	green = "#2E6B4F"
	blue  = "#2F5D8C"
	amber = "#7A5200"
	red   = "#A8322A"
	grey  = "#56606E"
)

var Colours = []Choice{{green, "Green"}, {blue, "Blue"}, {amber, "Amber"}, {red, "Red"}, {grey, "Grey"}}

var Types = []Choice{
	{string(model.QuestionTypeButtons), "Buttons"},
	{string(model.QuestionTypeList), "List"},
	{string(model.QuestionTypeRadio), "Radio buttons"},
	{string(model.QuestionTypeCheckbox), "Checkbox"},
	{string(model.QuestionTypeText), "Text"},
	{string(model.QuestionTypeNumber), "Number"},
	{string(model.QuestionTypeTemperature), "Temperature"},
	{string(model.QuestionTypeDate), "Date"},
	{string(model.QuestionTypeDatetime), "Date and time"},
	{string(model.QuestionTypePhoto), "Photo"},
	{string(model.QuestionTypeSignature), "Signature"},
}

var Sets = []Set{
	{Choice{"pass", "Pass, Fail, N/A"}, []model.Answer{scored("Pass", 100, green), failed("Fail", 0), unscored("N/A")}},
	{Choice{"yesna", "Yes, No, N/A"}, []model.Answer{scored("Yes", 100, green), failed("No", 0), unscored("N/A")}},
	{Choice{"yes", "Yes, No"}, []model.Answer{scored("Yes", 100, green), failed("No", 0)}},
	{Choice{"level", "Compliant, Low, Medium, High"}, []model.Answer{scored("Compliant", 100, green), scored("Low", 70, amber), scored("Medium", 40, amber), failed("High", 0)}},
	{Choice{"five", "1 to 5"}, []model.Answer{failed("1", 0), failed("2", 25), scored("3", 50, amber), scored("4", 75, green), scored("5", 100, green)}},
	{Choice{"ten", "5 to 10"}, []model.Answer{failed("5", 0), failed("6", 20), scored("7", 40, amber), scored("8", 60, amber), scored("9", 80, green), scored("10", 100, green)}},
	{Choice{"tick", ""}, []model.Answer{scored("Ticked", 100, green), failed("Not ticked", 0)}},
}

func scored(name string, score int, colour string) model.Answer {
	return model.Answer{Name: name, Score: &score, Colour: colour}
}

func failed(name string, score int) model.Answer {
	return model.Answer{Name: name, Score: &score, Colour: red, CountsAsFailed: true}
}

func unscored(name string) model.Answer { return model.Answer{Name: name, Colour: grey} }

// NewQuestion is what the builder adds, with the answers of a ready set.
func NewQuestion(set string) model.Question {
	q := model.Question{ID: newID(), Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1, Tags: []string{}, Links: []string{}}
	setAnswers(&q, readySet(set))
	return q
}

func readySet(name string) []model.Answer {
	i := slices.IndexFunc(Sets, func(set Set) bool { return set.Value == name })
	if i < 0 {
		return nil
	}
	return Sets[i].Answers
}

// setAnswers gives a question its answers, each with an id. The failed ones are those that would create an action.
func setAnswers(q *model.Question, answers []model.Answer) {
	q.Answers = make([]model.Answer, 0, len(answers))
	for _, a := range answers {
		a.ID = newID()
		q.Answers = append(q.Answers, a)
	}
	q.Action.AnswerIDs = failing(q.Answers)
}

func failing(answers []model.Answer) []string {
	ids := []string{}
	for _, a := range answers {
		if a.CountsAsFailed || a.FailsAudit {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }
