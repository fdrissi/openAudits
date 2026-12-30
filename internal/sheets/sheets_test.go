package sheets

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"audit/internal/packed"
)

func readFirst(t *testing.T, data []byte) Table {
	t.Helper()
	table, err := Read(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func refusedWith(t *testing.T, data []byte, want *Problem) {
	t.Helper()
	if _, err := Read(context.Background(), data); err != want {
		t.Errorf("got %v, want %v", err, want)
	}
}

func rowsOf(table Table) (rows [][]string) {
	for _, row := range table.Rows {
		rows = append(rows, row.Cells)
	}
	return rows
}

func encoded(t *testing.T, out []byte, err error) []byte {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReadCSV(t *testing.T) {
	windows, err := charmap.Windows1252.NewEncoder().Bytes([]byte("Name;Address\r\nCafé “Müller”;1 € Straße\r\n"))
	windows = encoded(t, windows, err)
	mac, err := charmap.Macintosh.NewEncoder().Bytes([]byte("Name,Address\rCafé,Straße\r"))
	mac = encoded(t, mac, err)
	wide, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte("Name\tAddress\r\nCafé\tQuay\r\n"))
	wide = encoded(t, wide, err)
	for name, test := range map[string]struct {
		data  []byte
		comma rune
		want  [][]string
	}{
		"commas":               {[]byte("Name,Address\nMill Road,\"14 Mill Road, Leeds\"\n"), ',', [][]string{{"Name", "Address"}, {"Mill Road", "14 Mill Road, Leeds"}}},
		"semicolons and mark":  {[]byte("\xef\xbb\xbfName;Address\r\nMill Road;14, Mill Road\r\n"), ';', [][]string{{"Name", "Address"}, {"Mill Road", "14, Mill Road"}}},
		"tabs":                 {[]byte("Name\tAddress\nMill Road\t14; Mill Road, Leeds\n"), '\t', [][]string{{"Name", "Address"}, {"Mill Road", "14; Mill Road, Leeds"}}},
		"Windows-1252":         {windows, ';', [][]string{{"Name", "Address"}, {"Café “Müller”", "1 € Straße"}}},
		"Mac letters and ends": {mac, ',', [][]string{{"Name", "Address"}, {"Café", "Straße"}}},
		"Mac ends in UTF-8":    {[]byte("Name,Address\rCafé,Quay\r"), ',', [][]string{{"Name", "Address"}, {"Café", "Quay"}}},
		"UTF-16":               {wide, '\t', [][]string{{"Name", "Address"}, {"Café", "Quay"}}},
		"the line of Excel":    {[]byte("sep=;\r\nName;Address\r\nMill Road;Leeds\r\n"), ';', [][]string{{"Name", "Address"}, {"Mill Road", "Leeds"}}},
		"one column":           {[]byte("Name\nMill Road\n"), ',', [][]string{{"Name"}, {"Mill Road"}}},
	} {
		t.Run(name, func(t *testing.T) {
			table := readFirst(t, test.data)
			if table.Kind != CSV || table.Comma != test.comma || !reflect.DeepEqual(rowsOf(table), test.want) {
				t.Errorf("got %q %q", table.Comma, rowsOf(table))
			}
		})
	}
}

func TestRowsAreNumberedAsInASpreadsheet(t *testing.T) {
	for name, text := range map[string]string{
		"plain":      "Name,Address\nA,1\n\n,,\nB,\"2\n3\n4\"\nC,5\n",
		"after sep=": "sep=,\nName,Address\n\n,\nB,\"2\n3\n4\"\nC,5\n",
	} {
		table := readFirst(t, []byte(text))
		last := table.Rows[len(table.Rows)-1]
		if last.Number != 6 || last.Cell(0) != "C" || table.Rows[len(table.Rows)-2].Number != 5 {
			t.Errorf("%s: %+v", name, table.Rows)
		}
	}
	_, err := Read(context.Background(), []byte("Name,Address\nA,\"1\n2\"\nB,\"2\" x\n"))
	if reason, ok := ReasonOf(err); !ok || !strings.Contains(reason, "Row 3 ") {
		t.Error(err)
	}
}

// workbook makes an Excel file the way another program would.
func workbook(t *testing.T, fill func(file *excelize.File)) []byte {
	t.Helper()
	file := excelize.NewFile()
	defer file.Close()
	fill(file)
	out, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestReadExcel(t *testing.T) {
	data := workbook(t, func(file *excelize.File) {
		noughts, _ := file.NewStyle(&excelize.Style{CustomNumFmt: new("000")})
		short, _ := file.NewStyle(&excelize.Style{NumFmt: 2})
		file.SetSheetRow("Sheet1", "A1", &[]any{"Name", "Code", "Latitude", "Address"})
		file.SetSheetRow("Sheet1", "A4", &[]any{" Mill Road ", 7, 53.8012345, "=1+1 is text"})
		file.SetCellStyle("Sheet1", "B4", "B4", noughts)
		file.SetCellStyle("Sheet1", "C4", "C4", short)
		file.SetCellFormula("Sheet1", "D5", `"Quay "&A4`)
		file.NewSheet("Other")
		file.SetCellValue("Other", "A1", "not read")
	})
	table := readFirst(t, data)
	if table.Kind != Excel || len(table.Rows) != 2 {
		t.Fatalf("%+v", table)
	}
	row := table.Rows[1]
	if row.Number != 4 || row.Cell(0) != "Mill Road" || row.Cell(1) != "007" || row.Cell(2) != "53.80" || row.RawCell(2) != "53.8012345" || row.Cell(9) != "" {
		t.Errorf("%+v", row)
	}
}

// remade copies an Excel file and lets change alter its parts.
func remade(t *testing.T, data []byte, change func(name string, content []byte) []byte, more map[string][]byte) []byte {
	t.Helper()
	packed, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	put := func(name string, content []byte) {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	for _, part := range packed.File {
		content, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		var all bytes.Buffer
		if _, err := all.ReadFrom(content); err != nil {
			t.Fatal(err)
		}
		put(part.Name, change(part.Name, all.Bytes()))
	}
	for name, content := range more {
		put(name, content)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func same(_ string, content []byte) []byte { return content }

func TestFormulaCellsGiveTheirSavedValue(t *testing.T) {
	data := workbook(t, func(file *excelize.File) {
		file.SetCellValue("Sheet1", "A1", "Name")
		file.SetCellValue("Sheet1", "A2", "saved")
	})
	data = remade(t, data, func(name string, content []byte) []byte {
		if name != "xl/worksheets/sheet1.xml" {
			return content
		}
		return []byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
			`<row r="1"><c r="A1" t="inlineStr"><is><t>Name</t></is></c></row>` +
			`<row r="2"><c r="A2" t="str"><f>HYPERLINK("http://nowhere.example","x")</f><v>Mill Road</v></c></row></sheetData></worksheet>`)
	}, nil)
	if got := rowsOf(readFirst(t, data)); !reflect.DeepEqual(got, [][]string{{"Name"}, {"Mill Road"}}) {
		t.Errorf("%q", got)
	}
}

func TestFind(t *testing.T) {
	headings := []Heading{{Text: "Name *", Also: []string{"site"}}, {Text: "Time zone"}, {Text: "Code"}}
	find := func(row string) ([]int, []string, error) {
		table, err := Read(t.Context(), []byte(row+"\nx"))
		if err != nil {
			t.Fatal(err)
		}
		return table.Find(headings)
	}
	where, ignored, err := find("TIME-ZONE;Colour; name")
	if err != nil || !reflect.DeepEqual(where, []int{2, 0, -1}) || !reflect.DeepEqual(ignored, []string{"Colour"}) {
		t.Errorf("got %v, %v, %v", where, ignored, err)
	}
	if _, _, err := find("Name;Code;Site"); err == nil {
		t.Error("two columns for one heading are read")
	} else if _, ok := ReasonOf(err); !ok {
		t.Error(err)
	}
}

// Excel keeps a date as the days since the end of 1899 or, in some files, since 1904, and a time as a part of a day.
func TestDatesAndTimes(t *testing.T) {
	for _, since1904 := range []bool{false, true} {
		data := workbook(t, func(file *excelize.File) {
			date, _ := file.NewStyle(&excelize.Style{NumFmt: 14})
			clock, _ := file.NewStyle(&excelize.Style{NumFmt: 20})
			file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &since1904})
			start := 46419.0
			if since1904 {
				start -= 1462
			}
			file.SetSheetRow("Sheet1", "A1", &[]any{"Date", "Time", "Number", "Text", "Last minute"})
			file.SetSheetRow("Sheet1", "A2", &[]any{start, 0.3125, 46419, "2027-02-01", 0.99930555})
			file.SetCellStyle("Sheet1", "A2", "A2", date)
			file.SetCellStyle("Sheet1", "B2", "B2", clock)
			file.SetCellStyle("Sheet1", "E2", "E2", clock)
		})
		// The date is what a formula gave when the file was saved.
		data = remade(t, data, func(name string, content []byte) []byte {
			return bytes.Replace(content, []byte("<v>4"), []byte("<f>TODAY()</f><v>4"), 1)
		}, nil)
		table, err := Read(t.Context(), data)
		if err != nil {
			t.Fatal(err)
		}
		row := table.Rows[1]
		if day, ok := table.Date(row, 0); !ok || day != "2027-02-01" {
			t.Errorf("got %s %v", day, ok)
		}
		for column, want := range map[int]string{1: "07:30", 4: "23:59"} {
			if at, ok := table.Clock(row, column); !ok || at != want {
				t.Errorf("got %s %v, want %s", at, ok, want)
			}
		}
		for _, column := range []int{-1, 1, 2, 3, 9} {
			if day, ok := table.Date(row, column); ok {
				t.Errorf("column %d is the date %s", column, day)
			}
		}
		for _, column := range []int{-1, 0, 2, 3} {
			if at, ok := table.Clock(row, column); ok {
				t.Errorf("column %d is the time %s", column, at)
			}
		}
	}
}

func TestFilesThatAreRefused(t *testing.T) {
	plain := workbook(t, func(file *excelize.File) { file.SetCellValue("Sheet1", "A1", "Name") })
	refusedWith(t, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1 an old workbook"), errOld)
	refusedWith(t, remade(t, plain, same, map[string][]byte{"xl/vbaProject.bin": []byte("macros")}), errMacros)
	refusedWith(t, remade(t, plain, func(name string, content []byte) []byte {
		if name == "[Content_Types].xml" {
			return bytes.Replace(content, []byte("spreadsheetml.sheet.main+xml"), []byte("ms-excel.sheet.macroEnabled.main+xml"), 1)
		}
		return content
	}, map[string][]byte{"x": []byte("application/vnd.ms-excel.sheet.macroEnabled.main+xml")}), errMacros)
	refusedWith(t, plain[:len(plain)/2], errDamaged)
	refusedWith(t, remade(t, plain, func(name string, content []byte) []byte {
		if strings.HasPrefix(name, "xl/") {
			return []byte("not xml")
		}
		return content
	}, nil), errDamaged)
	refusedWith(t, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"), ErrOther)
	refusedWith(t, []byte("%PDF-1.7\n\x00\x01"), ErrOther)
	refusedWith(t, nil, errEmpty)
	refusedWith(t, []byte("\n,,\n"), errEmpty)
	refusedWith(t, workbook(t, func(*excelize.File) {}), errEmpty)
	refusedWith(t, bytes.Repeat([]byte("a"), MaxSize+1), errLarge)
	refusedWith(t, []byte("Name\n"+strings.Repeat("x", maxCell+1)), errCell)

	var other bytes.Buffer
	writer := zip.NewWriter(&other)
	writer.Create("word/document.xml")
	writer.Close()
	refusedWith(t, other.Bytes(), ErrOther)
}

func TestAZipBombIsNotUnpacked(t *testing.T) {
	plain := workbook(t, func(file *excelize.File) { file.SetCellValue("Sheet1", "A1", "Name") })
	bomb := remade(t, plain, same, map[string][]byte{"xl/media/image1.png": make([]byte, packed.Most)})
	if len(bomb) > 200_000 {
		t.Fatalf("%d bytes", len(bomb))
	}
	refusedWith(t, bomb, errPacked)

	// The same with a header that says it is small.
	needle := []byte{0x80, 0xf0, 0xfa, 0x02}
	if !bytes.Contains(bomb, needle) {
		t.Fatal("the size is not where it was expected")
	}
	if _, err := Read(context.Background(), bytes.ReplaceAll(bomb, needle, []byte{1, 0, 0, 0})); err != errPacked && err != errDamaged {
		t.Error(err)
	}
}

func TestHowManyRows(t *testing.T) {
	lines := func(n int) []byte {
		var out bytes.Buffer
		out.WriteString("Name\n")
		for i := range n {
			fmt.Fprintf(&out, "Site %d\n\n", i)
		}
		return out.Bytes()
	}
	if table := readFirst(t, lines(MaxRows)); len(table.Rows) != MaxRows+1 {
		t.Error(len(table.Rows))
	}
	refusedWith(t, lines(MaxRows+1), errRows)
}

func TestReadingStopsWithTheRequest(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	data := workbook(t, func(file *excelize.File) { file.SetCellValue("Sheet1", "A1", "Name") })
	if _, err := Read(ctx, data); err != context.Canceled {
		t.Error(err)
	}
}

// Everything a file of ours says must come back as it was, and none of it may run.
func TestWriteAndReadAgain(t *testing.T) {
	rows := [][]string{
		{"Name", "Code", "Address"},
		{"=HYPERLINK(\"http://nowhere.example\")", "007", "+44 1"},
		{"\t=1+1", "-1", "@SUM(A1)"},
		{"\r\n=1+1", "a,b;c\td", "two\nlines"},
		{"it's", "'quoted'", "“Café” 漢字"},
	}
	want := [][]string{rows[0], rows[1], {"=1+1", "-1", "@SUM(A1)"}, {"=1+1", "a,b;c\td", "two\nlines"}, rows[4]}
	for _, comma := range []rune{',', ';', '\t'} {
		data, err := Write(CSV, comma, "Sites", rows)
		if err != nil {
			t.Fatal(err)
		}
		if table := readFirst(t, data); table.Comma != comma || !reflect.DeepEqual(rowsOf(table), want) {
			t.Errorf("%q: %q", comma, rowsOf(table))
		}
		text := string(data)
		for _, cell := range []string{"'=HYPERLINK", "'+44 1", "'\t=1+1", "'-1", "'@SUM", "'\r\n=1+1"} {
			if !strings.Contains(text, cell) {
				t.Errorf("%q is not in %q", cell, text)
			}
		}
	}
	data, err := Write(Excel, 0, "Sites", rows)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(readFirst(t, data)); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, cell := range []string{"A2", "B2", "A3", "B3", "C3", "A4"} {
		formula, _ := file.GetCellFormula("Sites", cell)
		kind, _ := file.GetCellType("Sites", cell)
		if formula != "" || (kind != excelize.CellTypeInlineString && kind != excelize.CellTypeSharedString && kind != excelize.CellTypeFormula) {
			t.Errorf("%s is %v %q", cell, kind, formula)
		}
	}
}

func TestTextsComeBackAsTheyWere(t *testing.T) {
	texts := []string{"=1+1", "'=1+1", "''-x", "'quoted'", " = 1", "  spaces  ", "+44", "@home", "-", "two\nlines", "a;b,c\"d\"", "007", "1.50", "_x0041_", "\ttab"}
	for _, kind := range []Kind{Excel, CSV} {
		rows := [][]string{{"Text", "Last"}}
		for _, text := range texts {
			rows = append(rows, []string{text, "x"})
		}
		out, err := WriteAll(kind, ',', Sheet{Name: "Other", Rows: rows}, Sheet{Name: "answers", Rows: [][]string{{"No."}, {"7"}}})
		if err != nil {
			t.Fatal(err)
		}
		tables, err := ReadNamed(t.Context(), out, Wanted{"Questions", 100}, Wanted{"Answers", 100})
		if err != nil {
			t.Fatal(err)
		}
		for i, text := range texts {
			if got := tables[0].Rows[i+1].FullCell(0); got != text {
				t.Errorf("%s: got %q, want %q", kind, got, text)
			}
		}
		if more := len(tables[1].Rows); more != map[Kind]int{Excel: 2, CSV: 0}[kind] {
			t.Errorf("%s: %d rows in the second sheet", kind, more)
		}
	}
}

func TestATextThatExcelWouldCutIsRefused(t *testing.T) {
	rows := [][]string{{"Text"}, {strings.Repeat("x", 40_000)}}
	if _, err := Write(Excel, 0, "Sheet", rows); !errors.Is(err, errLong) {
		t.Errorf("got %v", err)
	}
	if _, err := Write(CSV, ',', "Sheet", rows); err != nil {
		t.Error(err)
	}
}
