// Package model holds the shapes the server and the client share.
// web/src/api/types.ts is made from it: run make types after a change.
package model

// Content is what one published version of a checklist asks.
type Content struct {
	Sections []Section `json:"sections"`
}

type Section struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// A section without groups has one group with an empty name.
	Groups []Group `json:"groups"`
}

type Group struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Questions []Question `json:"questions"`
}

type QuestionType string

const (
	QuestionTypeButtons     QuestionType = "buttons"
	QuestionTypeText        QuestionType = "text"
	QuestionTypeNumber      QuestionType = "number"
	QuestionTypeDate        QuestionType = "date"
	QuestionTypeDatetime    QuestionType = "datetime"
	QuestionTypeList        QuestionType = "list"
	QuestionTypeRadio       QuestionType = "radio"
	QuestionTypeTemperature QuestionType = "temperature"
	QuestionTypeCheckbox    QuestionType = "checkbox"
	QuestionTypePhoto       QuestionType = "photo"
	QuestionTypeSignature   QuestionType = "signature"
)

// Question keeps its id when it is edited in a new version.
type Question struct {
	ID       string       `json:"id"`
	Text     string       `json:"text"`
	Type     QuestionType `json:"type"`
	Required bool         `json:"required"`
	Active   bool         `json:"active"`
	// Weight is how much the question counts in the score, 1 to 10.
	Weight         int    `json:"weight"`
	Colour         string `json:"colour"`
	Help           string `json:"help"`
	Picture        string `json:"picture"`
	DefaultAnswer  string `json:"defaultAnswer"`
	DefaultComment string `json:"defaultComment"`
	// Critical is worked out from the answers: one of them fails the whole audit.
	Critical bool     `json:"critical"`
	Answers  []Answer `json:"answers"`
	Min      *float64 `json:"min" tstype:"number | null,required"`
	Max      *float64 `json:"max" tstype:"number | null,required"`
	Unit     string   `json:"unit"`
	// PhotoRequired asks for a photo with any answer. Set answers have their own mark for it.
	PhotoRequired bool `json:"photoRequired,omitempty"`
	// ShowIf is left out for a question that is always asked, so that the content from before it stays the same.
	ShowIf      *ShowIf  `json:"showIf,omitempty"`
	Action      Action   `json:"action"`
	Tags        []string `json:"tags"`
	Links       []string `json:"links"`
	EmailOnFail string   `json:"emailOnFail"`
}

// SiteManager stands in emailOnFail for the person in charge of the site.
const SiteManager = "manager"

// ShowIf asks a question only after an earlier one has, or does not have, one of its answers.
type ShowIf struct {
	QuestionID string `json:"questionId"`
	// Is is true for "is" and false for "is not".
	Is       bool   `json:"is"`
	AnswerID string `json:"answerId"`
}

// Answer is one choice. A nil score is one that does not count, such as N/A.
type Answer struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Score           *int   `json:"score" tstype:"number | null,required"`
	Colour          string `json:"colour"`
	CountsAsFailed  bool   `json:"countsAsFailed"`
	CommentRequired bool   `json:"commentRequired"`
	PhotoRequired   bool   `json:"photoRequired"`
	FailsAudit      bool   `json:"failsAudit"`
}

// Action is the fix that is asked for after one of the answers in AnswerIDs.
type Action struct {
	On           bool     `json:"on"`
	Required     bool     `json:"required"`
	AnswerIDs    []string `json:"answerIds"`
	DefaultFixer string   `json:"defaultFixer"`
	DefaultText  string   `json:"defaultText"`
}
