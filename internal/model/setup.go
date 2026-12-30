package model

// SetUp is what a company is set up with, apart from its sites. Each part has the archived ones too.
type SetUp struct {
	Departments   []DepartmentRow  `json:"departments"`
	Fixers        []FixerRow       `json:"fixers"`
	TagCategories []TagCategoryRow `json:"tagCategories"`
	Priorities    []PriorityRow    `json:"priorities"`
	ExtraFields   []ExtraFieldRow  `json:"extraFields"`
	ReportTags    []ReportTagRow   `json:"reportTags"`
	// Checklists are the ones that a rule can be about.
	Checklists []ChecklistChoice `json:"checklists"`
	Weekly     Weekly            `json:"weekly"`
}

// Weekly says whether every fixer gets an email about their open actions on Monday at 08:00.
type Weekly struct {
	On bool `json:"on"`
	// TimeZone is whose 08:00 that is.
	TimeZone string `json:"timeZone"`
}

// WeeklySwitch is what PUT /api/setup/weekly takes.
type WeeklySwitch struct {
	On bool `json:"on"`
}

type ChecklistChoice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// Archive is what PUT .../archived takes: whether to archive something or to bring it back.
type Archive struct {
	Archived bool `json:"archived"`
}

// ExtraTimeBy is who approves more time on an action.
type ExtraTimeBy string

const (
	ExtraTimeByAdmin   ExtraTimeBy = "admin"
	ExtraTimeByAuditor ExtraTimeBy = "auditor"
)

// DepartmentDetails is what PUT /api/setup/departments/{id} takes.
type DepartmentDetails struct {
	Name        string      `json:"name"`
	ShortName   string      `json:"shortName"`
	UsualStart  string      `json:"usualStart"`
	UsualFinish string      `json:"usualFinish"`
	ExtraTimeBy ExtraTimeBy `json:"extraTimeBy"`
	LogoID      string      `json:"logoId"`
	// FixerIDs are the fixers who work for this department only.
	FixerIDs []string `json:"fixerIds"`
}

type DepartmentRow struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived"`
	Sites    int    `json:"sites"`
	// Yours says that the person has access to every site in it, so that they can add one and change its fixers.
	Yours             bool `json:"yours"`
	DepartmentDetails `tstype:",extends"`
}

// FixerDetails is what PUT /api/setup/fixers/{id} takes. Name and email are only for somebody outside the company.
type FixerDetails struct {
	UserID           string   `json:"userId"`
	Name             string   `json:"name"`
	Email            string   `json:"email"`
	Cc               []string `json:"cc"`
	DepartmentID     string   `json:"departmentId"`
	ApprovalRequired bool     `json:"approvalRequired"`
	IsDefault        bool     `json:"isDefault"`
}

type FixerRow struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived"`
	// ShownName and ShownEmail are those of the person when it is one of the company.
	ShownName  string `json:"shownName"`
	ShownEmail string `json:"shownEmail"`
	// OpenActions is how many actions wait for this fixer.
	OpenActions  int `json:"openActions"`
	FixerDetails `tstype:",extends"`
}

// TagUse is what the tags of a category are for.
type TagUse string

const (
	TagUseSites   TagUse = "sites"
	TagUsePeople  TagUse = "people"
	TagUseReports TagUse = "reports"
)

type Tag struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// TagCategoryDetails is what PUT /api/setup/tags/{id} takes. A category that is not active is archived.
type TagCategoryDetails struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ShownOn     TagUse `json:"shownOn"`
	Active      bool   `json:"active"`
	Tags        []Tag  `json:"tags"`
}

type TagCategoryRow struct {
	ID                 string `json:"id"`
	TagCategoryDetails `tstype:",extends"`
}

// PriorityDetails is what PUT /api/setup/priorities/{id} takes.
type PriorityDetails struct {
	// ChecklistID is empty for every checklist. A checklist with priorities of its own uses only those.
	ChecklistID string `json:"checklistId"`
	Name        string `json:"name"`
	// DepartmentID is empty for every department.
	DepartmentID string         `json:"departmentId"`
	DueInDays    int            `json:"dueInDays"`
	Colour       PriorityColour `json:"colour"`
	IsDefault    bool           `json:"isDefault"`
}

