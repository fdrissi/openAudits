package model

// RoleType says what the form of a role starts with. It gives nothing by itself.
type RoleType string

const (
	RoleTypeAuditor RoleType = "auditor"
	RoleTypeAdmin   RoleType = "admin"
)

// PersonDetails is what the form of a person holds.
type PersonDetails struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	JobTitle  string `json:"jobTitle"`
	ShortName string `json:"shortName"`
	// RoleID is empty for the owner, who needs none.
	RoleID   string `json:"roleId"`
	TimeZone string `json:"timeZone"`
	// Parts are the ones that the person uses.
	Parts []Part `json:"parts"`
	// SiteIDs and ChecklistIDs are all that the role covers when they are empty.
	SiteIDs      []string `json:"siteIds"`
	ChecklistIDs []string `json:"checklistIds"`
	TagIDs       []string `json:"tagIds"`
	// Fixer means that the person can be given actions.
	Fixer       bool `json:"fixer"`
	KeepsAudits bool `json:"keepsAudits"`
	// NeedsApproval means that somebody has to approve every audit of the person, also when no rule asks for it.
	NeedsApproval bool `json:"needsApproval"`
}

// SavePerson is what PUT /api/people/{id} takes.
type SavePerson struct {
	PersonDetails `tstype:",extends"`
	// Rev is one more than that of the person as the form knows them, and 1 for a new one.
	Rev int `json:"rev"`
	// Password is a new password, which the person has to change when they sign in. Empty leaves the one there is.
	Password string `json:"password"`
	// Welcome sends a new person the welcome email with a link to choose a password.
	Welcome bool `json:"welcome"`
}

// PersonRow is one person in the list. Details, Rev and Link are there only when Yours is true.
type PersonRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	JobTitle string `json:"jobTitle"`
	Role     string `json:"role"`
	Owner    bool   `json:"owner"`
	Disabled bool   `json:"disabled"`
	// Me is the person who asks. They change their own details in Settings.
	Me bool `json:"me"`
	// Yours means that whoever asks may change this person: everything that the person may do is also theirs.
	Yours   bool           `json:"yours"`
	Rev     int            `json:"rev"`
	Details *PersonDetails `json:"details,omitempty" tstype:"PersonDetails"`
	Link    *LinkMail      `json:"link,omitempty" tstype:"LinkMail"`
}

// PeopleList is one page of the people that match.
type PeopleList struct {
	People []PersonRow `json:"people"`
	Total  int         `json:"total"`
}

type LinkKind string

const (
	LinkKindWelcome   LinkKind = "welcome"
	LinkKindForgotten LinkKind = "forgotten"
)

type LinkMailStatus string

const (
	LinkMailWaiting LinkMailStatus = "waiting"
	LinkMailSent    LinkMailStatus = "sent"
	LinkMailDropped LinkMailStatus = "dropped"
	LinkMailFailed  LinkMailStatus = "failed"
)

// LinkMail is the last email to a person with a link to choose a password.
type LinkMail struct {
	Kind   LinkKind       `json:"kind"`
	Status LinkMailStatus `json:"status"`
	Reason string         `json:"reason"`
	At     string         `json:"at"`
}

// PeopleSetUp is what the forms for people, roles and access rules choose from.
type PeopleSetUp struct {
	Roles []RoleRow `json:"roles"`
	Rules []RuleRow `json:"rules"`
	// These have the ones that whoever asks has access to, and all of them that a rule or a person of theirs names.
	Departments []PlaceChoice `json:"departments"`
	Sites       []PlaceChoice `json:"sites"`
	Checklists  []PlaceChoice `json:"checklists"`
	// TagCategories are those for people, also the archived ones.
	TagCategories []TagCategoryRow `json:"tagCategories"`
	// MailServer says whether an email arrives anywhere.
	MailServer bool `json:"mailServer"`
}

// PlaceChoice is a department, a site or a checklist to pick.
type PlaceChoice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
	// DepartmentID is the department of a site, and empty for anything else.
	DepartmentID string `json:"departmentId"`
}

// RoleDetails is what the form of a role holds.
type RoleDetails struct {
	Name        string   `json:"name"`
	Type        RoleType `json:"type"`
	Description string   `json:"description"`
	RuleIDs     []string `json:"ruleIds"`
}

// SaveRole is what PUT /api/roles/{id} takes. Rev is as in SavePerson.
type SaveRole struct {
	RoleDetails `tstype:",extends"`
	Rev         int `json:"rev"`
}

type RoleRow struct {
	ID          string `json:"id"`
	Rev         int    `json:"rev"`
	Archived    bool   `json:"archived"`
	RoleDetails `tstype:",extends"`
	// People is how many people have it, without the disabled ones.
	People int `json:"people"`
	// Yours means that whoever asks may change it: everything that it gives, and that people with it may do, is also theirs.
	Yours bool `json:"yours"`
}

// RuleDetails is what the form of an access rule holds.
type RuleDetails struct {
	Name       string `json:"name"`
	AccessRule `tstype:",extends"`
}

// SaveRule is what PUT /api/access-rules/{id} takes. Rev is as in SavePerson.
type SaveRule struct {
	RuleDetails `tstype:",extends"`
	Rev         int `json:"rev"`
}

type RuleRow struct {
	ID          string `json:"id"`
	Rev         int    `json:"rev"`
	Archived    bool   `json:"archived"`
	RuleDetails `tstype:",extends"`
	// People is how many people have it through a role, without the disabled ones.
	People int  `json:"people"`
	Yours  bool `json:"yours"`
}

// ArchiveRev is Archive for something that counts its changes.
type ArchiveRev struct {
	Archived bool `json:"archived"`
	Rev      int  `json:"rev"`
}

// OpenWork is what somebody still has when they are about to be disabled.
type OpenWork struct {
	// Audits are the planned ones that nobody else can do.
	Audits  int `json:"audits"`
	Actions int `json:"actions"`
	// Sites are the ones where they are the usual fixer.
	Sites Some `json:"sites"`
}

// DisablePerson is what PUT /api/people/{id}/disabled takes.
type DisablePerson struct {
	Disabled bool `json:"disabled"`
	Rev      int  `json:"rev"`
}

// HandOver is what PUT /api/owner takes: who is the owner from now on, and the password of the one who is it now.
type HandOver struct {
	PersonID string `json:"personId"`
	Password string `json:"password"`
}

// ChangePassword is what PUT /api/me/password takes.
type ChangePassword struct {
	Old      string `json:"old"`
	Password string `json:"password"`
}

// PasswordHelp says whether an email with a link can arrive.
type PasswordHelp struct {
	MailServer bool `json:"mailServer"`
}

// AskPassword is what POST /api/password/ask takes.
type AskPassword struct {
	Email string `json:"email"`
}

// PasswordToken is the secret part of a link.
type PasswordToken struct {
	Token string `json:"token"`
}

// PasswordLink says whose link it is.
type PasswordLink struct {
	Kind    LinkKind `json:"kind"`
	Name    string   `json:"name"`
	Email   string   `json:"email"`
	Company string   `json:"company"`
}

// NewPassword is what PUT /api/password takes.
type NewPassword struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}
