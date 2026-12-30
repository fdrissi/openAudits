// Package sheets reads the rows of an Excel or CSV file that a person chose, and writes such files. What it reads can
// be anything, so it limits how much it opens. What it writes never runs as a formula.
package sheets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"audit/internal/packed"
)

const (
	// MaxSize is the largest file.
	MaxSize = 5_000_000
	// MaxRows is the most rows under the headings.
	MaxRows = 5_000
	// maxColumns and maxCell are far more than any list of ours has.
	maxColumns = 200
	maxCell    = 20_000
	// longest is how many characters Excel takes in one cell. What is longer would be cut off without a word.
	longest = 32_767
)

// limits are the most rows under the headings, and the most bytes in a cell.
type limits struct{ rows, cell int }

var usual = limits{MaxRows, maxCell}

// Problem is a file that cannot be read, in words for the person who chose it.
type Problem struct{ Reason string }

func (p *Problem) Error() string { return p.Reason }

// Kind is the kind of a file.
type Kind string

const (
	Excel Kind = "xlsx"
	CSV   Kind = "csv"
)

// Table is a sheet of a file.
type Table struct {
	Kind Kind
	// Comma separates the cells of a CSV file.
	Comma rune
	// from1904 is for a file whose days count from 1904, as old Macs did.
	from1904 bool
	// Rows leaves out the empty ones. The first has the headings.
	Rows []Row
}

type Row struct {
	// Number is the row as a spreadsheet counts it.
	Number int
	// Cells are as they look, and Raw has numbers with all their digits. Both are without the spaces around them.
	Cells, Raw []string
	// Full is Cells with those spaces.
	Full []string
}

var (
	// ErrOther is a file that is something else.
	ErrOther   = &Problem{"This is not an Excel or CSV file. Choose a file that ends in .xlsx or .csv."}
	errOld     = &Problem{"This is an old Excel file, or one with a password. Save it as an Excel workbook (.xlsx) without a password and choose that."}
	errMacros  = &Problem{"This Excel file has macros in it. Save it as an Excel workbook (.xlsx) and choose that."}
	errDamaged = &Problem{"This Excel file is damaged. Open it in Excel, save it again and choose the new file."}
	errLarge   = &Problem{"This file is too large. It can be up to 5 MB."}
	errPacked  = &Problem{"This Excel file holds too much. Keep only the sheet with the rows, and save it again."}
	errRows    = &Problem{"This file has too many rows. It can have up to 5,000 under the headings."}
	errEmpty   = &Problem{"This file has no rows."}
	errLong    = &Problem{"A text is longer than a cell of Excel can be. Choose CSV, or make the text shorter."}
	errCell    = &Problem{"A cell of this file has too much text in it."}
)

// Read reads the first sheet. It looks at the content only: the name of a file says nothing.
func Read(ctx context.Context, data []byte) (Table, error) {
	tables, err := read(ctx, data, func(names []string) ([]string, []limits) { return names[:1], []limits{usual} })
	if err != nil {
		return Table{}, err
	}
	return tables[0], nil
}

// Wanted is a sheet to look for by its name, with the most rows it can have under the headings.
type Wanted struct {
	Name string
	Rows int
}

// ReadNamed reads some sheets of a file. The first one is the first of the file when none has its name. Another one
// that is not there, as always in a CSV file, comes back without rows. A cell can hold as much as Excel allows.
func ReadNamed(ctx context.Context, data []byte, wanted ...Wanted) ([]Table, error) {
	return read(ctx, data, func(names []string) ([]string, []limits) {
		found, most := make([]string, len(wanted)), make([]limits, len(wanted))
		for i, want := range wanted {
			most[i] = limits{want.Rows, longest * utf8.UTFMax}
			at := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(strings.TrimSpace(name), want.Name) })
			if at >= 0 {
				found[i] = names[at]
			} else if i == 0 {
				found[i] = names[0]
			}
		}
		return found, most
	})
}

// read reads the sheets that choose picks from the names there are. An empty name is one to leave out.
func read(ctx context.Context, data []byte, choose func(names []string) ([]string, []limits)) ([]Table, error) {
	switch {
	case len(data) > MaxSize:
		return nil, errLarge
	case packed.Is(data):
		return readExcel(ctx, data, choose)
	case bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		return nil, errOld
	}
	names, most := choose([]string{""})
	first, err := readCSV(data, most[0])
	return append([]Table{first}, make([]Table, len(names)-1)...), err
}

