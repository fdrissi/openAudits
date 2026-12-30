package model

// Frequency is how often a schedule comes round.
type Frequency string

const (
	FrequencyDaily     Frequency = "daily"
	FrequencyWeekly    Frequency = "weekly"
	FrequencyMonthly   Frequency = "monthly"
	FrequencyQuarterly Frequency = "quarterly"
	FrequencyYearly    Frequency = "yearly"
	// FrequencyCustom is every so many days, weeks or months.
	FrequencyCustom Frequency = "custom"
)

type RuleUnit string

const (
	RuleUnitDays   RuleUnit = "days"
	RuleUnitWeeks  RuleUnit = "weeks"
	RuleUnitMonths RuleUnit = "months"
)

// MonthDay is how a rule that goes by months picks its day.
type MonthDay string

const (
	MonthDayNumber  MonthDay = "day"
	MonthDayLast    MonthDay = "last"
	MonthDayWeekday MonthDay = "weekday"
)

type Ends string

const (
	EndsNever Ends = "never"
	EndsCount Ends = "count"
	EndsDate  Ends = "date"
)

// Rule says on which days a schedule falls. Only the parts that belong to its frequency count.
type Rule struct {
	Frequency Frequency `json:"frequency"`
	// Every and Unit are for a custom one.
	Every int      `json:"every"`
	Unit  RuleUnit `json:"unit"`
	// Weekdays are for one that goes by weeks: 1 is Monday and 7 is Sunday.
	Weekdays []int `json:"weekdays"`
	// The rest is for one that goes by months. Day is 1 to 31, and a month that is shorter has it on its last day.
	MonthDay MonthDay `json:"monthDay"`
	Day      int      `json:"day"`
	// Week is which of the weekdays in the month: 1 to 4, or 5 for the last one.
	Week    int `json:"week"`
	Weekday int `json:"weekday"`
	// Start is the first day that can be one of the rule. Steps of more than one day, week or month count from it.
	Start string `json:"start"`
	Ends  Ends   `json:"ends"`
	Times int    `json:"times"`
	// Until is the last day that can be one of the rule.
	Until string `json:"until"`
}

// WarnUnit is what the time before an audit is due counts in.
type WarnUnit string

const (
	WarnUnitHours WarnUnit = "hours"
	WarnUnitDays  WarnUnit = "days"
)

