package validation

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"audit/internal/model"
)

// MaxFieldValue is how long the value of an extra field can be.
const MaxFieldValue = 200

// plainNumber is a number as an answer to a question takes it too.
var plainNumber = regexp.MustCompile(`^(-?)0*(\d{1,15})(?:\.(\d{1,10}))?$`)

// FieldValue returns what is kept of the value that somebody filled in, or what is wrong with it. Nothing filled in is
// never wrong here. web/src/fields.ts holds the same rules, and the cases in testdata keep the two equal.
func FieldValue(kind model.FieldType, choices []string, value string) (kept, problem string) {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return "", ""
	}
	switch kind {
	case model.FieldTypeEmail:
		if !ValidAddress(value) {
			return "", "Type an email address, such as name@company.example."
		}
	case model.FieldTypeNumber:
		parts := plainNumber.FindStringSubmatch(strings.Replace(value, ",", ".", 1))
		if parts == nil {
			return "", "Type a number, such as 12 or 12.5."
		}
		sign, whole, rest := parts[1], parts[2], strings.TrimRight(parts[3], "0")
		if rest != "" {
			whole += "." + rest
		} else if whole == "0" {
			sign = ""
		}
		return sign + whole, ""
	case model.FieldTypeList:
		if !slices.Contains(choices, value) {
			return "", "Choose one from the list."
		}
	}
	if utf8.RuneCountInString(value) > MaxFieldValue {
		return "", "Use up to 200 characters."
	}
	return value, ""
}
