package model

type PeriodKind string

const (
	PeriodKindWeek    PeriodKind = "week"
	PeriodKindMonth   PeriodKind = "month"
	PeriodKindQuarter PeriodKind = "quarter"
	PeriodKindYear    PeriodKind = "year"
	// PeriodKindDates is from one day to another that somebody chose.
	PeriodKindDates PeriodKind = "dates"
)

// DayRange has its first and its last day, and both count.
type DayRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Periods are the days that figures are of, and the ones before that they are compared with.
type Periods struct {
	Kind   PeriodKind `json:"kind"`
	This   DayRange   `json:"this"`
	Before DayRange   `json:"before"`
	// Unfinished says that the period is not over: This ends today, and Before has only the same days of the one before.
	Unfinished bool `json:"unfinished"`
}

// Figures are those of some audits. Percents are whole, and nil when there is nothing that they stand on.
type Figures struct {
	Audits int `json:"audits"`
	// WithoutScore are the ones that nothing was scored in. They are in Audits, and not in the average.
	WithoutScore int `json:"withoutScore"`
	// Score is the plain average of the scores of the audits.
	Score         *int `json:"score" tstype:"number | null,required"`
	Passed        int  `json:"passed"`
	Failed        int  `json:"failed"`
	NotApplicable int  `json:"notApplicable"`
	// Critical is how many of the failed answers failed their audit.
	Critical int `json:"critical"`
}

// Compared has the figures of a period and of the one before.
type Compared struct {
	This   Figures `json:"this"`
	Before Figures `json:"before"`
	// Change is by how many points the score is higher, or nil when one of the two has none.
	Change *int `json:"change" tstype:"number | null,required"`
}

// Counted says which audits the figures of a page are of.
type Counted struct {
	// Waiting for approval and SentBack to the auditor fit too, and are in no figure.
	Waiting  int `json:"waiting"`
	SentBack int `json:"sentBack"`
	// Limited is true for somebody who does not see every site and checklist.
	Limited bool `json:"limited"`
}

// ComparedBy says what a row of a comparison is. It can also be the id of an extra field that is a list.
type ComparedBy string

const (
	ComparedBySite     ComparedBy = "site"
	ComparedBySection  ComparedBy = "section"
	ComparedByQuestion ComparedBy = "question"
	ComparedByPerson   ComparedBy = "person"
)

// ComparedRow is one bar and the one beside it, both in percent: the average score, or for a section or a question the
// share of its answers that passed.
type ComparedRow struct {
	// ID is empty for the audits in which an extra field was not filled in.
	ID   string `json:"id"`
	Name string `json:"name"`
	// ChecklistID and ChecklistName are only for a section or a question.
	ChecklistID   string `json:"checklistId,omitempty"`
	ChecklistName string `json:"checklistName,omitempty"`
	This          *int   `json:"this" tstype:"number | null,required"`
	Before        *int   `json:"before" tstype:"number | null,required"`
	Change        *int   `json:"change" tstype:"number | null,required"`
	// Of and OfBefore are how many audits, or answers that passed or failed, the two stand on.
	Of       int `json:"of"`
	OfBefore int `json:"ofBefore"`
}

// QuestionRow is how a question was answered, with its newest wording.
type QuestionRow struct {
	ChecklistID   string `json:"checklistId"`
	ChecklistName string `json:"checklistName"`
	QuestionID    string `json:"questionId"`
	Text          string `json:"text"`
	SectionName   string `json:"sectionName"`
	Passed        int    `json:"passed"`
	Failed        int    `json:"failed"`
	NotApplicable int    `json:"notApplicable"`
	// ShareFailed is of the answers that passed or failed.
	ShareFailed *int `json:"shareFailed" tstype:"number | null,required"`
}

// AuditorRow has what one person did.
type AuditorRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Compared `tstype:",extends"`
}

// ResultRow is one audit that counts.
type ResultRow struct {
	ID            string `json:"id"`
	ChecklistName string `json:"checklistName"`
	SiteName      string `json:"siteName"`
	AuditorName   string `json:"auditorName"`
	Date          string `json:"date"`
	Score         *int   `json:"score" tstype:"number | null,required"`
	Result        Result `json:"result"`
	Failed        int    `json:"failed"`
	NotApplicable int    `json:"notApplicable"`
	Critical      int    `json:"critical"`
}

