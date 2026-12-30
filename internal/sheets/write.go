package sheets

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"io"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

// asText is the number format of a cell that stays text, also after somebody edits it.
const asText = 49

// Sheet is one to write. The first row has the headings.
type Sheet struct {
	Name string
	Rows [][]string
	// Widths are those of the first columns, where the usual one is too narrow.
	Widths []float64
}

const usualWidth = 20

// Write makes a file of rows, the first with the headings. Every cell is text.
func Write(kind Kind, comma rune, sheet string, rows [][]string) ([]byte, error) {
	return WriteAll(kind, comma, Sheet{Name: sheet, Rows: rows})
}

// WriteAll makes a file of several sheets. A CSV file has only the first.
func WriteAll(kind Kind, comma rune, sheets ...Sheet) ([]byte, error) {
	if kind == CSV {
		return writeCSV(comma, sheets[0].Rows)
	}
	return writeExcel(sheets)
}

func writeCSV(comma rune, rows [][]string) ([]byte, error) {
	var out bytes.Buffer
	writer := newCSV(&out, comma)
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = guarded(cell)
		}
		if err := writer.Write(cells); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return out.Bytes(), writer.Error()
}

// newCSV begins a CSV file. Without the mark at its start Excel takes the letters for old ones.
func newCSV(out io.Writer, comma rune) *csv.Writer {
	buffered := bufio.NewWriter(out)
	buffered.WriteString("\ufeff")    // an error comes back from the first Flush too
	writer := csv.NewWriter(buffered) // takes over a buffer that is there
	writer.Comma, writer.UseCRLF = comma, true
	return writer
}

func writeExcel(sheets []Sheet) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	plain, heading, err := textStyles(file)
	if err != nil {
		return nil, err
	}
	for i, sheet := range sheets {
		if i == 0 {
			err = file.SetSheetName("Sheet1", sheet.Name)
		} else {
			_, err = file.NewSheet(sheet.Name)
		}
		if err != nil {
			return nil, err
		}
		if err := writeSheet(file, sheet, plain, heading); err != nil {
			return nil, err
		}
	}
	out, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func textStyles(file *excelize.File) (plain, heading int, err error) {
	if plain, err = file.NewStyle(&excelize.Style{NumFmt: asText}); err != nil {
		return 0, 0, err
	}
	heading, err = file.NewStyle(&excelize.Style{NumFmt: asText, Font: &excelize.Font{Bold: true}})
	return plain, heading, err
}

func textCell(value string, style int) (excelize.Cell, error) {
	value = marked(value)
	if len(value) > longest && len(utf16.Encode([]rune(value))) > longest {
		return excelize.Cell{}, errLong
	}
	return excelize.Cell{StyleID: style, Value: value}, nil
}

func writeSheet(file *excelize.File, sheet Sheet, plain, heading int) error {
	writer, err := file.NewStreamWriter(sheet.Name)
	if err != nil {
		return err
	}
	widest := 1
	for _, row := range sheet.Rows {
		widest = max(widest, len(row))
	}
	// The columns are text too, so that a code such as 007 that is typed in keeps its noughts.
	if err := writer.SetColStyle(1, widest, plain); err != nil {
		return err
	}
	for column := 1; column <= widest; column++ {
		width := float64(usualWidth)
		if column <= len(sheet.Widths) {
			width = sheet.Widths[column-1]
		}
		if err := writer.SetColWidth(column, column, width); err != nil {
			return err
		}
	}
	for i, row := range sheet.Rows {
		style := plain
		if i == 0 {
			style = heading
		}
		cells := make([]any, len(row))
		for c, value := range row {
			cell, err := textCell(value, style)
			if err != nil {
				return err
			}
			cells[c] = cell
		}
		start, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			return err
		}
		if err := writer.SetRow(start, cells); err != nil {
			return err
		}
	}
	return writer.Flush()
}
