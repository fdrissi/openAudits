package model

// ApprovalKind is what an approval rule is about.
type ApprovalKind string

const (
	ApprovalKindAudits  ApprovalKind = "audits"
	ApprovalKindActions ApprovalKind = "actions"
)

// ApprovalRule says which audits, or fixes, wait for a yes and who gives it. Without departments and sites it is for
// every site, and without checklists for every checklist.
type ApprovalRule struct {
	Kind          ApprovalKind `json:"kind"`
	DepartmentIDs []string     `json:"departmentIds"`
	SiteIDs       []string     `json:"siteIds"`
	ChecklistIDs  []string     `json:"checklistIds"`
	ApproverID    string       `json:"approverId"`
	// StandInID is who decides when the approver did it. Without one it is the owner.
	StandInID string `json:"standInId"`
	// Signature means that an approval needs a signature.
	Signature bool `json:"signature"`
}

// SaveApprovalRule is what PUT /api/setup/approvals/{id} takes.
type SaveApprovalRule struct {
	ApprovalRule `tstype:",extends"`
	// Rev is one more than that of the rule as the form knows it, and 1 for a new one.
	Rev int `json:"rev"`
}

// ApprovalRow is one approval rule in the list.
type ApprovalRow struct {
	ID           string `json:"id"`
	Rev          int    `json:"rev"`
	Archived     bool   `json:"archived"`
	ApprovalRule `tstype:",extends"`
	ApproverName string `json:"approverName"`
	StandInName  string `json:"standInName"`
	// Fits says that the approver may approve everything that the rule is for, as they could when it was made.
	Fits bool `json:"fits"`
}

// ApprovalSetUp is what the page of the approval rules shows and what its form chooses from.
type ApprovalSetUp struct {
	Rules       []ApprovalRow `json:"rules"`
	Departments []PlaceChoice `json:"departments"`
	Sites       []PlaceChoice `json:"sites"`
	Checklists  []PlaceChoice `json:"checklists"`
	OwnerName   string        `json:"ownerName"`
	// Alone says that nobody but the owner may approve audits.
	Alone bool `json:"alone"`
}

// ApprovalCheck is what the form of a rule says about the rule as it is so far.
type ApprovalCheck struct {
	// People may approve everything that the rule is for, the owner first.
	People []ApprovalPerson `json:"people"`
	// Others are the rules that count instead of this one somewhere, and Counts says whether this one does anywhere.
	Others []string `json:"others"`
	Counts bool     `json:"counts"`
}

type ApprovalPerson struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner bool   `json:"owner"`
}

// Decision is what became of an audit that waited.
type Decision string

const (
	DecisionApproved Decision = "approved"
	DecisionSentBack Decision = "sent_back"
)

// Approval is about one time that an audit was finished and had to wait.
type Approval struct {
	// Round counts how often the audit was finished.
	Round int `json:"round"`
	// AskedName is who has to decide. It is empty when nobody may, and once it is decided.
	AskedName string `json:"askedName,omitempty"`
	// Signs means that an approval needs a signature.
	Signs    bool     `json:"signs,omitempty"`
	Decision Decision `json:"decision,omitempty"`
	ByName   string   `json:"byName,omitempty"`
	At       string   `json:"at,omitempty"`
	Comment  string   `json:"comment,omitempty"`
	// Signed is of whoever approved it.
	Signed *Signature `json:"signed,omitempty" tstype:"Signature"`
	// TimeZone is the one of the site, only for somebody with a link, who gets nothing else of the audit any more.
	TimeZone string `json:"timeZone,omitempty"`
}

// OwnApproval is about an audit of this person that waits for a decision or was sent back.
type OwnApproval struct {
	ID            string      `json:"id"`
	Status        AuditStatus `json:"status"`
	Round         int         `json:"round"`
	ChecklistName string      `json:"checklistName"`
	SiteName      string      `json:"siteName"`
	// May says that they decide about it themselves, as the owner when nobody else may.
	May bool `json:"may,omitempty"`
	// ByName and Comment are of whoever sent it back.
	ByName  string `json:"byName,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// Decide is what PUT /api/audits/{id}/approvals/{round} takes. Sending back needs a comment.
type Decide struct {
	Decision Decision `json:"decision"`
	Comment  string   `json:"comment"`
	// Signature is nil without one. The server says when it was signed.
	Signature *Signature `json:"signature,omitempty" tstype:"Signature"`
}

// ApproveOpened says what a link to approve an audit opens.
type ApproveOpened struct {
	AuditID string `json:"auditId"`
	// Decided is nil while the audit still waits. Otherwise it says who decided what and when, and nothing opens.
	Decided *Approval `json:"decided,omitempty" tstype:"Approval"`
}

// Version is an audit as it was when it was sent back.
type Version struct {
	Round  int    `json:"round"`
	ByName string `json:"byName"`
	At     string `json:"at"`
	// AuditorName and FinishedAt are of the version.
	AuditorName string `json:"auditorName"`
	FinishedAt  string `json:"finishedAt"`
	Comment     string `json:"comment"`
}

// Approving is what the page to approve an audit shows.
type Approving struct {
	Report AuditReport `json:"report"`
	// Own says that it is their own audit, and May that they may decide about it.
	Own bool `json:"own"`
	May bool `json:"may"`
	// Recipients is how many people get the report by email once it is approved.
	Recipients int       `json:"recipients"`
	Versions   []Version `json:"versions"`
}