// ScheduleDetails is everything a person fills in for a schedule.
type ScheduleDetails struct {
	Title       string   `json:"title"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	ChecklistID string   `json:"checklistId"`
	SiteIDs     []string `json:"siteIds"`
	PeopleIDs   []string `json:"peopleIds"`
	Rule        Rule     `json:"rule"`
	// StartTime and FinishBy are times of the day at the site, such as 08:00. StartTime can be empty.
	StartTime string `json:"startTime"`
	FinishBy  string `json:"finishBy"`
	// The number and the unit count only while Warns is on, and so on for the others below.
	Warns      bool     `json:"warns"`
	WarnNumber int      `json:"warnNumber"`
	WarnUnit   WarnUnit `json:"warnUnit"`
	Notifies   bool     `json:"notifies"`
	Notify     string   `json:"notify"`
	Locks      bool     `json:"locks"`
	Swaps      bool     `json:"swaps"`
	Early      bool     `json:"early"`
	EarlyDays  int      `json:"earlyDays"`
	EarlyHours int      `json:"earlyHours"`
}

// ScheduleChange is what PUT /api/schedules/{id} takes. From is the day a change counts from. A new one has none.
type ScheduleChange struct {
	ScheduleDetails `tstype:",extends"`
	From            string `json:"from"`
	Rev             int    `json:"rev"`
}

// ScheduleStop is what PUT /api/schedules/{id}/stopped takes. From is the first day without audits.
type ScheduleStop struct {
	From string `json:"from"`
	Rev  int    `json:"rev"`
}

// ScheduleView is one schedule as it is from its last change on.
type ScheduleView struct {
	ID              string `json:"id"`
	Rev             int    `json:"rev"`
	ScheduleDetails `tstype:",extends"`
	StoppedFrom     string `json:"stoppedFrom"`
	// Gone names what was chosen and is archived, or cannot do audits any more, by id.
	Gone map[string]string `json:"gone"`
	// OtherSites is how many sites it has besides that the person has no access to. With one of those they can't change it.
	OtherSites int `json:"otherSites"`
}

// ScheduleProblem is why a schedule makes fewer audits than it says, or none.
type ScheduleProblem string

const (
	ScheduleProblemNone ScheduleProblem = ""
	// These three stop all of it.
	ScheduleProblemChecklist ScheduleProblem = "checklist"
	ScheduleProblemSites     ScheduleProblem = "sites"
	ScheduleProblemPeople    ScheduleProblem = "people"
	// ScheduleProblemSite is for some of the sites, and ScheduleProblemPerson for some of the people.
	ScheduleProblemSite   ScheduleProblem = "site"
	ScheduleProblemPerson ScheduleProblem = "person"
)

// ScheduleRow is one schedule in the list.
type ScheduleRow struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Category      string `json:"category"`
	ChecklistName string `json:"checklistName"`
	// SiteName and PersonName are the first ones by name.
	SiteName    string `json:"siteName"`
	Sites       int    `json:"sites"`
	PersonName  string `json:"personName"`
	People      int    `json:"people"`
	Rule        Rule   `json:"rule"`
	FinishBy    string `json:"finishBy"`
	StoppedFrom string `json:"stoppedFrom"`
	// Next is the next day with an audit that nobody has started, if there is one.
	Next    string          `json:"next"`
	Problem ScheduleProblem `json:"problem"`
}

// ScheduleList is one page of the schedules that match, by title, with how many match in all.
type ScheduleList struct {
	Schedules []ScheduleRow `json:"schedules"`
	Total     int           `json:"total"`
}

// ScheduleChoices is what the form offers besides what every phone has.
type ScheduleChoices struct {
	Titles     []string      `json:"titles"`
	Categories []string      `json:"categories"`
	SiteTags   []ScheduleTag `json:"siteTags"`
	PeopleTags []ScheduleTag `json:"peopleTags"`
}

// ScheduleTag is a tag with the ids of the sites or the people that have it.
type ScheduleTag struct {
	Name string   `json:"name"`
	IDs  []string `json:"ids"`
}

// ScheduleLook is what the form shows before a schedule is saved, for the days that are planned already.
type ScheduleLook struct {
	// Clashes are audits of other schedules with the same checklist at the same site on the same day.
	Clashes []ScheduleClash `json:"clashes"`
	// Kept are the audits from the day of the change on that stay as they are.
	Kept []ScheduleKept `json:"kept"`
}

type ScheduleClash struct {
	SiteName string `json:"siteName"`
	Day      string `json:"day"`
	Title    string `json:"title"`
}

// ScheduleImport says what an import of schedules would do. Nothing is saved yet.
type ScheduleImport struct {
	// Plan stands for everything the import would do. Saving takes it, and does nothing when it is no longer the same.
	Plan string `json:"plan"`
	New  int    `json:"new"`
	// Unchanged are the ones that are there already.
	Unchanged int `json:"unchanged"`
	Wrong     int `json:"wrong"`
	// Rows are the new and the wrong ones.
	Rows []ScheduleImportRow `json:"rows"`
	// Ignored are the headings that an import does not know.
	Ignored []string `json:"ignored"`
}

type ScheduleImportRow struct {
	// Row is the number the row has in the file.
	Row           int             `json:"row"`
	Kind          ImportKind      `json:"kind"`
	Details       ScheduleDetails `json:"details"`
	ChecklistName string          `json:"checklistName"`
	SiteNames     []string        `json:"siteNames"`
	PeopleNames   []string        `json:"peopleNames"`
	Problems      []ImportProblem `json:"problems"`
	// Clashes are the first few of the schedules and other rows with the same audit, and ClashCount is all of them.
	Clashes    []ScheduleImportClash `json:"clashes"`
	ClashCount int                   `json:"clashCount"`
}

// ScheduleImportClash is the first day that both have.
type ScheduleImportClash struct {
	ScheduleClash `tstype:",extends"`
	// Row is the other row of the file, or 0 for a schedule that is there already.
	Row int `json:"row"`
}

type ScheduleKept struct {
	SiteName string          `json:"siteName"`
	Day      string          `json:"day"`
	State    OccurrenceState `json:"state"`
	// AssignedTo is who one that is planned was given to, by name.
	AssignedTo string `json:"assignedTo,omitempty"`
}

// OccurrenceState is how far one planned audit is. Late and missed are not here: they follow from the time.
type OccurrenceState string

const (
	OccurrencePlanned OccurrenceState = "planned"
	OccurrenceStarted OccurrenceState = "started"
	OccurrenceDone    OccurrenceState = "done"
	OccurrenceSkipped OccurrenceState = "skipped"
)

// Occurrence is one planned audit at one site on one day, as the phone of a person who can do it has it.
type Occurrence struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	ChecklistID   string `json:"checklistId"`
	ChecklistName string `json:"checklistName"`
	SiteID        string `json:"siteId"`
	SiteName      string `json:"siteName"`
	Day           string `json:"day"`
	StartTime     string `json:"startTime"`
	FinishBy      string `json:"finishBy"`
	// It can be started from OpensAt on, and until DueAt when Locks is on.
	OpensAt string          `json:"opensAt"`
	DueAt   string          `json:"dueAt"`
	Locks   bool            `json:"locks"`
	Swaps   bool            `json:"swaps,omitempty"`
	State   OccurrenceState `json:"state"`
	// AuditID is the audit that holds it, and StartedBy who does that one.
	AuditID   string `json:"auditId,omitempty"`
	StartedBy string `json:"startedBy,omitempty"`
	// AlsoStarted are the people who started it too, after that one.
	AlsoStarted []string `json:"alsoStarted,omitempty"`
	// Problem is ScheduleProblemChecklist or ScheduleProblemSite when that is archived now.
	Problem ScheduleProblem `json:"problem,omitempty"`
}

// OccurrenceView is one planned audit opened, with what the person who looks can do with it now.
type OccurrenceView struct {
	Occurrence `tstype:",extends"`
	// Rev counts the times that somebody gave it to a person, skipped it or took that back.
	Rev int `json:"rev"`
	// ScheduleID is only for those who may set up.
	ScheduleID string `json:"scheduleId,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
	// Approval and AskedName are as in WeekEntry.
	Approval  AuditStatus `json:"approval,omitempty"`
	AskedName string      `json:"askedName,omitempty"`
	// Late means that it was not done in time, as in WeekEntry.
	Late bool `json:"late,omitempty"`
	// AssignedTo is who it was given to, for this day only, and AssignedBy who did that.
	AssignedTo *NamedChoice `json:"assignedTo,omitempty"`
	AssignedBy string       `json:"assignedBy,omitempty"`
	SkippedBy  string       `json:"skippedBy,omitempty"`
	Reason     string       `json:"reason,omitempty"`
	// People are the ones of the schedule who can sign in.
	People []NamedChoice   `json:"people"`
	May    []OccurrenceMay `json:"may"`
}

