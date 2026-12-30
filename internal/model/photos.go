package model

// PhotoRow is a photo of a finished or a waiting report, with what its question was answered.
type PhotoRow struct {
	ID            string      `json:"id"`
	AuditID       string      `json:"auditId"`
	Status        AuditStatus `json:"status"`
	Date          string      `json:"date"`
	SiteID        string      `json:"siteId"`
	SiteName      string      `json:"siteName"`
	ChecklistName string      `json:"checklistName"`
	AuditorName   string      `json:"auditorName"`
	// Question is the key of its question in the list.
	Question string    `json:"question"`
	Value    any       `json:"value" tstype:"string | number | null"`
	Comment  string    `json:"comment"`
	How      AnswerHow `json:"how"`
	Width    int       `json:"width"`
	Height   int       `json:"height"`
	Marks    []Mark    `json:"marks"`
}

// PhotoList is a page of photos, newest day first, and on a day by site.
type PhotoList struct {
	Photos []PhotoRow `json:"photos"`
	// Questions are the ones of these photos, as they were worded then.
	Questions map[string]Question `json:"questions"`
	Total     int                 `json:"total"`
	// Limited says that there can be more which this person may not see.
	Limited bool `json:"limited"`
}

// PhotoIDs are the photos of a list, up to as many as can be downloaded at once.
type PhotoIDs struct {
	IDs []string `json:"ids"`
}
