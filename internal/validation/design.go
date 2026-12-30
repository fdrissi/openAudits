package validation

import (
	"slices"
	"unicode/utf8"

	"audit/internal/model"
)

// The limits of the texts of a report design. web/src/design.ts holds the same rules, and the cases in testdata keep the
// two equal.
const (
	MaxTitle      = 200
	MaxDesignText = 2_000
)

// DesignProblems says what is wrong with a report design, by field.
func DesignProblems(d model.ReportDesign) map[string]string {
	problems := map[string]string{}
	if utf8.RuneCountInString(d.Title) > MaxTitle {
		problems["title"] = "The title is too long. Use up to 200 characters."
	}
	for field, text := range map[string]string{"description": d.Description, "usage": d.Usage, "confidentiality": d.Confidentiality} {
		if utf8.RuneCountInString(text) > MaxDesignText {
			problems[field] = "This text is too long. Use up to 2,000 characters."
		}
	}
	if !slices.Contains([]model.PhotoSize{model.PhotoSizeSmall, model.PhotoSizeMedium, model.PhotoSizeLarge}, d.PhotoSize) {
		problems["photoSize"] = "Choose small, medium or large."
	}
	return problems
}
