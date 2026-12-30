package model

import "encoding/json"

// ErrorResponse is the one shape of every refused request.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields"`
	// Missing comes only with the code "missing".
	Missing *Missing `json:"missing,omitempty"`
	// Faults come only with the code "not_ready", of a checklist that cannot be published yet.
	Faults []Fault `json:"faults,omitempty"`
	// Action comes only with the code "action_changed": the action as it is now.
	Action *ActionDetail `json:"action,omitempty"`
	// Decided comes only with the code "decided": who approved the audit or sent it back, and when.
	Decided *Approval `json:"decided,omitempty"`
	// Editing comes only with the code "audit_edited": the details of the audit as they are now.
	Editing *AuditEditing `json:"editing,omitempty"`
	// PersonID comes only with the code "access_ended", after the right password. It says whose work a phone may
	// still have.
	PersonID string `json:"personId,omitempty"`
}

type SignIn struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Me is the person who is signed in.
type Me struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	JobTitle  string `json:"jobTitle"`
	ShortName string `json:"shortName"`
	TimeZone  string `json:"timeZone"`
	IsOwner   bool   `json:"isOwner"`
	// Signature is filled in when signing off, as strokes. There are none when nothing is saved.
	Signature    [][][]float64 `json:"signature"`
	PhotoQuality PhotoQuality  `json:"photoQuality"`
	// StartPutAway takes the first steps out of the menu.
	StartPutAway bool `json:"startPutAway"`
	// May is everything that this person may do.
	May []May `json:"may"`
	// NewPassword means that somebody else chose the password. Until the person chose one, nothing else works.
	NewPassword bool `json:"newPassword"`
}

// PhotoQuality is how large a phone keeps and sends its photos.
type PhotoQuality string

const (
	PhotoQualitySmall    PhotoQuality = "small"
	PhotoQualityStandard PhotoQuality = "standard"
	PhotoQualityFull     PhotoQuality = "full"
)

// Settings is what PUT /api/me takes: what a person sets for themselves.
type Settings struct {
	FirstName    string        `json:"firstName"`
	LastName     string        `json:"lastName"`
	TimeZone     string        `json:"timeZone"`
	Signature    [][][]float64 `json:"signature"`
	PhotoQuality PhotoQuality  `json:"photoQuality"`
}

// Bootstrap is what the app needs before any screen, and later to work with no signal.
type Bootstrap struct {
	Company    Company     `json:"company"`
	Sites      []Site      `json:"sites"`
	Checklists []Checklist `json:"checklists"`
	People     []Person    `json:"people"`
	// Departments has the ones in use, and the archived ones that still have a site.
	Departments []Department `json:"departments"`
	// Fixers has the ones in use.
	Fixers []Fixer `json:"fixers"`
	// Priorities has the ones in use, the shortest time first.
	Priorities []PriorityOption `json:"priorities"`
	// ExtraFields has the ones in use.
	ExtraFields []ExtraField `json:"extraFields"`
	// SiteRecipients and Deliveries say who gets a report by email and what it says.
	SiteRecipients []SiteRecipient `json:"siteRecipients"`
	Deliveries     []Delivery      `json:"deliveries"`
	// Designs has only the ones that somebody saved.
	Designs []ChecklistDesign `json:"designs"`
	// Occurrences are the planned audits this person can do, from a week back to two weeks ahead.
	Occurrences []Occurrence `json:"occurrences"`
	// Approvals has the audits of this person that wait for a decision, and the ones that were sent back.
	Approvals []OwnApproval `json:"approvals"`
	// Away has the audits of this person that were archived lately or deleted for good, for the phone to let go of.
	Away []string `json:"away"`
	// Messages are the ones for this person that show now or will.
	Messages []PhoneMessage `json:"messages"`
}

// Person is someone of the company who can do an audit or a fix.
type Person struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	JobTitle string `json:"jobTitle"`
	// NoAudits is for somebody who may not do audits, so that nobody plans one for them.
	NoAudits bool `json:"noAudits,omitempty"`
}

type Company struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"shortName"`
	UsualStart  string `json:"usualStart"`
	UsualFinish string `json:"usualFinish"`
	BrandColour string `json:"brandColour"`
	// LogoID is left out when there is none, as in the reports from before there were logos.
	LogoID string `json:"logoId,omitempty"`
}

// Department is a part of the company, or another company of the same owner. Its reports carry its own name and logo.
type Department struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"shortName"`
	UsualStart  string `json:"usualStart"`
	UsualFinish string `json:"usualFinish"`
	LogoID      string `json:"logoId"`
	Archived    bool   `json:"archived"`
}

// Fixer is who usually fixes things, as a phone needs it to fill in a new action.
type Fixer struct {
	ID string `json:"id"`
	// UserID is a person of the company. Without one it is somebody outside, with a name and an email.
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	// DepartmentID is empty for every department.
	DepartmentID string `json:"departmentId"`
	IsDefault    bool   `json:"isDefault"`
}

// PriorityOption is a priority as a phone needs it for a new action.
type PriorityOption struct {
	ID string `json:"id"`
	// Standard says which of the three from the start it is, if it is one of them.
	Standard        Priority `json:"standard,omitempty"`
	PriorityDetails `tstype:",extends"`
}

type Site struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Code      string   `json:"code"`
	Address   string   `json:"address"`
	Postcode  string   `json:"postcode"`
	Latitude  *float64 `json:"latitude" tstype:"number | null,required"`
	Longitude *float64 `json:"longitude" tstype:"number | null,required"`
	TimeZone  string   `json:"timeZone"`
	// Both are left out when there is none, and in a report.
	DepartmentID string `json:"departmentId,omitempty"`
	UsualFixerID string `json:"usualFixerId,omitempty"`
	// Elsewhere marks a site that the person has no access to. It is there for a planned audit of theirs only.
	Elsewhere bool `json:"elsewhere,omitempty"`
}

// NewSite is what PUT /api/sites/{id} takes, from an auditor who is at a site that is not in the list yet.
type NewSite struct {
	Name    string `json:"name"`
	Code    string `json:"code"`
	Address string `json:"address"`
}

// Checklist is a checklist with its current version.
type Checklist struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	VersionID   string          `json:"versionId"`
	Number      int             `json:"number"`
	PublishedAt string          `json:"publishedAt"`
	Content     json.RawMessage `json:"content" tstype:"Content"`
	// Elsewhere is as for a site.
	Elsewhere bool `json:"elsewhere,omitempty"`
}
