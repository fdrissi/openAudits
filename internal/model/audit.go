package model

type AuditStatus string

const (
	AuditStatusInProgress AuditStatus = "in_progress"
	// AuditStatusWaiting is for one that its auditor finished and that somebody has to approve.
	AuditStatusWaiting AuditStatus = "waiting"
	// AuditStatusSentBack is for one that was not approved. Its auditor works on it again.
	AuditStatusSentBack AuditStatus = "sent_back"
	// AuditStatusFinished is always the last one: nobody has to approve it any more.
	AuditStatusFinished AuditStatus = "finished"
)

// AuditDetails is what PUT /api/audits/{id} takes. The checklist version and the start never change after.
type AuditDetails struct {
	ChecklistVersionID string `json:"checklistVersionId"`
	SiteID             string `json:"siteId"`
	AuditorID          string `json:"auditorId"`
	// Date is the day at the site, such as 2027-01-12.
	Date      string `json:"date"`
	StartedAt string `json:"startedAt"`
	Rev       int    `json:"rev"`
	// OccurrenceID says which one of the schedule it was started from.
	OccurrenceID string `json:"occurrenceId,omitempty"`
	// SentAt is what the clock of the phone says while it sends this, so that a wrong clock is noticed.
	SentAt string `json:"sentAt,omitempty"`
	// Fields are the extra ones that the phone showed, also the empty ones. Without them they stay as they are.
	Fields []FieldValue `json:"fields,omitempty"`
}

// AuditSaved is the answer to AuditDetails.
type AuditSaved struct {
	AuditDetails `tstype:",extends"`
	Plan         *AuditPlan `json:"plan,omitempty" tstype:"AuditPlan"`
}

// AnswerChange is what PUT /api/audits/{id}/answers/{questionId} takes. A null value clears the answer.
type AnswerChange struct {
	Value   any    `json:"value" tstype:"string | number | null"`
	Comment string `json:"comment"`
	Rev     int    `json:"rev"`
}

type AuditAnswer struct {
	QuestionID   string `json:"questionId"`
	AnswerChange `tstype:",extends"`
}

// Priority is one of the three that every company has from the start, whatever they are called now.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
)

// ActionDetails is what PUT /api/actions/{id} takes: a fix that someone has to make.
type ActionDetails struct {
	AuditID    string `json:"auditId"`
	QuestionID string `json:"questionId"`
	Text       string `json:"text"`
	// Either FixerUserID or FixerEmail says who fixes it. The other one is empty.
	FixerUserID string `json:"fixerUserId"`
	FixerEmail  string `json:"fixerEmail"`
	// PriorityID says which priority it has. Without it Priority does, as phones said before there were others than
	// these three, and as they still do when they have not heard of the ids yet.
	Priority   Priority `json:"priority,omitempty"`
	PriorityID string   `json:"priorityId,omitempty"`
	DueDate    string   `json:"dueDate"`
	Rev        int      `json:"rev"`
}

type AuditAction struct {
	ID        string `json:"id"`
	FixerName string `json:"fixerName"`
	// PriorityName is what the priority was called when it was chosen. The reports from before this have none.
	PriorityName string `json:"priorityName,omitempty"`
	// Given means that the fixer has it since an earlier time that the audit was finished. It changes only under Actions.
	Given         bool `json:"given,omitempty"`
	ActionDetails `tstype:",extends"`
}

// Signature is drawn, as strokes of [x, y] points, or typed: then there are no strokes and Name is what was typed.
type Signature struct {
	Strokes  [][][]float64 `json:"strokes"`
	Name     string        `json:"name"`
	SignedAt string        `json:"signedAt"`
}

// Finish is what PUT /api/audits/{id}/finish takes. Answers, Actions and Files hold the state of everything the
// phone has, by id, so that the server can say what has not arrived. Score and Result are the phone's own, to compare.
type Finish struct {
	Answers    map[string]int       `json:"answers"`
	Actions    map[string]int       `json:"actions"`
	Files      map[string]FileState `json:"files"`
	Summary    string               `json:"summary"`
	Signature  Signature            `json:"signature"`
	FinishedAt string               `json:"finishedAt"`
	Score      *int                 `json:"score" tstype:"number | null,required"`
	Result     Result               `json:"result"`
	// Round says how often the phone knows that it was finished before, so that the same one sent again after it was
	// sent back changes nothing.
	Round int `json:"round,omitempty"`
	// Fields are the extra ones that the phone showed at the end.
	Fields []FieldValue `json:"fields,omitempty"`
}

