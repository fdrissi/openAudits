// Package validation says what an audit still needs before it can be finished. web/src/validation.ts holds the
// same rules, and the cases in testdata/validation keep the two equal.
package validation

import (
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"

	"audit/internal/model"
	"audit/internal/scoring"
)

// MaxText is how many characters a comment, a text answer or a summary can have.
const MaxText = 10_000

// maxPoints is far more than a signature has.
const maxPoints = 10_000

const maxID = 36

// Gaps lists what is missing, in the order of the questions. actions and photos hold the questions that have one.
func Gaps(content model.Content, answers map[string]model.AnswerChange, actions, photos map[string]bool) []model.Gap {
	gaps := []model.Gap{}
	values := model.Answers{}
	for id, answer := range answers {
		values[id] = answer.Value
	}
	shown := scoring.Shown(content, values)
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if !shown[q.ID] {
					continue
				}
				for _, need := range needs(q, answers[q.ID], actions[q.ID], photos[q.ID]) {
					gaps = append(gaps, model.Gap{QuestionID: q.ID, Need: need})
				}
			}
		}
	}
	return gaps
}

func needs(q model.Question, given model.AnswerChange, hasAction, hasPhoto bool) []model.Need {
	switch {
	case !ValidAnswer(q, given.Value):
		return []model.Need{model.NeedOtherAnswer}
	case q.Type == model.QuestionTypePhoto && (hasPhoto || !q.Required):
		return nil
	case q.Type == model.QuestionTypePhoto:
		return []model.Need{model.NeedPhoto}
	case !Given(given.Value) && !q.Required:
		return nil
	case !Given(given.Value):
		return []model.Need{model.NeedAnswer}
	}
	var list []model.Need
	choice, _ := given.Value.(string)
	how, _, _ := scoring.Judge(q, given.Value)
	asksAction := how == scoring.Failed // a number outside its limits
	if scoring.IsChoice(q.Type) {
		answer := q.Answers[slices.IndexFunc(q.Answers, func(a model.Answer) bool { return a.ID == choice })]
		if answer.CommentRequired && scoring.Blank(given.Comment) {
			list = append(list, model.NeedComment)
		}
		if answer.PhotoRequired && !hasPhoto {
			list = append(list, model.NeedPhoto)
		}
		asksAction = slices.Contains(q.Action.AnswerIDs, choice)
	} else if q.PhotoRequired && !hasPhoto {
		list = append(list, model.NeedPhoto)
	}
	if q.Action.On && q.Action.Required && asksAction && !hasAction {
		list = append(list, model.NeedAction)
	}
	return list
}

// Given says whether there is an answer at all.
func Given(value any) bool {
	text, isText := value.(string)
	return value != nil && !(isText && scoring.Blank(text))
}

// ValidAnswer says whether a value fits its question. No answer always does.
func ValidAnswer(q model.Question, value any) bool {
	if !Given(value) {
		return true
	}
	if q.Type == model.QuestionTypeNumber || q.Type == model.QuestionTypeTemperature {
		_, ok := value.(float64)
		return ok
	}
	text, ok := value.(string)
	if !ok {
		return false
	}
	if scoring.IsChoice(q.Type) {
		return slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == text })
	}
	switch q.Type {
	case model.QuestionTypeText:
		return utf8.RuneCountInString(text) <= MaxText
	case model.QuestionTypeDate:
		return ValidDate(text)
	case model.QuestionTypeDatetime:
		at, err := time.Parse("2006-01-02T15:04", text)
		return err == nil && at.Format("2006-01-02T15:04") == text
	case model.QuestionTypePhoto:
		// The first of its photos, which makes it an answered question.
		return len(text) <= maxID
	case model.QuestionTypeSignature:
		var strokes [][][]float64
		return json.Unmarshal([]byte(text), &strokes) == nil && ValidStrokes(strokes)
	default:
		return false
	}
}

// ValidDate says whether text is a day that exists, such as 2027-01-12.
func ValidDate(text string) bool {
	day, err := time.Parse(time.DateOnly, text)
	return err == nil && day.Format(time.DateOnly) == text
}

// ValidStrokes says whether something was drawn: at least one line, made of [x, y] points.
func ValidStrokes(strokes [][][]float64) bool {
	points, line := 0, false
	for _, stroke := range strokes {
		points += len(stroke)
		line = line || len(stroke) > 1
		if slices.ContainsFunc(stroke, func(point []float64) bool { return len(point) != 2 }) {
			return false
		}
	}
	return line && points <= maxPoints
}

// ValidTimeZone says whether there is a time zone with this name.
func ValidTimeZone(name string) bool {
	_, err := time.LoadLocation(name)
	// "Local" would be the zone of this server, whichever that is.
	return err == nil && name != "" && name != "Local"
}