// OccurrenceMay is one thing that a person can do with a planned audit.
type OccurrenceMay string

const (
	OccurrenceMayStart OccurrenceMay = "start"
	// OccurrenceMayHand is to give it to one of the People, and OccurrenceMayCover to anybody of the company.
	OccurrenceMayHand  OccurrenceMay = "hand"
	OccurrenceMayCover OccurrenceMay = "cover"
	// OccurrenceMayTakeBack is for who handed it over: it is theirs again.
	OccurrenceMayTakeBack OccurrenceMay = "take_back"
	// OccurrenceMayFree is to give it back to everybody of the schedule.
	OccurrenceMayFree OccurrenceMay = "free"
	OccurrenceMaySkip OccurrenceMay = "skip"
	OccurrenceMayUndo OccurrenceMay = "undo"
)

// OccurrencePerson is what PUT /api/occurrences/{id}/person takes. Without a person it is for everybody of the
// schedule again. Rev is one more than what the sender saw.
type OccurrencePerson struct {
	PersonID string `json:"personId"`
	Rev      int    `json:"rev"`
}

// OccurrenceSkip is what PUT /api/occurrences/{id}/skipped takes.
type OccurrenceSkip struct {
	Skipped bool   `json:"skipped"`
	Reason  string `json:"reason"`
	Rev     int    `json:"rev"`
}

