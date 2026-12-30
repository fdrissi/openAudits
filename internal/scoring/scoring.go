// Package scoring works out the result of an audit. web/src/scoring.ts holds the same rules, and the cases
// in testdata/scoring keep the two equal.
package scoring

import (
	"strings"

	"audit/internal/model"
)

// How says how one answer counts.
type How int

const (
	Unanswered How = iota
	// Answered is an answer that is neither right nor wrong, such as free text.
	Answered
	Passed
	Failed
	NotApplicable
)

// Shown holds the ids of the questions that are asked with these answers: the active ones whose rule fits. A rule
// fits when the earlier question it looks at is asked itself and has an answer, and that answer is the right one.
func Shown(content model.Content, answers model.Answers) map[string]bool {
	shown, chosen := map[string]bool{}, map[string]string{}
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if !q.Active {
					continue
				}
				if rule := q.ShowIf; rule != nil {
					answer := chosen[rule.QuestionID]
					if answer == "" || (answer == rule.AnswerID) != rule.Is {
						continue
					}
				}
				shown[q.ID] = true
				if how, _, _ := Judge(q, answers[q.ID]); how != Unanswered && IsChoice(q.Type) {
					chosen[q.ID], _ = answers[q.ID].(string)
				}
			}
		}
	}
	return shown
}

// Score works out the result of the answers given to a checklist. Only the questions that are asked count, and a
// section whose questions are all hidden is left out.
func Score(content model.Content, answers model.Answers) model.Outcome {
	shown := Shown(content, answers)
	all := newSum()
	sections := []model.SectionTally{}
	for _, section := range content.Sections {
		sum, asked, hidden := newSum(), 0, 0
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				switch {
				case shown[q.ID]:
					sum.add(q, answers[q.ID])
					asked++
				case q.Active:
					hidden++
				}
			}
		}
		if asked == 0 && hidden > 0 {
			continue
		}
		all.join(sum)
		sections = append(sections, model.SectionTally{ID: section.ID, Tally: sum.done()})
	}
	return model.Outcome{Tally: all.done(), Sections: sections}
}

// Judged is a question that was asked, and how its answer counts.
type Judged struct {
	QuestionID, SectionID string
	How                   How
	// Critical is true when this answer fails the whole audit.
	Critical bool
}

// Each judges every question that is asked with these answers, in the order of the checklist. It adds up to Score.
func Each(content model.Content, answers model.Answers) []Judged {
	shown, all := Shown(content, answers), []Judged{}
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if shown[q.ID] {
					how, _, critical := Judge(q, answers[q.ID])
					all = append(all, Judged{q.ID, section.ID, how, critical})
				}
			}
		}
	}
	return all
}

type sum struct {
	model.Tally
	points, weight int
}

func newSum() sum {
	return sum{Tally: model.Tally{Critical: []string{}}}
}

func (s *sum) add(q model.Question, value any) {
	how, score, critical := Judge(q, value)
	switch how {
	case Unanswered:
		s.Unanswered++
	case Passed:
		s.Passed++
	case Failed:
		s.Failed++
	case NotApplicable:
		s.NotApplicable++
	}
	if score != nil {
		s.points += *score * q.Weight
		s.weight += q.Weight
	}
	if critical {
		s.Critical = append(s.Critical, q.ID)
	}
}

func (s *sum) join(o sum) {
	s.Passed += o.Passed
	s.Failed += o.Failed
	s.NotApplicable += o.NotApplicable
	s.Unanswered += o.Unanswered
	s.Critical = append(s.Critical, o.Critical...)
	s.points += o.points
	s.weight += o.weight
}

func (s *sum) done() model.Tally {
	t := s.Tally
	if s.weight > 0 {
		// Whole numbers only: the nearest percent, half rounded up.
		percent := (2*s.points + s.weight) / (2 * s.weight)
		t.Score = &percent
	}
	switch {
	case len(t.Critical) > 0:
		t.Result = model.ResultFailed
	case t.Score == nil:
		t.Result = model.ResultNone
	default:
		t.Result = model.ResultPassed
	}
	return t
}

// Judge says how one answer counts, its score if it has one, and whether it fails the whole audit.
func Judge(q model.Question, value any) (how How, score *int, critical bool) {
	switch q.Type {
	case model.QuestionTypeButtons, model.QuestionTypeList, model.QuestionTypeRadio, model.QuestionTypeCheckbox:
		id, _ := value.(string)
		for _, a := range q.Answers {
			if a.ID != id {
				continue
			}
			switch {
			case a.CountsAsFailed || a.FailsAudit:
				return Failed, a.Score, a.FailsAudit
			case a.Score == nil:
				return NotApplicable, nil, false
			default:
				return Passed, a.Score, false
			}
		}
		return Unanswered, nil, false
	case model.QuestionTypeNumber, model.QuestionTypeTemperature:
		n, ok := value.(float64)
		if !ok {
			return Unanswered, nil, false
		}
		if q.Min == nil && q.Max == nil {
			return Answered, nil, false
		}
		outside, inside := 0, 100
		if (q.Min != nil && n < *q.Min) || (q.Max != nil && n > *q.Max) {
			return Failed, &outside, false
		}
		return Passed, &inside, false
	default:
		if text, _ := value.(string); Blank(text) {
			return Unanswered, nil, false
		}
		return Answered, nil, false
	}
}

// IsChoice says whether a question is answered by picking one of its set answers.
func IsChoice(t model.QuestionType) bool {
	return t == model.QuestionTypeButtons || t == model.QuestionTypeList || t == model.QuestionTypeRadio || t == model.QuestionTypeCheckbox
}

// Blank says whether there is nothing to read in a text.
func Blank(text string) bool {
	return strings.Trim(text, " \t\r\n") == ""
}