// Missing says what the phone has to send again before the audit can be finished.
type Missing struct {
	Audit   bool     `json:"audit"`
	Answers []string `json:"answers"`
	Actions []string `json:"actions"`
	Files   []string `json:"files"`
}

// AuditRow is one audit in a list.
type AuditRow struct {
	ID            string      `json:"id"`
	ChecklistID   string      `json:"checklistId"`
	ChecklistName string      `json:"checklistName"`
	SiteID        string      `json:"siteId"`
	SiteName      string      `json:"siteName"`
	DepartmentID  string      `json:"departmentId"`
	AuditorID     string      `json:"auditorId"`
	AuditorName   string      `json:"auditorName"`
	Date          string      `json:"date"`
	Status        AuditStatus `json:"status"`
	StartedAt     string      `json:"startedAt"`
	FinishedAt    *string     `json:"finishedAt" tstype:"string | null,required"`
	// AskedName is who has to approve one that waits.
	AskedName string `json:"askedName,omitempty"`
	// Fields are the extra ones that a list shows.
	Fields []RowField `json:"fields,omitempty"`
	Tally  `tstype:",extends"`
}

// AuditList is one page of the audits that match, newest first, with how many match in all.
type AuditList struct {
	Audits     []AuditRow `json:"audits"`
	All        int        `json:"all"`
	InProgress int        `json:"inProgress"`
	Waiting    int        `json:"waiting"`
	SentBack   int        `json:"sentBack"`
	Finished   int        `json:"finished"`
	// Next is what to ask for the page after this one with, or empty when this is the last.
	Next string `json:"next,omitempty"`
}

// AuditReport is everything the report shows, on screen and in the PDF.
type AuditReport struct {
	ID            string      `json:"id"`
	Status        AuditStatus `json:"status"`
	Company       Company     `json:"company"`
	ChecklistID   string      `json:"checklistId"`
	ChecklistName string      `json:"checklistName"`
	Content       Content     `json:"content"`
	Site          Site        `json:"site"`
	Auditor       Person      `json:"auditor"`
	// InCharge is who was in charge at the site that day, when somebody filled that in.
	InCharge *Person `json:"inCharge,omitempty" tstype:"Person"`
	// Fields are the extra ones, as they were when the audit had them.
	Fields     []AuditField  `json:"fields,omitempty"`
	Date       string        `json:"date"`
	StartedAt  string        `json:"startedAt"`
	FinishedAt *string       `json:"finishedAt" tstype:"string | null,required"`
	Summary    string        `json:"summary"`
	Signature  *Signature    `json:"signature" tstype:"Signature | null,required"`
	Answers    []AuditAnswer `json:"answers"`
	Actions    []AuditAction `json:"actions"`
	Files      []AuditFile   `json:"files"`
	Outcome    Outcome       `json:"outcome"`
	// Design is left out in a report from before there were designs, and when the checklist has none. It looks as they
	// always did then.
	Design *ReportDesign `json:"design,omitempty" tstype:"ReportDesign"`
	// Changes is what was changed after it was finished, newest first.
	Changes []AuditChange `json:"changes,omitempty"`
	// Approval is there when somebody had, or has, to approve it.
	Approval *Approval `json:"approval,omitempty" tstype:"Approval"`
	// Fixed is what was fixed since. Only the page of the report has it: the PDF stays as it was signed.
	Fixed []FixedAction `json:"fixed,omitempty"`
	// Plan is for the page only too.
	Plan *AuditPlan `json:"plan,omitempty" tstype:"AuditPlan"`
	// Archived is there while the report is in the archive. The PDF does not say it.
	Archived *Archived `json:"archived,omitempty" tstype:"Archived"`
}

// Archived says who put a report in the archive, and when.
type Archived struct {
	ByName string `json:"byName"`
	At     string `json:"at"`
}

// AuditSentBack is an audit that was sent back, as the phone of its auditor needs it to go on: also with what belongs to
// hidden questions, and with every rev.
type AuditSentBack struct {
	AuditReport        `tstype:",extends"`
	ChecklistVersionID string `json:"checklistVersionId"`
	Rev                int    `json:"rev"`
	OccurrenceID       string `json:"occurrenceId,omitempty"`
}

// Need is something a question still asks for.
type Need string

const (
	NeedAnswer Need = "answer"
	// NeedOtherAnswer means the answer that is there does not fit the question.
	NeedOtherAnswer Need = "other_answer"
	NeedComment     Need = "comment"
	NeedAction      Need = "action"
	NeedPhoto       Need = "photo"
)

type Gap struct {
	QuestionID string `json:"questionId"`
	Need       Need   `json:"need"`
}
