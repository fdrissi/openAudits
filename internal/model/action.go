package model

type ActionStatus string

const (
	ActionStatusOpen       ActionStatus = "open"
	ActionStatusInProgress ActionStatus = "in_progress"
	// ActionStatusWaiting is fixed, and waiting for somebody to approve it.
	ActionStatusWaiting ActionStatus = "waiting"
	ActionStatusClosed  ActionStatus = "closed"
)

// ActionStep is what somebody does with an action, and what its history says about it afterwards.
type ActionStep string

const (
	// ActionStepGiven is the first line of every history. Finishing the audit makes it, and nobody can send it.
	ActionStepGiven      ActionStep = "given"
	ActionStepStart      ActionStep = "start"
	ActionStepStop       ActionStep = "stop"
	ActionStepComment    ActionStep = "comment"
	ActionStepFixed      ActionStep = "fixed"
	ActionStepApprove    ActionStep = "approve"
	ActionStepSendBack   ActionStep = "send_back"
	ActionStepOpenAgain  ActionStep = "open_again"
	ActionStepAskTime    ActionStep = "ask_time"
	ActionStepAnswerTime ActionStep = "answer_time"
	ActionStepChangeDate ActionStep = "change_date"
	ActionStepFixer      ActionStep = "fixer"
	ActionStepNewLink    ActionStep = "new_link"
)

// TimeAnswer is what somebody says to a request for more time.
type TimeAnswer string

const (
	TimeAnswerYes   TimeAnswer = "yes"
	TimeAnswerOther TimeAnswer = "other"
	TimeAnswerNo    TimeAnswer = "no"
)

// ActionChange is one step, as PUT /api/actions/{id}/changes/{changeId} takes it. Sent twice, it counts once.
type ActionChange struct {
	// Rev is that of the action that the person had in front of them.
	Rev  int        `json:"rev"`
	Step ActionStep `json:"step"`
	Text string     `json:"text"`
	// Date is the day it was fixed, the due date asked for, or the new one.
	Date string `json:"date"`
	// Answer comes only with the step "answer_time".
	Answer TimeAnswer `json:"answer,omitempty"`
	// One of these comes only with the step "fixer".
	FixerUserID string `json:"fixerUserId,omitempty"`
	FixerEmail  string `json:"fixerEmail,omitempty"`
	// Photos are the ids of photos of the fix that arrived before.
	Photos []string `json:"photos"`
	At     string   `json:"at"`
}

type PriorityColour string

const (
	PriorityColourRed   PriorityColour = "red"
	PriorityColourAmber PriorityColour = "amber"
	PriorityColourGreen PriorityColour = "green"
	PriorityColourBlue  PriorityColour = "blue"
	PriorityColourGrey  PriorityColour = "grey"
)

// ActionRow is an action in a list. Whether it is overdue follows from Status, DueDate and TimeZone.
type ActionRow struct {
	ID       string       `json:"id"`
	Rev      int          `json:"rev"`
	Status   ActionStatus `json:"status"`
	Question string       `json:"question"`
	Text     string       `json:"text"`
	SiteName string       `json:"siteName"`
	// TimeZone is the one that says which day it is for this action.
	TimeZone       string         `json:"timeZone"`
	FixerName      string         `json:"fixerName"`
	GiverName      string         `json:"giverName"`
	PriorityName   string         `json:"priorityName"`
	PriorityColour PriorityColour `json:"priorityColour"`
	DueDate        string         `json:"dueDate"`
	// GivenOn, FixedOn and ClosedOn are days at the site. The last two are empty until then.
	GivenOn  string `json:"givenOn"`
	FixedOn  string `json:"fixedOn"`
	ClosedOn string `json:"closedOn"`
	// NeedsApproval says that a fix waits until somebody approves it.
	NeedsApproval bool `json:"needsApproval"`
	// AskedDate is the due date that somebody asked for and nobody answered yet.
	AskedDate string       `json:"askedDate"`
	May       ActionRights `json:"may"`
}

// ActionRights is what the person who reads an action may do with it.
type ActionRights struct {
	Fix     bool `json:"fix"`
	Approve bool `json:"approve"`
}

// ActionPhoto is a photo of the problem, or of the fix.
type ActionPhoto struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Marks are only on photos of the problem.
	Marks []Mark `json:"marks"`
	// EventID says which step a photo of the fix came with. It is empty for one of the problem.
	EventID string `json:"eventId"`
}

type ActionEvent struct {
	ID     string       `json:"id"`
	What   ActionStep   `json:"what"`
	Status ActionStatus `json:"status"`
	// Text of the step "fixer" is the name of the new one.
	Text   string     `json:"text"`
	Date   string     `json:"date"`
	Answer TimeAnswer `json:"answer,omitempty"`
	Who    string     `json:"who"`
	// Mine says that the person who reads it did it.
	Mine bool   `json:"mine"`
	At   string `json:"at"`
	// PhoneAt is when it was done on a device that was offline.
	PhoneAt string `json:"phoneAt"`
}

type ActionRequest struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
	// Mine says that the person who reads it asked.
	Mine bool   `json:"mine"`
	Who  string `json:"who"`
}

// ActionDetail is everything about one action. By link, AuditID is empty and so are the names of other people.
type ActionDetail struct {
	ActionRow   `tstype:",extends"`
	AuditID     string        `json:"auditId"`
	FixerUserID string        `json:"fixerUserId"`
	FixerEmail  string        `json:"fixerEmail"`
	Problem     []ActionPhoto `json:"problem"`
	Fix         []ActionPhoto `json:"fix"`
	Events      []ActionEvent `json:"events"`
	// Request is open. One that was answered is in the history.
	Request *ActionRequest `json:"request" tstype:"ActionRequest | null,required"`
	// AskedName is who is asked to check a fix that waits.
	AskedName string `json:"askedName,omitempty"`
	// ByLink says that the fixer has no login and gets a link by email.
	ByLink bool `json:"byLink"`
	// EmailProblem says why the last email to the fixer did not leave, and RemindedAt when they got the last reminder.
	// Only somebody who may approve sees them.
	EmailProblem string `json:"emailProblem"`
	RemindedAt   string `json:"remindedAt"`
}

type ActionTab string

const (
	ActionTabAll     ActionTab = "all"
	ActionTabOverdue ActionTab = "overdue"
	ActionTabOpen    ActionTab = "open"
	ActionTabWaiting ActionTab = "waiting"
	ActionTabDone    ActionTab = "done"
)

type ActionCounts struct {
	Overdue int `json:"overdue"`
	Open    int `json:"open"`
	Waiting int `json:"waiting"`
	Done    int `json:"done"`
}

// ActionList is one page of a tab, with how many each tab has.
type ActionList struct {
	Counts  ActionCounts `json:"counts"`
	Actions []ActionRow  `json:"actions"`
}

// ActionChoices is what a list of actions can be filtered by: only what some action has. The id of somebody outside is
// their email.
type ActionChoices struct {
	Sites      []NamedChoice `json:"sites"`
	Fixers     []NamedChoice `json:"fixers"`
	Priorities []string      `json:"priorities"`
}

type NamedChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FixLink is what a window sends once to open a link.
type FixLink struct {
	Token string `json:"token"`
}

// FixOpened is the answer: the action this link is for.
type FixOpened struct {
	ActionID string `json:"actionId"`
}

// FixedAction is what the page of a report says about an action that was fixed since.
type FixedAction struct {
	ActionID string `json:"actionId"`
	On       string `json:"on"`
	// Waiting says that nobody approved the fix yet.
	Waiting bool          `json:"waiting"`
	Photos  []ActionPhoto `json:"photos"`
}