// WeekState picks some of the planned audits of a week.
type WeekState string

const (
	WeekStateAll WeekState = ""
	// WeekStateLate is for the ones that should have been done by now, also when it is too late for them.
	WeekStateLate WeekState = "late"
	WeekStateDone WeekState = "done"
)

// ScheduleWeek is one page of the sites that have planned audits from a Monday to the Sunday after it.
type ScheduleWeek struct {
	From  string     `json:"from"`
	Sites []WeekSite `json:"sites"`
	// Total is how many sites match in all.
	Total int `json:"total"`
	// Until is the last day that is planned already.
	Until string `json:"until"`
}

// WeekSite is a site with its audits of the week, by day.
type WeekSite struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Today is the day it is there now.
	Today   string      `json:"today"`
	Entries []WeekEntry `json:"entries"`
}

type WeekEntry struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	ChecklistName string          `json:"checklistName"`
	Day           string          `json:"day"`
	FinishBy      string          `json:"finishBy"`
	State         OccurrenceState `json:"state"`
	// Late means that it was not done in time, whatever its state is. One that is planned and Locks is missed then.
	Late  bool `json:"late,omitempty"`
	Locks bool `json:"locks,omitempty"`
	// Who does it: one name once that is certain, or else the first two of the People who can.
	Who    []string `json:"who"`
	People int      `json:"people"`
	// AuditID is the audit that holds it.
	AuditID string `json:"auditId,omitempty"`
	// Approval is AuditStatusWaiting or AuditStatusSentBack while that audit is not approved, and AskedName who has to.
	Approval  AuditStatus `json:"approval,omitempty"`
	AskedName string      `json:"askedName,omitempty"`
}

// NextPlanned is one of the planned audits that are due next.
type NextPlanned struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	ChecklistName string `json:"checklistName"`
	SiteName      string `json:"siteName"`
	// Today is the day it is at the site now.
	Today    string          `json:"today"`
	Day      string          `json:"day"`
	FinishBy string          `json:"finishBy"`
	State    OccurrenceState `json:"state"`
	Who      []string        `json:"who"`
	People   int             `json:"people"`
}

// Apart is why an audit that was started from the schedule is not the one that counts there.
type Apart string

const (
	// ApartTaken means that somebody else started it first.
	ApartTaken Apart = "taken"
	// ApartGone means that the schedule changed and has no such audit any more.
	ApartGone    Apart = "gone"
	ApartSkipped Apart = "skipped"
	ApartEarly   Apart = "early"
	ApartLate    Apart = "late"
	// ApartNotYours means that it is for other people.
	ApartNotYours Apart = "not_yours"
)

// AuditPlan is what an audit has to do with the schedule.
type AuditPlan struct {
	OccurrenceID string `json:"occurrenceId,omitempty"`
	Title        string `json:"title,omitempty"`
	Day          string `json:"day,omitempty"`
	// Apart is empty for the audit that counts.
	Apart Apart `json:"apart,omitempty"`
	// StartedBy is who does the one that counts, when that is another audit.
	StartedBy   string   `json:"startedBy,omitempty"`
	AlsoStarted []string `json:"alsoStarted,omitempty"`
	// AssignedTo is who has it now, when that is why it is ApartNotYours.
	AssignedTo string `json:"assignedTo,omitempty"`
	// Reason is why it was skipped, for ApartSkipped.
	Reason string `json:"reason,omitempty"`
	// ClockOff is by how many minutes the clock of the phone was ahead, when that was more than 10. Less than 0 is behind.
	ClockOff int `json:"clockOff,omitempty"`
}
