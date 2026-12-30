package model

type PhotoSize string

const (
	PhotoSizeSmall  PhotoSize = "small"
	PhotoSizeMedium PhotoSize = "medium"
	PhotoSizeLarge  PhotoSize = "large"
)

// ReportDesign is how the reports of a checklist look. A report keeps the one it was finished with.
type ReportDesign struct {
	// LogoID is on the left. Without one the logo of the company or the department is there, with its name.
	LogoID string `json:"logoId"`
	// RightLogoID is of a client or a partner. It can be empty.
	RightLogoID string `json:"rightLogoId"`
	// Title is empty for the name of the checklist.
	Title           string `json:"title"`
	Description     string `json:"description"`
	Usage           string `json:"usage"`
	Confidentiality string `json:"confidentiality"`
	// Sections is the score of each section.
	Sections bool `json:"sections"`
	// Failures has the failed questions at the top, with notes and photos.
	Failures  bool      `json:"failures"`
	Answers   bool      `json:"answers"`
	Photos    bool      `json:"photos"`
	PhotoSize PhotoSize `json:"photoSize"`
	Actions   bool      `json:"actions"`
	Signature bool      `json:"signature"`
	// Tags has the codes of its tags after a question.
	Tags bool `json:"tags"`
}

// ChecklistDesign is the design of one checklist. A checklist without one has the usual look.
type ChecklistDesign struct {
	ChecklistID  string `json:"checklistId"`
	ReportDesign `tstype:",extends"`
}

type ChangeKind string

const (
	ChangeKindAuditor  ChangeKind = "auditor"
	ChangeKindInCharge ChangeKind = "in_charge"
	ChangeKindDate     ChangeKind = "date"
	// ChangeKindField is an extra field, by its label.
	ChangeKindField ChangeKind = "field"
	// ChangeKindDesign means that the report took over a newer design.
	ChangeKindDesign ChangeKind = "design"
)

// AuditChange is something that was changed after an audit was finished. Before and After are what was there, in words.
type AuditChange struct {
	Kind   ChangeKind `json:"kind"`
	Label  string     `json:"label,omitempty"`
	Before string     `json:"before,omitempty"`
	After  string     `json:"after,omitempty"`
	ByName string     `json:"byName"`
	At     string     `json:"at"`
}

// AuditFilter says which audits a list has. What is empty leaves nothing out.
type AuditFilter struct {
	// Search is for words in the names of the checklist, the site and the auditor.
	Search string `json:"search,omitempty"`
	// Days is for the last ones up to today at the site. From and To are days themselves, and both count.
	Days         int         `json:"days,omitempty"`
	From         string      `json:"from,omitempty"`
	To           string      `json:"to,omitempty"`
	DepartmentID string      `json:"departmentId,omitempty"`
	SiteID       string      `json:"siteId,omitempty"`
	ChecklistID  string      `json:"checklistId,omitempty"`
	AuditorID    string      `json:"auditorId,omitempty"`
	Status       AuditStatus `json:"status,omitempty"`
	// Result is only of audits that are finished or wait.
	Result AuditResult `json:"result,omitempty"`
	// Fields has what an extra field says, by the id of the field.
	Fields map[string]string `json:"fields,omitempty"`
	// Archived has the ones in the archive in place of the others.
	Archived bool `json:"archived,omitempty"`
}

type AuditResult string

const (
	AuditResultFailed    AuditResult = "failed"
	AuditResultNotFailed AuditResult = "not_failed"
)

// AuditChoices is what the audits that somebody sees can be filtered by.
type AuditChoices struct {
	Departments []NamedChoice `json:"departments"`
	Sites       []NamedChoice `json:"sites"`
	Checklists  []NamedChoice `json:"checklists"`
	Auditors    []NamedChoice `json:"auditors"`
	Fields      []FieldChoice `json:"fields"`
}

// AuditIDs is everything that a filter finds, newest first, up to a limit. Total is how many there are.
type AuditIDs struct {
	IDs   []string `json:"ids"`
	Total int      `json:"total"`
}

// ExportWhat says what the rows of an export are.
type ExportWhat string

const (
	// ExportWhatSummary has a row for each audit.
	ExportWhatSummary ExportWhat = "summary"
	// ExportWhatAnswers has a row for each question that was asked in each audit.
	ExportWhatAnswers ExportWhat = "answers"
)

// ExportSize is how long an export will be. Answers is the most it can be: a question that depends on an answer may
// not have been asked.
type ExportSize struct {
	Audits  int `json:"audits"`
	Answers int `json:"answers"`
}

