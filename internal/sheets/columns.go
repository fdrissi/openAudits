package sheets

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"
)

// Heading is one that an import knows.
type Heading struct {
	// Text is how the template has it, with " *" at the end when every row needs it.
	Text string
	// Also are other headings for the same thing, in small letters without spaces.
	Also []string
}

// Name is the heading without its mark.
func (h Heading) Name() string { return strings.TrimSuffix(h.Text, " *") }

// ReasonHeading is the column that a file of wrong rows has more. It is no surprise when it comes back.
const ReasonHeading = "What to change"

// Find returns the place of each heading in the file, or -1, and the headings that nobody knows.
func (t Table) Find(headings []Heading) (where []int, ignored []string, err error) {
	where = slices.Repeat([]int{-1}, len(headings))
	for place, text := range t.Rows[0].Cells {
		column := slices.IndexFunc(headings, func(h Heading) bool {
			return letters(text) == letters(h.Text) || slices.Contains(h.Also, letters(text))
		})
		switch {
		case text == "" || letters(text) == letters(ReasonHeading):
		case column < 0:
			ignored = append(ignored, text)
		case where[column] >= 0:
			return nil, nil, &Problem{"Two columns of this file are for " + headings[column].Name() + ". Keep one of them."}
		default:
			where[column] = place
		}
	}
	return where, ignored, nil
}

// letters leaves only what counts in a heading.
func letters(heading string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, heading)
}

// Wrong is a row of a file with what to change in it.
type Wrong struct {
	Row    Row
	Reason string
}

// Corrected makes a file of the same kind with only the wrong rows, and what to change at the end of each. cell gives
// the text of a cell.
func (t Table) Corrected(sheet string, wrong []Wrong, cell func(row Row, place int) string) ([]byte, error) {
	var kept []int
	var headings []string
	for i, text := range t.Rows[0].Cells {
		if letters(text) != letters(ReasonHeading) {
			kept, headings = append(kept, i), append(headings, text)
		}
	}
	rows := [][]string{append(headings, ReasonHeading)}
	for _, w := range wrong {
		var cells []string
		for _, i := range kept {
			cells = append(cells, cell(w.Row, i))
		}
		rows = append(rows, append(cells, w.Reason))
	}
	return Write(t.Kind, t.Comma, sheet, rows)
}

// Date returns the day of a cell that Excel keeps as a date, as year-month-day.
func (t Table) Date(row Row, column int) (string, bool) {
	at, _, ok := t.moment(row, column)
	return at.Format(time.DateOnly), ok && at.Year() >= 2000 && at.Year() < 10_000
}

// Clock returns the time of a cell that Excel keeps as a time of the day, such as 07:30.
func (t Table) Clock(row Row, column int) (string, bool) {
	at, days, ok := t.moment(row, column)
	return at.Round(time.Minute).Format("15:04"), ok && days < 1
}

// moment reads the days that Excel counts for a date or a time. A number that looks the same without its format is
// only a number.
func (t Table) moment(row Row, column int) (at time.Time, days float64, ok bool) {
	raw := row.RawCell(column)
	days, err := strconv.ParseFloat(raw, 64)
	if t.Kind != Excel || err != nil || math.IsNaN(days) || math.IsInf(days, 0) || raw == row.Cell(column) {
		return at, days, false
	}
	at, err = excelize.ExcelDateToTime(days, t.from1904)
	return at, days, err == nil
}
