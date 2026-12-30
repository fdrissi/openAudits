package sheets

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// dayFormat is how Excel shows a Day. It reads the same in every country.
const dayFormat = "d mmm yyyy"

// percentFormat is the number of Excel's own format for a whole percent.
const percentFormat = 9

// Column is the heading of one, and how wide it is in Excel.
type Column struct {
	Heading string
	Width   float64
}

// Day is a cell with a date, as year-month-day. It can be empty.
type Day string

// Moment is a cell with a date and a time as they were filled in, such as 2027-01-12T14:20.
type Moment string

const momentLayout = "2006-01-02T15:04"

// Percent is a cell that Excel can count with: 87 is shown as 87% and is 0.87.
type Percent int

// Stream writes a file row by row, for the ones that are too long to be put together first. CSV goes out as it
// comes. An Excel file goes out at the end; until then it is in a temporary file once it is large. Only an Excel file
// can have more than one sheet.
type Stream struct {
	out io.Writer
	csv *csv.Writer

	file  *excelize.File
	sheet *excelize.StreamWriter
	row   int

	plain, heading, day, moment, percent, number int
}

// NewStream begins a file with its headings. Close has to follow in every case, also when Finish is not reached.
func NewStream(out io.Writer, kind Kind, sheet string, columns []Column) (*Stream, error) {
	s := &Stream{out: out}
	if kind == CSV {
		s.csv = newCSV(out, ',')
		headings := make([]string, len(columns))
		for i, column := range columns {
			headings[i] = column.Heading
		}
		return s, s.csv.Write(headings)
	}
	s.file = excelize.NewFile()
	err := s.styles()
	if err == nil {
		err = s.file.SetSheetName("Sheet1", sheet)
	}
	if err == nil {
		err = s.begin(sheet, columns)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Next begins another sheet of an Excel file. The one before gets no more rows.
func (s *Stream) Next(sheet string, columns []Column) error {
	if err := s.sheet.Flush(); err != nil {
		return err
	}
	if _, err := s.file.NewSheet(sheet); err != nil {
		return err
	}
	return s.begin(sheet, columns)
}

func (s *Stream) styles() error {
	var err error
	if s.plain, s.heading, err = textStyles(s.file); err != nil {
		return err
	}
	left := &excelize.Alignment{Horizontal: "left"}
	day, moment := dayFormat, dayFormat+" hh:mm"
	for _, style := range []struct {
		into *int
		as   excelize.Style
	}{
		{&s.day, excelize.Style{CustomNumFmt: &day, Alignment: left}}, {&s.moment, excelize.Style{CustomNumFmt: &moment, Alignment: left}},
		{&s.percent, excelize.Style{NumFmt: percentFormat}}, {&s.number, excelize.Style{}},
	} {
		if *style.into, err = s.file.NewStyle(&style.as); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stream) begin(name string, columns []Column) error {
	var err error
	if s.sheet, err = s.file.NewStreamWriter(name); err != nil {
		return err
	}
	s.row = 0
	for i, column := range columns {
		if err := s.sheet.SetColWidth(i+1, i+1, column.Width); err != nil {
			return err
		}
	}
	// The headings stay in sight.
	if err := s.sheet.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	cells := make([]any, len(columns))
	for i, column := range columns {
		cells[i] = excelize.Cell{StyleID: s.heading, Value: column.Heading}
	}
	return s.add(cells)
}

// Add writes a row of texts, days, moments, percents and numbers. A nil is an empty cell.
func (s *Stream) Add(row ...any) error {
	if s.csv != nil {
		cells := make([]string, len(row))
		for i, value := range row {
			cells[i] = written(value)
		}
		return s.csv.Write(cells)
	}
	cells := make([]any, len(row))
	for i, value := range row {
		var err error
		if cells[i], err = s.cell(value); err != nil {
			return err
		}
	}
	return s.add(cells)
}

// written is how a value stands in a CSV file. Only a text can be taken for a formula.
func written(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case Day:
		return string(value)
	case Moment:
		return strings.Replace(string(value), "T", " ", 1)
	case Percent:
		return strconv.Itoa(int(value)) + "%"
	case int:
		return strconv.Itoa(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return guarded(value.(string))
}

func (s *Stream) cell(value any) (any, error) {
	switch value := value.(type) {
	case nil:
		return nil, nil
	case Day:
		return timeCell(string(value), time.DateOnly, s.day)
	case Moment:
		return timeCell(string(value), momentLayout, s.moment)
	case Percent:
		return excelize.Cell{StyleID: s.percent, Value: float64(value) / 100}, nil
	case int, float64:
		return excelize.Cell{StyleID: s.number, Value: value}, nil
	}
	return textCell(value.(string), s.plain)
}

func timeCell(text, layout string, style int) (any, error) {
	if text == "" {
		return nil, nil
	}
	at, err := time.Parse(layout, text)
	if err != nil {
		return nil, fmt.Errorf("a time for a sheet: %w", err)
	}
	return excelize.Cell{StyleID: style, Value: at}, nil
}

func (s *Stream) add(cells []any) error {
	s.row++
	start, err := excelize.CoordinatesToCellName(1, s.row)
	if err != nil {
		return err
	}
	return s.sheet.SetRow(start, cells)
}

// Flush sends on the rows so far. It says too whether somebody still takes them.
func (s *Stream) Flush() error {
	if s.csv == nil {
		return nil
	}
	s.csv.Flush()
	return s.csv.Error()
}

// Finish writes what is left of the file.
func (s *Stream) Finish() error {
	if s.csv != nil {
		return s.Flush()
	}
	if err := s.sheet.Flush(); err != nil {
		return err
	}
	return s.file.Write(s.out)
}

// Close removes the temporary file.
func (s *Stream) Close() error {
	if s.file == nil {
		return nil
	}
	return s.file.Close()
}
