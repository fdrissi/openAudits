package actions_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"audit/internal/actions"
	"audit/internal/model"
	"audit/internal/sheets"
)

// export returns the rows of a file as our own import reads them, the first with the headings.
func (k *kit) export(who actions.Who, filter actions.Filter, kind sheets.Kind) [][]string {
	k.t.Helper()
	var out bytes.Buffer
	if err := k.actions.Export(k.t.Context(), who, filter, kind, &out); err != nil {
		k.t.Fatal(err)
	}
	table, err := sheets.Read(k.t.Context(), out.Bytes())
	if err != nil {
		k.t.Fatal(err)
	}
	var rows [][]string
	for _, row := range table.Rows {
		cells := slices.Clone(row.Cells)
		for len(cells) < 13 {
			cells = append(cells, "")
		}
		rows = append(rows, cells)
	}
	return rows
}

func TestExport(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Auckland' WHERE id = (SELECT site_id FROM audits WHERE id = ?)`, k.audit)
	k.exec(`UPDATE actions SET archived_at = given_at`)
	k.now = time.Date(2027, 1, 20, 11, 30, 0, 0, time.UTC)
	tricky := []string{`=1+1`, `+1`, `-1`, `@SUM(A1)`, "\t=1+1", "\r=1+1", `'=1+1`, `Say "now", Tom; please`, "Two\nlines", "  Éclair 冷 ", "007"}
	for i, text := range tricky {
		id := k.copyOf(k.tomHas, open, false)
		k.exec(`UPDATE actions SET text = ?, question = ?, priority_name = ?, due_date = ?, given_at = '2027-01-10T11:30:00.000Z' WHERE id = ?`, text, text, text, fmt.Sprintf("2027-02-%02d", i+1), id)
	}
	k.exec(`UPDATE actions SET due_date = '2027-01-20' WHERE text = '007'`)
	done := k.copyOf(k.tomHas, closed, false)
	k.exec(`UPDATE actions SET text = 'Done', due_date = '2027-01-01', closed_at = '2027-01-12T11:30:00.000Z' WHERE id = ?`, done)

	want := []string{"007"}
	want = append(append(want, tricky[:len(tricky)-1]...), "Done")
	for _, kind := range []sheets.Kind{sheets.CSV, sheets.Excel} {
		var out bytes.Buffer
		if err := k.actions.Export(t.Context(), k.amara, actions.Filter{Tab: model.ActionTabAll}, kind, &out); err != nil {
			t.Fatal(err)
		}
		table, err := sheets.Read(t.Context(), out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(table.Rows[0].Cells, ", "); got != "Action, What to do, Site, Who fixes it, Status, Overdue, Priority, Due, Asked for, Given by, Given, Fixed, Closed" {
			t.Errorf("%s: %s", kind, got)
		}
		for i, row := range table.Rows[1:] {
			text := want[i]
			if kind == sheets.CSV {
				text = strings.ReplaceAll(text, "\r", "") // a CSV file has it only at the end of a line
			}
			for _, c := range []int{0, 1, 6} {
				if got := strings.ReplaceAll(row.Full[c], "\r\n", "\n"); got != text && (c == 1 || text != "Done") {
					t.Errorf("%s, row %d: %q, want %q", kind, i, got, text)
				}
			}
		}
		if kind == sheets.CSV {
			text := out.String()
			if !strings.HasPrefix(text, "\ufeffAction,") || !strings.HasSuffix(text, "\r\n") {
				t.Errorf("%q", text)
			}
			for _, cell := range []string{`,'=1+1,`, `,'+1,`, `,'-1,`, `,'@SUM(A1),`, ",'\t=1+1,", `,"'=1+1",`, `,''=1+1,`, `,"Say ""now"", Tom; please",`, "\"Two\r\nlines\"", ",2027-01-20,,Priya Nair,2027-01-11,", ",Closed,,"} {
				if !strings.Contains(text, cell) {
					t.Errorf("%q is not in %q", cell, text)
				}
			}
			if !strings.Contains(text, "007,007,") || !strings.Contains(text, ",Open,Yes,007,") || strings.Count(text, "Yes") != 1 {
				t.Errorf("overdue: %s", text)
			}
			continue
		}
		file, err := excelize.OpenReader(&out)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		for cell, day := range map[string]string{"H2": "20 Jan 2027", "K2": "11 Jan 2027", "M13": "13 Jan 2027", "I2": "", "M2": ""} {
			shown, err := file.GetCellValue("Actions", cell)
			raw, _ := file.GetCellValue("Actions", cell, excelize.Options{RawCellValue: true})
			if err != nil || shown != day || day != "" && (len(raw) != 5 || raw[0] != '4') {
				t.Errorf("%s shows %q and holds %q, want %q; %v", cell, shown, raw, day, err)
			}
		}
		for row := range want {
			cell := "A" + string(rune('2'+row%8))
			if formula, err := file.GetCellFormula("Actions", cell); formula != "" || err != nil {
				t.Errorf("%s runs %q, %v", cell, formula, err)
			}
		}
	}
	if rows := k.export(k.joel, actions.Filter{Tab: model.ActionTabAll}, sheets.CSV); len(rows) != 1 {
		t.Errorf("somebody who sees no action gets %d", len(rows)-1)
	}
}

type writer func([]byte) error

func (w writer) Write(b []byte) (int, error) { return len(b), w(b) }

// given is how many actions the long file has. There are fewer with the race detector.
var given = 20005

// A long file goes out while it is read: little of it is in memory, nothing in the database is held up, and it stops
// when nobody takes it any more.
func TestExportOfMany(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	k := newKit(t)
	k.exec(`UPDATE actions SET archived_at = given_at`)
	k.exec(`WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, priority, due_date, status, rev, created_at, updated_at,
			approval_required, given_at, given_by, question, priority_id, priority_name, priority_colour)
		SELECT printf('01900000-0000-7000-8000-%012d', i), company_id, audit_id, question_id, printf('%.1000c', 'x'), fixer_user_id, priority, '2027-02-01', 'open', 1, created_at, updated_at,
			0, given_at, given_by, 'Number ' || i, priority_id, priority_name, priority_colour FROM actions, n WHERE id = ?`, given, k.tomHas)
	filter := actions.Filter{Tab: model.ActionTabOpen}
	last := min(given, 20000) // no more are exported

	inUse := func() uint64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	before, most, size, parts, text := inUse(), uint64(0), 0, 0, []byte(nil)
	if err := k.actions.Export(t.Context(), k.amara, filter, sheets.CSV, writer(func(b []byte) error {
		if size == 0 {
			k.list(k.amara, model.ActionTabAll, false, 0)
			k.take(k.tom, fmt.Sprintf("01900000-0000-7000-8000-%012d", last), model.ActionStepStart, nil)
		}
		if size += len(b); size>>20 > parts {
			parts++
			most = max(most, inUse())
		}
		text = append(text[max(0, len(text)-2000):], b...)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	if most -= min(most, before); size < given<<10 || most > 12<<20 {
		t.Errorf("a file of %d bytes took %d in memory", size, most)
	}
	if rows := bytes.Split(bytes.TrimSpace(text), []byte("\r\n")); !bytes.HasPrefix(rows[len(rows)-1], fmt.Appendf(nil, "Number %d,", last)) || !bytes.Contains(rows[len(rows)-1], []byte(",In progress,")) {
		t.Errorf("the last row is %s", rows[len(rows)-1])
	}

	gone := errors.New("gone")
	for _, kind := range []sheets.Kind{sheets.CSV, sheets.Excel} {
		took := 0
		if err := k.actions.Export(t.Context(), k.amara, filter, kind, writer(func(b []byte) error { took += len(b); return gone })); !errors.Is(err, gone) || took > 1<<21 {
			t.Errorf("%s broken off: %v after %d bytes", kind, err, took)
		}
	}
	if left, err := os.ReadDir(os.TempDir()); err != nil || len(left) != 0 {
		t.Errorf("%d temporary files are left, %v", len(left), err)
	}
}
