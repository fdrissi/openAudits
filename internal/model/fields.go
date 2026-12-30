package model

type FieldType string

const (
	FieldTypeText   FieldType = "text"
	FieldTypeNumber FieldType = "number"
	FieldTypeEmail  FieldType = "email"
	FieldTypeList   FieldType = "list"
)

// ExtraFieldDetails is what PUT /api/setup/fields/{id} takes: something about an audit that people fill in when it starts.
type ExtraFieldDetails struct {
	// ChecklistID is empty for every checklist, and DepartmentID for every department.
	ChecklistID  string `json:"checklistId"`
	DepartmentID string `json:"departmentId"`
	// Name tells it from the others, and Label is what people see.
	Name  string    `json:"name"`
	Label string    `json:"label"`
	Type  FieldType `json:"type"`
	// Choices are only for a list.
	Choices []string `json:"choices"`
	// InList shows it in the list of audits, and as a filter on Reports.
	InList   bool `json:"inList"`
	Required bool `json:"required"`
}

// ExtraField is one in use, as a phone needs it. Version says which label, type and choices it is about.
type ExtraField struct {
	ID                string `json:"id"`
	Version           int    `json:"version"`
	ExtraFieldDetails `tstype:",extends"`
}

type ExtraFieldRow struct {
	Archived   bool `json:"archived"`
	ExtraField `tstype:",extends"`
}

// FieldValue is what somebody filled in. Version is the one that the phone showed.
type FieldValue struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Value   string `json:"value"`
	// Refused is only in an answer. It says why the value was not kept.
	Refused string `json:"refused,omitempty"`
}

// AuditField is an extra field of one audit, with its label as it was. An empty value was not filled in.
type AuditField struct {
	FieldValue `tstype:",extends"`
	Label      string    `json:"label"`
	Type       FieldType `json:"type"`
	Choices    []string  `json:"choices,omitempty"`
}

// RowField is one in a list.
type RowField struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// FieldChoice is an extra field that the audits can be filtered by. Choices are all that a list ever had.
type FieldChoice struct {
	ID string `json:"id"`
	// ChecklistID is empty for every checklist.
	ChecklistID string    `json:"checklistId"`
	Label       string    `json:"label"`
	Type        FieldType `json:"type"`
	Choices     []string  `json:"choices"`
}

// ReportTagDetails is what PUT /api/setup/report-tags/{id} takes. The code cannot change after that.
type ReportTagDetails struct {
	// ChecklistID is empty for every checklist.
	ChecklistID string `json:"checklistId"`
	Code        string `json:"code"`
	Description string `json:"description"`
}

type ReportTagRow struct {
	ID               string `json:"id"`
	Archived         bool   `json:"archived"`
	ReportTagDetails `tstype:",extends"`
}