func readExcel(ctx context.Context, data []byte, choose func(names []string) ([]string, []limits)) (tables []Table, err error) {
	// The library reads a file that somebody else made. If it trips over it, that is a damaged file.
	defer func() {
		if recover() != nil {
			tables, err = nil, errDamaged
		}
	}()
	if err := checkPacked(ctx, data); err != nil {
		return nil, err
	}
	// With equal limits nothing is written to a temporary folder.
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: packed.Most, UnzipXMLSizeLimit: packed.Most})
	if err != nil {
		return nil, errDamaged
	}
	defer file.Close()
	names := file.GetSheetList()
	if len(names) == 0 {
		return nil, errEmpty
	}
	chosen, most := choose(names)
	tables = make([]Table, len(chosen))
	for i, name := range chosen {
		if name == "" {
			continue
		}
		if tables[i], err = readSheet(ctx, file, name, most[i]); err != nil {
			return nil, err
		}
	}
	if len(tables[0].Rows) == 0 {
		return nil, errEmpty
	}
	return tables, nil
}

func readSheet(ctx context.Context, file *excelize.File, name string, most limits) (Table, error) {
	table := Table{Kind: Excel}
	if props, err := file.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		table.from1904 = *props.Date1904
	}
	shown, err := file.Rows(name)
	if err != nil {
		return Table{}, errDamaged
	}
	defer shown.Close()
	raw, err := file.Rows(name)
	if err != nil {
		return Table{}, errDamaged
	}
	defer raw.Close()
	for number := 1; shown.Next() && raw.Next(); number++ {
		if err := ctx.Err(); err != nil {
			return Table{}, err
		}
		cells, err := shown.Columns()
		if err != nil {
			return Table{}, errDamaged
		}
		values, err := raw.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return Table{}, errDamaged
		}
		if err := table.add(number, cells, values, most); err != nil {
			return Table{}, err
		}
	}
	if shown.Error() != nil {
		return Table{}, errDamaged
	}
	return table, nil
}

// checkPacked refuses an Excel file that would fill the memory, and a file that is something else.
func checkPacked(ctx context.Context, data []byte) error {
	kind, err := packed.Check(ctx, data)
	switch {
	case errors.Is(err, packed.ErrDamaged):
		return errDamaged
	case errors.Is(err, packed.ErrTooMuch):
		return errPacked
	case errors.Is(err, packed.ErrMacros):
		return errMacros
	case err == nil && kind != packed.Excel:
		return ErrOther
	}
	return err
}

func (t *Table) add(number int, cells, raw []string, most limits) error {
	row := Row{number, tidy(cells), tidy(raw), full(cells)}
	if len(row.Cells) == 0 && len(row.Raw) == 0 {
		return nil
	}
	if len(t.Rows) > most.rows {
		if most.rows == MaxRows {
			return errRows
		}
		return &Problem{fmt.Sprintf("A sheet of this file has more rows than there can be answers. It can have up to %d.", most.rows)}
	}
	for _, cell := range append(slices.Clone(row.Full), row.Raw...) {
		if len(cell) > most.cell {
			return errCell
		}
	}
	t.Rows = append(t.Rows, row)
	return nil
}

// Cell returns a cell as it looks. A row can be shorter than the headings.
func (r Row) Cell(column int) string { return at(r.Cells, column) }

// RawCell returns a cell with all the digits of a number.
func (r Row) RawCell(column int) string { return at(r.Raw, column) }

// FullCell returns a cell as it looks, with the spaces around it.
func (r Row) FullCell(column int) string { return at(r.Full, column) }

func at(cells []string, column int) string {
	if column < 0 || column >= len(cells) {
		return ""
	}
	return cells[column]
}

// tidy takes the spaces off the cells, and the empty cells off the end.
func tidy(cells []string) []string {
	cells = cells[:min(len(cells), maxColumns)]
	out := make([]string, len(cells))
	last := 0
	for i, cell := range cells {
		if out[i] = strings.TrimSpace(unguarded(cell)); out[i] != "" {
			last = i + 1
		}
	}
	return out[:last]
}

func full(cells []string) []string {
	out := make([]string, min(len(cells), maxColumns))
	for i := range out {
		out[i] = unguarded(cells[i])
	}
	return out
}

// starts are the characters that make a spreadsheet read a cell as a formula, also after a tab or a line end.
const starts = "=+-@"

func startsFormula(cell string) bool {
	cell = strings.TrimLeft(cell, " \t\r\n\v\f\u00a0")
	return cell != "" && strings.Contains(starts, cell[:1])
}

// guarded puts a ' before a cell of a CSV file that a spreadsheet would run.
func guarded(cell string) string {
	if startsFormula(cell) {
		return "'" + cell
	}
	return marked(cell)
}

// marked puts another ' before a text that would lose one of its own when it is read.
func marked(cell string) string {
	if strings.HasPrefix(cell, "'") && startsFormula(strings.TrimLeft(cell, "'")) {
		return "'" + cell
	}
	return cell
}

func unguarded(cell string) string {
	if rest, ok := strings.CutPrefix(cell, "'"); ok && startsFormula(strings.TrimLeft(rest, "'")) {
		return rest
	}
	return cell
}

// ReasonOf returns what to say about a file that cannot be read.
func ReasonOf(err error) (string, bool) {
	var problem *Problem
	if !errors.As(err, &problem) {
		return "", false
	}
	return problem.Reason, true
}
