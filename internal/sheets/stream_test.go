package sheets

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// Figures, days and percents are cells that Excel can count with, and a text is never one of them.
func TestCellsOfAStream(t *testing.T) {
	columns := []Column{{"Text", 10}, {"Day", 10}, {"Moment", 10}, {"Percent", 10}, {"Whole", 10}, {"Part", 10}, {"Nothing", 10}}
	write := func(kind Kind) *bytes.Buffer {
		var out bytes.Buffer
		file, err := NewStream(&out, kind, "Cells", columns)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		for _, row := range [][]any{
			{"=1+1", Day("2027-01-12"), Moment("2027-01-12T14:20"), Percent(87), 12, -4.5, nil},
			{"-5", Day(""), Moment(""), Percent(0), 0, 1e21, ""},
		} {
			if err := file.Add(row...); err != nil {
				t.Fatal(err)
			}
		}
		if err := file.Finish(); err != nil {
			t.Fatal(err)
		}
		return &out
	}

	if got, want := write(CSV).String(), "\ufeffText,Day,Moment,Percent,Whole,Part,Nothing\r\n'=1+1,2027-01-12,2027-01-12 14:20,87%,12,-4.5,\r\n'-5,,,0%,0,1000000000000000000000,\r\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}

	file, err := excelize.OpenReader(write(Excel))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for cell, want := range map[string][2]string{
		"A2": {"=1+1", "=1+1"}, "B2": {"12 Jan 2027", "46399"}, "C2": {"12 Jan 2027 14:20", "46399.597222"}, "D2": {"87%", "0.87"}, "E2": {"12", "12"}, "F2": {"-4.5", "-4.5"}, "G2": {"", ""},
		"A3": {"-5", "-5"}, "B3": {"", ""}, "C3": {"", ""}, "D3": {"0%", "0"}, "E3": {"0", "0"},
	} {
		shown, err := file.GetCellValue("Cells", cell)
		raw, _ := file.GetCellValue("Cells", cell, excelize.Options{RawCellValue: true})
		if err != nil || shown != want[0] || !strings.HasPrefix(raw, want[1]) {
			t.Errorf("%s shows %q and holds %q, want %q; %v", cell, shown, raw, want, err)
		}
		kind, err := file.GetCellType("Cells", cell)
		if text := kind == excelize.CellTypeInlineString || kind == excelize.CellTypeSharedString; err != nil || text != (cell[0] == 'A') {
			t.Errorf("%s is of the kind %v, %v", cell, kind, err)
		}
		if formula, err := file.GetCellFormula("Cells", cell); formula != "" || err != nil {
			t.Errorf("%s runs %q, %v", cell, formula, err)
		}
	}
	file2, err := NewStream(&bytes.Buffer{}, Excel, "Cells", columns)
	if err != nil {
		t.Fatal(err)
	}
	defer file2.Close()
	if err := file2.Add(Day("12.1.2027")); err == nil {
		t.Error("something that is not a day went in as one")
	}
}
