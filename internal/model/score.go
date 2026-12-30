package model

// Answers holds the value given to each question, by question id: the id of an answer for a choice,
// a number for number and temperature, text for the rest.
type Answers map[string]any

type Result string

const (
	ResultPassed Result = "passed"
	ResultFailed Result = "failed"
	ResultNone   Result = "none"
)

// Tally is the outcome of a group of questions. A nil score means nothing was scored.
type Tally struct {
	Score         *int   `json:"score" tstype:"number | null,required"`
	Result        Result `json:"result"`
	Passed        int    `json:"passed"`
	Failed        int    `json:"failed"`
	NotApplicable int    `json:"notApplicable"`
	Unanswered    int    `json:"unanswered"`
	// Critical lists the questions whose answer fails the whole audit.
	Critical []string `json:"critical"`
}

type SectionTally struct {
	ID    string `json:"id"`
	Tally `tstype:",extends"`
}

type Outcome struct {
	Tally    `tstype:",extends"`
	Sections []SectionTally `json:"sections"`
}
