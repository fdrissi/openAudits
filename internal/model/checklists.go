package model

// Draft is a checklist as it is being changed. Without changes it holds what was published last.
type Draft struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Content Content `json:"content"`
	// Rev goes up with every save. 0 is a checklist that was not changed since it was made or published.
	Rev int `json:"rev"`
	// ChangedBy and ChangedAt say who saved it last. They are empty for rev 0.
	ChangedBy string `json:"changedBy"`
	ChangedAt string `json:"changedAt"`
	// Published is null for a checklist that nobody can use yet.
	Published *PublishedVersion `json:"published" tstype:"PublishedVersion | null,required"`
}

// PublishedVersion is what the phones use. Rev is the state of the draft that it was made of.
type PublishedVersion struct {
	Number      int    `json:"number"`
	PublishedAt string `json:"publishedAt"`
	Rev         int    `json:"rev"`
}

// SaveDraft holds the whole content, and the rev that the page started from.
type SaveDraft struct {
	Content Content `json:"content"`
	Rev     int     `json:"rev"`
}

type SavedDraft struct {
	Rev int `json:"rev"`
}

// Publish names the state of the draft that the page shows.
type Publish struct {
	Rev int `json:"rev"`
}

// Published says which version the phones use now. New is false when nothing had changed since that one.
type Published struct {
	PublishedVersion `tstype:",extends"`
	New              bool `json:"new"`
}

// NewChecklist makes a checklist. At most one of the others says what is in it. Without one it is empty.
type NewChecklist struct {
	// Name can be left out for a copy, which is then called "Copy of" the other one.
	Name string `json:"name"`
	// CopyOf is the id of another checklist.
	CopyOf string `json:"copyOf,omitempty"`
	// Starter is the id of a ready-made one.
	Starter string         `json:"starter,omitempty"`
	File    *ChecklistFile `json:"file,omitempty" tstype:"ChecklistFile"`
}

// ChecklistFile is a list of questions as Excel, CSV or Word.
type ChecklistFile struct {
	// Content is the file in base64, and SHA256 what it has to add up to.
	Content []byte `json:"content" tstype:"string"`
	SHA256  string `json:"sha256"`
	// Answers is a ready set or an answer type, for the questions that the file has none for.
	Answers string `json:"answers"`
}

// FilePreview says what a file would become. Nothing of it is kept.
type FilePreview struct {
	// NewName is the name to propose, made from that of the file.
	NewName   string `json:"newName"`
	Sections  int    `json:"sections"`
	Questions int    `json:"questions"`
	// Plain is how many of the questions have no answer type in the file.
	Plain   int       `json:"plain"`
	LeftOut int       `json:"leftOut"`
	ToCheck int       `json:"toCheck"`
	Rows    []FileRow `json:"rows"`
	// Ignored are the headings that are not used.
	Ignored []string `json:"ignored"`
	// Counted says what the numbers of the rows are.
	Counted FileUnit `json:"counted"`
}

type FileUnit string

const (
	FileUnitRow  FileUnit = "row"
	FileUnitLine FileUnit = "line"
)

type FileRowKind string

const (
	FileRowSection  FileRowKind = "section"
	FileRowGroup    FileRowKind = "group"
	FileRowQuestion FileRowKind = "question"
	FileRowLeftOut  FileRowKind = "leftOut"
	// FileRowAnswers is a row of the second sheet. Only those with something to check are listed.
	FileRowAnswers FileRowKind = "answers"
)

// FileRow is a row of a sheet, or a line of a Word file.
type FileRow struct {
	Number int         `json:"number"`
	Kind   FileRowKind `json:"kind"`
	Text   string      `json:"text"`
	// Place is the section and the group that a question is in.
	Place string `json:"place"`
	// Plain is a question without an answer type in the file. It gets the one that is picked for all of them.
	Plain bool `json:"plain,omitempty"`
	// Type and Answers say how a question is answered.
	Type     QuestionType    `json:"type,omitempty"`
	Answers  []string        `json:"answers,omitempty"`
	Problems []ImportProblem `json:"problems"`
}

// Starter is a ready-made checklist, with what it asks.
type Starter struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`
	// NewName is the name to propose: that of the starter, or with a number behind it when it is taken.
	NewName   string           `json:"newName"`
	Questions int              `json:"questions"`
	Sections  []StarterSection `json:"sections"`
}

type StarterSection struct {
	Name      string   `json:"name"`
	Questions []string `json:"questions"`
}

// ChecklistName is the new name of a checklist.
type ChecklistName struct {
	Name string `json:"name"`
}

// ArchiveChecklist archives a checklist or brings it back, with another name when its own is taken.
type ArchiveChecklist struct {
	Archived bool   `json:"archived"`
	Name     string `json:"name,omitempty"`
}

// ChecklistRow is a checklist in the list of the people who make them.
type ChecklistRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Published bool   `json:"published"`
	// Changed says that there are changes which are not published yet.
	Changed  bool `json:"changed"`
	Archived bool `json:"archived"`
	// Questions counts the active ones.
	Questions int `json:"questions"`
	// Sites is at how many sites an audit was made with it.
	Sites int `json:"sites"`
	// ChangedBy is empty when nobody changed it since it was made.
	ChangedBy string `json:"changedBy"`
	ChangedAt string `json:"changedAt"`
}

// Fault is something to put right before a checklist can be published, and the place of it. The ids are empty when
// it belongs to nothing smaller.
type Fault struct {
	SectionID  string `json:"sectionId"`
	QuestionID string `json:"questionId"`
	AnswerID   string `json:"answerId"`
	Field      string `json:"field"`
	Message    string `json:"message"`
}