type PriorityRow struct {
	ID              string `json:"id"`
	Archived        bool   `json:"archived"`
	PriorityDetails `tstype:",extends"`
}

// SiteDetails is what PUT /api/setup/sites/{id} takes.
type SiteDetails struct {
	Name         string   `json:"name"`
	DepartmentID string   `json:"departmentId"`
	Code         string   `json:"code"`
	Address      string   `json:"address"`
	Postcode     string   `json:"postcode"`
	TimeZone     string   `json:"timeZone"`
	Latitude     *float64 `json:"latitude" tstype:"number | null,required"`
	Longitude    *float64 `json:"longitude" tstype:"number | null,required"`
	// To, Cc and Bcc get every report of the site by email.
	To           []string `json:"to"`
	Cc           []string `json:"cc"`
	Bcc          []string `json:"bcc"`
	TagIDs       []string `json:"tagIds"`
	UsualFixerID string   `json:"usualFixerId"`
}

type SiteRow struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived"`
	// UsualAuditor did most of the finished audits here. It is empty when there are none, and then so are the others.
	UsualAuditor string `json:"usualAuditor"`
	LastDate     string `json:"lastDate"`
	LastScore    *int   `json:"lastScore" tstype:"number | null,required"`
	LastResult   Result `json:"lastResult"`
	SiteDetails  `tstype:",extends"`
}

// SiteList is one page of the sites that match.
type SiteList struct {
	Sites []SiteRow `json:"sites"`
	Total int       `json:"total"`
}

// Branding is what PUT /api/setup/branding takes.
type Branding struct {
	Name        string `json:"name"`
	LogoID      string `json:"logoId"`
	BrandColour string `json:"brandColour"`
}

// Logo is the answer to the picture of a logo.
type Logo struct {
	ID string `json:"id"`
}

type ImportKind string

const (
	ImportNew       ImportKind = "new"
	ImportChanged   ImportKind = "changed"
	ImportUnchanged ImportKind = "unchanged"
	ImportWrong     ImportKind = "wrong"
)

// ImportPreview says what an import would do. Nothing is saved yet.
type ImportPreview struct {
	// Plan stands for everything the import would do. Saving takes it, and does nothing when it is no longer the same.
	Plan      string `json:"plan"`
	New       int    `json:"new"`
	Changed   int    `json:"changed"`
	Unchanged int    `json:"unchanged"`
	Wrong     int    `json:"wrong"`
	// Rows has the first ones of each kind, without the unchanged ones.
	Rows []ImportRow `json:"rows"`
	// NewDepartments and NewTags are made along with the sites. The tags go in TagCategory.
	NewDepartments []string `json:"newDepartments"`
	NewTags        []string `json:"newTags"`
	TagCategory    string   `json:"tagCategory"`
	// Ignored are the headings that are not used.
	Ignored []string `json:"ignored"`
}

type ImportRow struct {
	// Row is the number of the row in the file.
	Row      int             `json:"row"`
	Kind     ImportKind      `json:"kind"`
	Name     string          `json:"name"`
	Code     string          `json:"code"`
	Changes  []ImportChange  `json:"changes"`
	Problems []ImportProblem `json:"problems"`
}

type ImportChange struct {
	Column string `json:"column"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type ImportProblem struct {
	Column string `json:"column"`
	Reason string `json:"reason"`
}

// ImportDone says how many sites an import added and changed.
type ImportDone struct {
	New     int `json:"new"`
	Changed int `json:"changed"`
}

// Start is what a company has of all that it needs before its first audit.
type Start struct {
	Company string `json:"company"`
	Sites   Some   `json:"sites"`
	// Checklists are the published ones, and Drafts is how many never were.
	Checklists Some `json:"checklists"`
	Drafts     int  `json:"drafts"`
	// Designs is how many checklists have a report design of their own.
	Designs int `json:"designs"`
	// People is how many can sign in.
	People     int  `json:"people"`
	MailServer bool `json:"mailServer"`
	// Recipients says whether a checklist or a site has somebody who gets its reports.
	Recipients bool `json:"recipients"`
	Fixers     Some `json:"fixers"`
}

// Some is how many there are, with the names of the first three.
type Some struct {
	Names []string `json:"names"`
	Count int      `json:"count"`
}

// PutAway is what PUT /api/setup/start takes.
type PutAway struct {
	Away bool `json:"away"`
}
