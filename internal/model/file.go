package model

type FileKind string

const (
	FileKindPhoto      FileKind = "photo"
	FileKindAttachment FileKind = "attachment"
)

type MarkKind string

const (
	MarkKindPen   MarkKind = "pen"
	MarkKindArrow MarkKind = "arrow"
	MarkKindText  MarkKind = "text"
)

type MarkColour string

const (
	MarkColourRed    MarkColour = "red"
	MarkColourYellow MarkColour = "yellow"
	MarkColourWhite  MarkColour = "white"
	MarkColourBlack  MarkColour = "black"
)

// Mark is something drawn on a photo. Points are [x, y] in the photo's own pixels: the line of a pen, the two
// ends of an arrow, or the one place where Text stands.
type Mark struct {
	Kind   MarkKind    `json:"kind"`
	Colour MarkColour  `json:"colour"`
	Points [][]float64 `json:"points"`
	Text   string      `json:"text"`
}

// FileDetails is what PUT /api/files/{id} takes. The bytes go to PUT /api/files/{id}/content.
type FileDetails struct {
	AuditID    string `json:"auditId"`
	QuestionID string `json:"questionId"`
	// ActionID is of a photo that shows how an action was fixed. It has no audit and no question then.
	ActionID string   `json:"actionId,omitempty"`
	Kind     FileKind `json:"kind"`
	Name     string   `json:"name"`
	// Size and SHA256 are of the bytes that will be sent. They never change once those are stored.
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
	// Width and Height are of a photo, upright. They are 0 until somebody could open it.
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Marks   []Mark `json:"marks"`
	TakenAt string `json:"takenAt"`
	Rev     int    `json:"rev"`
}

// AuditFile is a photo or an attachment in a report.
type AuditFile struct {
	ID string `json:"id"`
	// Type is what the server found it to be, such as application/pdf. It is empty until the bytes are there.
	Type        string `json:"type"`
	FileDetails `tstype:",extends"`
}

// FileState is what the phone has of a file: the rev of its details and the SHA-256 of its bytes.
type FileState struct {
	Rev    int    `json:"rev"`
	SHA256 string `json:"sha256"`
}