// AuditEditing is what somebody can correct in an audit after it was finished, and what they can choose from.
type AuditEditing struct {
	ChecklistName string      `json:"checklistName"`
	SiteName      string      `json:"siteName"`
	Status        AuditStatus `json:"status"`
	// Decides says that this person may approve it or send it back.
	Decides  bool         `json:"decides"`
	Auditor  NamedChoice  `json:"auditor"`
	InCharge *NamedChoice `json:"inCharge,omitempty" tstype:"NamedChoice"`
	Date     string       `json:"date"`
	// LastDate is today at the site.
	LastDate string `json:"lastDate"`
	// Auditors may do audits like this one, and People is everybody.
	Auditors []NamedChoice `json:"auditors"`
	People   []NamedChoice `json:"people"`
	// Fields are the extra ones that this audit has.
	Fields []AuditField `json:"fields"`
	// Rev goes up with every correction.
	Rev int `json:"rev"`
	// Changes are the corrections so far, newest first.
	Changes []AuditChange `json:"changes"`
}

// EditAudit corrects an audit. Rev is what the person saw. InChargeID is empty for nobody.
type EditAudit struct {
	Rev        int    `json:"rev"`
	AuditorID  string `json:"auditorId"`
	InChargeID string `json:"inChargeId"`
	Date       string `json:"date"`
	// Fields has the values of the extra fields, by id. One that is not there stays as it is.
	Fields map[string]string `json:"fields,omitempty"`
}

// ArchiveAudits puts reports in the archive or brings them back.
type ArchiveAudits struct {
	IDs      []string `json:"ids"`
	Archived bool     `json:"archived"`
}

// LeftOut is an audit or a photo that something was not done for, and why.
type LeftOut struct {
	ID string `json:"id"`
	// Name is empty for one that is not there.
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ArchivedAudits is what came of ArchiveAudits.
type ArchivedAudits struct {
	Done    []string  `json:"done"`
	LeftOut []LeftOut `json:"leftOut"`
}

// AuditDeletion is what goes when an archived audit is deleted for good.
type AuditDeletion struct {
	ChecklistName string `json:"checklistName"`
	SiteName      string `json:"siteName"`
	Date          string `json:"date"`
	Photos        int    `json:"photos"`
	Actions       int    `json:"actions"`
}

// DeleteAudit deletes an audit for good. ChecklistName is what the owner typed.
type DeleteAudit struct {
	ChecklistName string `json:"checklistName"`
}

// ReportIDs are the reports that somebody chose in a list.
type ReportIDs struct {
	IDs []string `json:"ids"`
}

// ReportEmails is what goes out when reports are emailed again to their usual recipients.
type ReportEmails struct {
	Reports int `json:"reports"`
	Emails  int `json:"emails"`
	// People counts everybody once, also when they get several.
	People  int       `json:"people"`
	LeftOut []LeftOut `json:"leftOut"`
}

// ReportEmail is one report and the id that its email will have.
type ReportEmail struct {
	AuditID string `json:"auditId"`
	SendID  string `json:"sendId"`
}

type EmailAgain struct {
	Emails []ReportEmail `json:"emails"`
}

type DownloadKind string

const (
	// DownloadKindPDFs is a zip with the PDFs of several reports.
	DownloadKindPDFs DownloadKind = "pdfs"
	// DownloadKindExport is an export that is too large to wait for.
	DownloadKindExport DownloadKind = "export"
	// DownloadKindPhotos is a zip with photos, with what is drawn on them.
	DownloadKindPhotos DownloadKind = "photos"
)

// DownloadRequest is what PUT /api/downloads/{id} takes. A zip has the ids of its reports or photos, an export the
// other three.
type DownloadRequest struct {
	Kind   DownloadKind `json:"kind"`
	IDs    []string     `json:"ids,omitempty"`
	Filter *AuditFilter `json:"filter,omitempty" tstype:"AuditFilter"`
	What   ExportWhat   `json:"what,omitempty"`
	Type   string       `json:"type,omitempty" tstype:"'xlsx' | 'csv'"`
}

type DownloadStatus string

const (
	DownloadStatusWaiting DownloadStatus = "waiting"
	DownloadStatusReady   DownloadStatus = "ready"
	DownloadStatusFailed  DownloadStatus = "failed"
)

// Download is a file that a job makes for one person.
type Download struct {
	ID     string         `json:"id"`
	Kind   DownloadKind   `json:"kind"`
	What   ExportWhat     `json:"what,omitempty"`
	Status DownloadStatus `json:"status"`
	// Total is how many PDFs, audits or photos there are, and Done how many of them are ready.
	Total int `json:"total"`
	Done  int `json:"done"`
	// LeftOut are the ones that are not in the file.
	LeftOut []LeftOut `json:"leftOut"`
	// Problem says why there is no file.
	Problem string `json:"problem"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	// Until is when it goes away.
	Until     string `json:"until"`
	CreatedAt string `json:"createdAt"`
}
