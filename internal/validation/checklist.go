package validation

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"audit/internal/model"
	"audit/internal/scoring"
)

// MaxName is how many characters a section, a group, an answer or a tag can have.
const MaxName = 200

// MaxQuestion is how many characters a question can have.
const MaxQuestion = 1000

const (
	maxLinks = 5
	maxLink  = 2000
	maxTags  = 20
	maxUnit  = 20
)

// A site name and nothing in front of it, so that a link goes where it seems to go.
var link = regexp.MustCompile(`^[Hh][Tt][Tt][Pp][Ss]?://[^\s/?#@\\"<>]+([/?#][^\s"<>]*)?$`)

// ValidLink says whether a text is an address of a web page.
func ValidLink(text string) bool {
	return utf8.RuneCountInString(text) <= maxLink && link.MatchString(text)
}

// Faults lists what has to be put right before a checklist can be published, from the top. web/src/faults.ts holds
// the same rules, and the cases in testdata/checklists keep the two equal.
func Faults(content model.Content) []model.Fault {
	faults := []model.Fault{}
	earlier, all, active := map[string]model.Question{}, map[string]bool{}, false
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				all[q.ID], active = true, active || q.Active
			}
		}
	}
	if !active {
		faults = append(faults, model.Fault{Field: "questions", Message: "Add at least one active question."})
	}
	for _, section := range content.Sections {
		add := func(field, message string) {
			faults = append(faults, model.Fault{SectionID: section.ID, Field: field, Message: message})
		}
		if scoring.Blank(section.Name) {
			add("name", "Every section needs a name.")
		} else if long(section.Name, MaxName) {
			add("name", "Use up to 200 characters.")
		}
		for _, group := range section.Groups {
			if long(group.Name, MaxName) {
				add("group:"+group.ID, "Use up to 200 characters.")
			}
			for _, q := range group.Questions {
				for _, fault := range questionFaults(q, earlier, all) {
					fault.SectionID, fault.QuestionID = section.ID, q.ID
					faults = append(faults, fault)
				}
				earlier[q.ID] = q
			}
		}
	}
	return faults
}

func questionFaults(q model.Question, earlier map[string]model.Question, all map[string]bool) []model.Fault {
	var faults []model.Fault
	add := func(field, message string) { faults = append(faults, model.Fault{Field: field, Message: message}) }
	if scoring.Blank(q.Text) {
		add("text", "Write the question.")
	} else if long(q.Text, MaxQuestion) {
		add("text", "Use up to 1,000 characters.")
	}
	choice := scoring.IsChoice(q.Type)
	has := func(id string) bool {
		return slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == id })
	}
	if choice {
		if len(q.Answers) < 2 {
			add("answers", "Add at least two answers.")
		}
		names := map[string]bool{}
		for _, a := range q.Answers {
			name := strings.ToLower(strings.Trim(a.Name, " \t\r\n"))
			switch {
			case name == "":
				faults = append(faults, model.Fault{AnswerID: a.ID, Field: "name", Message: "Name this answer."})
			case long(a.Name, MaxName):
				faults = append(faults, model.Fault{AnswerID: a.ID, Field: "name", Message: "Use up to 200 characters."})
			case names[name]:
				faults = append(faults, model.Fault{AnswerID: a.ID, Field: "name", Message: "Another answer has this name."})
			}
			names[name] = true
			if a.Score != nil && (*a.Score < 0 || *a.Score > 100) {
				faults = append(faults, model.Fault{AnswerID: a.ID, Field: "score", Message: "Use a score from 0 to 100."})
			}
		}
		if q.DefaultAnswer != "" && !has(q.DefaultAnswer) {
			add("defaultAnswer", "The usual answer was removed. Pick another one.")
		}
	}
	if q.Type == model.QuestionTypeNumber || q.Type == model.QuestionTypeTemperature {
		if q.Min != nil && q.Max != nil && *q.Min > *q.Max {
			add("limits", "The lower limit is above the upper one.")
		}
		if long(q.Unit, maxUnit) {
			add("unit", "Use up to 20 characters.")
		}
	}
	if q.Action.On && choice {
		if len(q.Action.AnswerIDs) == 0 {
			add("action", "Pick at least one answer.")
		} else if slices.ContainsFunc(q.Action.AnswerIDs, func(id string) bool { return !has(id) }) {
			add("action", "An answer that creates an action was removed. Pick the answers again.")
		}
	}
	if long(q.Action.DefaultText, MaxText) {
		add("actionText", "Use up to 10,000 characters.")
	}
	if q.Active && q.ShowIf != nil {
		if field, message := ruleFault(*q.ShowIf, earlier, all); message != "" {
			add(field, message)
		}
	}
	if long(q.Help, MaxText) {
		add("help", "Use up to 10,000 characters.")
	}
	if len(q.Links) > maxLinks {
		add("links", "Use up to 5 links.")
	} else if slices.ContainsFunc(q.Links, func(text string) bool { return !ValidLink(text) }) {
		add("links", "Start with https:// and a site name.")
	}
	if q.Weight < 1 || q.Weight > 10 {
		add("weight", "Use a weight from 1 to 10.")
	}
	if long(q.DefaultComment, MaxText) {
		add("defaultComment", "Use up to 10,000 characters.")
	}
	if len(q.Tags) > maxTags {
		add("tags", "Use up to 20 tags.")
	} else if slices.ContainsFunc(q.Tags, func(tag string) bool { return scoring.Blank(tag) || long(tag, MaxName) }) {
		add("tags", "A tag needs a name of up to 200 characters.")
	}
	return faults
}

// ruleFault says what is wrong with "show only if", and which of its two fields has to change.
func ruleFault(rule model.ShowIf, earlier map[string]model.Question, all map[string]bool) (field, message string) {
	q, isEarlier := earlier[rule.QuestionID]
	switch {
	case rule.QuestionID == "":
		return "showIf", "Pick the question to check."
	case !all[rule.QuestionID]:
		return "showIf", "The question this depends on was removed. Pick another one."
	case !isEarlier:
		return "showIf", "The question this depends on has to come before this one."
	case !q.Active:
		return "showIf", "The question this depends on is not active. Pick another one."
	case !scoring.IsChoice(q.Type):
		return "showIf", "The question this depends on has no set answers. Pick another one."
	case rule.AnswerID == "":
		return "showIfAnswer", "Pick the answer to match."
	case !slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == rule.AnswerID }):
		return "showIfAnswer", "The answer this depends on was removed. Pick another one."
	}
	return "", ""
}

func long(text string, most int) bool { return utf8.RuneCountInString(text) > most }
