package model

// May is something a person may do. The first ones are permissions that a role gives. The last three say where: they are
// worked out for the person who is signed in, and no role has them by name.
type May string

const (
	MayDoAudits       May = "do_audits"
	MayRemoveAudits   May = "remove_audits"
	MaySetUp          May = "set_up"
	MayManagePeople   May = "manage_people"
	MaySeeResults     May = "see_results"
	MaySeeAllActions  May = "see_all_actions"
	MayApproveActions May = "approve_actions"
	MayApproveAudits  May = "approve_audits"
	// MayEverywhere is for what belongs to the whole company, such as its branding: everything is covered.
	MayEverywhere May = "everywhere"
	// MayAddSites means that a site that is not there yet would be covered too.
	MayAddSites May = "add_sites"
	// MayAddChecklists is the same for a checklist.
	MayAddChecklists May = "add_checklists"
)

// Permissions are the ones that a rule can give, in the order that the forms have.
var Permissions = []May{MayDoAudits, MayRemoveAudits, MaySetUp, MayManagePeople, MaySeeResults, MaySeeAllActions, MayApproveActions, MayApproveAudits}

// Part is one of the three parts of the app.
type Part string

const (
	PartApp     Part = "app"
	PartWeb     Part = "web"
	PartResults Part = "results"
)

// Parts are all of them, in the order that the forms have.
var Parts = []Part{PartApp, PartWeb, PartResults}

type RuleKind string

const (
	RuleKindPlaces      RuleKind = "places"
	RuleKindParts       RuleKind = "parts"
	RuleKindPermissions RuleKind = "permissions"
)

// AccessRule is what one rule covers. Only the lists of its kind have something in them.
type AccessRule struct {
	Kind          RuleKind `json:"kind"`
	Parts         []Part   `json:"parts"`
	Permissions   []May    `json:"permissions"`
	DepartmentIDs []string `json:"departmentIds"`
	SiteIDs       []string `json:"siteIds"`
	ChecklistIDs  []string `json:"checklistIds"`
}

// Access is what a person has: the rules of their role, and what narrows them for this person.
type Access struct {
	Owner bool `json:"owner"`
	// Parts are the ones that the person uses.
	Parts []Part `json:"parts"`
	// KeepsAudits means that the person cannot delete audits.
	KeepsAudits bool `json:"keepsAudits"`
	// SiteIDs and ChecklistIDs are all that the role covers when they are empty.
	SiteIDs      []string     `json:"siteIds"`
	ChecklistIDs []string     `json:"checklistIds"`
	Rules        []AccessRule `json:"rules"`
}