// Trends is everything on the page of the trends. Each list has its first rows, and how many there are.
type Trends struct {
	Periods      Periods       `json:"periods"`
	Counted      Counted       `json:"counted"`
	Summary      Compared      `json:"summary"`
	By           ComparedBy    `json:"by"`
	Compared     []ComparedRow `json:"compared"`
	ComparedAll  int           `json:"comparedAll"`
	Questions    []QuestionRow `json:"questions"`
	QuestionsAll int           `json:"questionsAll"`
	Auditors     []AuditorRow  `json:"auditors"`
	AuditorsAll  int           `json:"auditorsAll"`
	Audits       []ResultRow   `json:"audits"`
}

// TagChoice is a report tag that the questions can be filtered by.
type TagChoice struct {
	// ChecklistID is empty for every checklist.
	ChecklistID string `json:"checklistId"`
	Code        string `json:"code"`
	Description string `json:"description"`
}

// ResultChoices is what the figures can be filtered by.
type ResultChoices struct {
	AuditChoices `tstype:",extends"`
	Tags         []TagChoice `json:"tags"`
}

// Wording is how a question was asked in some versions of a checklist, one after the other.
type Wording struct {
	Text        string `json:"text"`
	SectionName string `json:"sectionName"`
	// FirstVersion is the oldest one, from the time in PublishedAt on, and LastVersion the newest.
	FirstVersion int    `json:"firstVersion"`
	LastVersion  int    `json:"lastVersion"`
	PublishedAt  string `json:"publishedAt"`
}

// QuestionFigures is the page about one question.
type QuestionFigures struct {
	Periods  Periods     `json:"periods"`
	Counted  Counted     `json:"counted"`
	This     QuestionRow `json:"this"`
	Before   QuestionRow `json:"before"`
	Wordings []Wording   `json:"wordings"`
	// Sites has the share of the answers that passed.
	Sites    []ComparedRow `json:"sites"`
	SitesAll int           `json:"sitesAll"`
	// Failures are the newest audits in which it failed.
	Failures    []ResultRow `json:"failures"`
	FailuresAll int         `json:"failuresAll"`
}

// SiteResults is a page of the sites with the latest audit of each checklist.
type SiteResults struct {
	Counted Counted `json:"counted"`
	// Checklists are the columns, and Others what else was used at these sites.
	Checklists []NamedChoice `json:"checklists"`
	Others     []NamedChoice `json:"others"`
	Sites      []LatestRow   `json:"sites"`
	Page       int           `json:"page"`
	Pages      int           `json:"pages"`
	All        int           `json:"all"`
}

// LatestRow is a site with the latest audit of each checklist there.
type LatestRow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Latest has an entry for each column, or null where that checklist was never used.
	Latest []*ResultRow `json:"latest" tstype:"(ResultRow | null)[]"`
	// Average is the plain average of the scores in the row.
	Average *int `json:"average" tstype:"number | null,required"`
}

// AnswerHow says how a question went in one audit.
type AnswerHow string

const (
	AnswerHowPassed        AnswerHow = "passed"
	AnswerHowFailed        AnswerHow = "failed"
	AnswerHowNotApplicable AnswerHow = "not_applicable"
	// AnswerHowNone is for a question that nobody answered, or that was not asked in that audit.
	AnswerHowNone AnswerHow = "none"
)

// RepeatResult is one of the last audits of a checklist at a site.
type RepeatResult struct {
	AuditID string    `json:"auditId"`
	Date    string    `json:"date"`
	How     AnswerHow `json:"how"`
}

// RepeatFailure is a question that failed more than once in the last four audits of a checklist at a site.
type RepeatFailure struct {
	ChecklistID   string `json:"checklistId"`
	ChecklistName string `json:"checklistName"`
	SiteID        string `json:"siteId"`
	SiteName      string `json:"siteName"`
	QuestionID    string `json:"questionId"`
	Text          string `json:"text"`
	Failed        int    `json:"failed"`
	// Last has the newest one at the end. There are fewer than four when there were not more audits.
	Last []RepeatResult `json:"last"`
}

type RepeatFailures struct {
	Counted  Counted         `json:"counted"`
	Failures []RepeatFailure `json:"failures"`
	Page     int             `json:"page"`
	Pages    int             `json:"pages"`
	All      int             `json:"all"`
}

// Insights is what the phone shows, also later without a connection.
type Insights struct {
	Periods Periods  `json:"periods"`
	Counted Counted  `json:"counted"`
	Summary Compared `json:"summary"`
	// Open and Overdue are actions, of now and not of the period.
	OpenActions    int           `json:"openActions"`
	OverdueActions int           `json:"overdueActions"`
	Sites          []ComparedRow `json:"sites"`
	SitesAll       int           `json:"sitesAll"`
	// MostFailed are the questions that failed most often.
	MostFailed []QuestionRow `json:"mostFailed"`
}
