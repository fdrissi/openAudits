package schedule_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

const importHeadings = "Title;Checklist;Sites;People;How often;Start date;Finish by"

func (k *kit) check(data []byte) model.ScheduleImport {
	k.t.Helper()
	out, err := k.schedule.CheckImport(k.t.Context(), k.owner(), data)
	if err != nil {
		k.t.Fatal(err)
	}
	return out
}

func (k *kit) bring(data []byte, plan string) int {
	k.t.Helper()
	out, err := k.schedule.Import(k.t.Context(), k.who(k.amara), plan, data)
	if err != nil {
		k.t.Fatal(err)
	}
	return out.New
}

// refusal is why a whole file is not read.
func (k *kit) refusal(data []byte) string {
	k.t.Helper()
	_, err := k.schedule.CheckImport(k.t.Context(), k.owner(), data)
	var refused *audits.Refusal
	if !errors.As(err, &refused) {
		k.t.Fatalf("got %v, want a refusal", err)
	}
	return refused.Fields["file"]
}

// table is a file with more columns than the ones that are needed. Each row is what differs from a good one.
func table(rows ...map[string]string) []byte {
	usual := map[string]string{"Title": "Round", "Checklist": "Fire safety", "Sites": "MR", "People": "tom@northside.example", "How often": "daily", "Start date": "2027-01-12", "Finish by": "15:00"}
	names := []string{}
	for _, row := range append(rows, usual) {
		for name := range row {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	lines := []string{strings.Join(names, "|")}
	for i, row := range rows {
		cells := []string{}
		for _, name := range names {
			text, there := row[name]
			if !there {
				if text = usual[name]; name == "Title" {
					text += fmt.Sprint(" ", i+2)
				}
			}
			cells = append(cells, `"`+text+`"`)
		}
		lines = append(lines, strings.Join(cells, "|"))
	}
	// Tabs, so that a cell can have commas and semicolons in it.
	return []byte(strings.ReplaceAll(strings.Join(lines, "\n"), "|", "\t"))
}

func row(p model.ScheduleImport, number int) model.ScheduleImportRow {
	for _, r := range p.Rows {
		if r.Row == number {
			return r
		}
	}
	return model.ScheduleImportRow{}
}

func problems(p model.ScheduleImport, number int) string {
	var all []string
	for _, problem := range row(p, number).Problems {
		all = append(all, problem.Column+": "+problem.Reason)
	}
	return strings.Join(all, " | ")
}

func TestImportSchedules(t *testing.T) {
	k := newKit(t)
	file := table(map[string]string{
		"Title": "Kitchen  round", "Category": "Kitchen", "Description": "Begin at the back door.", "Sites": "HS; mill road", "People": "TOM@northside.example; Priya Nair", "How often": "Every 2 weeks",
		"Weekdays": "Mon, Thursday", "Last date": "2027-06-30", "Start time": "7:30", "Email before it is due": "24 hours", "Notify someone else": "manager@example.com",
		"Lock after the due date": "yes", "Allow reassign or swap": "x", "Allow early start": "1 day 6 hours",
	}, map[string]string{"How often": "monthly", "Day of the month": "last Friday", "Number of times": "12"}, map[string]string{"How often": "weekly", "Finish by": ""})
	p := k.check(file)
	if p.New != 2 || p.Wrong != 1 || p.Unchanged != 0 || len(p.Rows) != 3 || problems(p, 4) != "Finish by: Type a time such as 07:30." {
		t.Fatalf("got %+v", p)
	}
	if r := row(p, 2); r.ChecklistName != "Fire safety" || !slices.Equal(r.SiteNames, []string{"Harbour Street", "Mill Road"}) || !slices.Equal(r.PeopleNames, []string{"Tom Lindqvist", "Priya Nair"}) {
		t.Errorf("got %+v", r)
	}
	if n := k.bring(file, p.Plan); n != 2 {
		t.Fatalf("%d came in", n)
	}
	got, err := k.schedule.Get(t.Context(), k.owner(), k.text(`SELECT id FROM schedules WHERE title = 'Kitchen round'`))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%+v", model.ScheduleDetails{
		Title: "Kitchen round", Category: "Kitchen", Description: "Begin at the back door.", ChecklistID: k.list, SiteIDs: got.SiteIDs, PeopleIDs: got.PeopleIDs, StartTime: "07:30", FinishBy: "15:00",
		Warns: true, WarnNumber: 24, WarnUnit: model.WarnUnitHours, Notifies: true, Notify: "manager@example.com", Locks: true, Swaps: true, Early: true, EarlyDays: 1, EarlyHours: 6,
		Rule: model.Rule{Frequency: model.FrequencyCustom, Every: 2, Unit: model.RuleUnitWeeks, Weekdays: []int{1, 4}, MonthDay: model.MonthDayNumber, Day: 12, Week: 2, Weekday: 2, Start: "2027-01-12", Ends: model.EndsDate, Until: "2027-06-30"},
	})
	if fmt.Sprintf("%+v", got.ScheduleDetails) != want || len(got.SiteIDs) != 2 || len(got.PeopleIDs) != 2 {
		t.Errorf("got  %+v\nwant %s", got.ScheduleDetails, want)
	}
	// They are planned at once, and the job has nothing to add.
	planned := k.text(`SELECT count(*) FROM occurrences WHERE company_id = '` + k.company + `'`)
	k.job()
	if after := k.text(`SELECT count(*) FROM occurrences WHERE company_id = '` + k.company + `'`); planned == "0" || after != planned {
		t.Errorf("%s planned at once, and %s after the job", planned, after)
	}

	// The same press again, the same file again, and two of them at once.
	if _, err := k.schedule.Import(t.Context(), k.who(k.amara), p.Plan, file); !errors.Is(err, schedule.ErrOtherNow) {
		t.Errorf("got %v", err)
	}
	if p = k.check(file); p.New != 0 || p.Unchanged != 2 || p.Wrong != 1 || len(p.Rows) != 1 {
		t.Errorf("got %+v", p)
	}
	if n := k.bring(file, p.Plan); n != 0 {
		t.Errorf("%d came in twice", n)
	}
	file = table(map[string]string{"Title": "Twice"})
	p = k.check(file)
	var presses sync.WaitGroup
	for range 2 {
		presses.Go(func() {
			if _, err := k.schedule.Import(t.Context(), k.who(k.amara), p.Plan, file); err != nil && !errors.Is(err, schedule.ErrOtherNow) {
				t.Error(err)
			}
		})
	}
	presses.Wait()
	if n := k.text(`SELECT count(*) FROM schedules WHERE title = 'Twice'`); n != "1" {
		t.Errorf("%s schedules", n)
	}
	// Weeks later its start date is over, and it is still there. Another one with that date is not possible.
	k.on("2027-02-15 09:00")
	if p = k.check(file); p.Unchanged != 1 {
		t.Errorf("got %+v", p)
	}
	if p = k.check(table(map[string]string{"Title": "Late"})); problems(p, 2) != "Start date: Pick today or a later date." {
		t.Errorf("got %+v", p.Rows)
	}
	// One that is stopped is not there any more.
	id := k.text(`SELECT id FROM schedules WHERE title = 'Twice'`)
	if _, err := k.schedule.Stop(t.Context(), k.owner(), id, model.ScheduleStop{From: "2027-02-15", Rev: 2}); err != nil {
		t.Fatal(err)
	}
	if p = k.check(file); p.Unchanged != 0 || p.Wrong != 1 {
		t.Errorf("got %+v", p)
	}
}

// What the person was shown is what happens, or nothing does.
func TestImportAfterAChange(t *testing.T) {
	k := newKit(t)
	file := table(nil, map[string]string{"Start date": "2027-01-11"})
	p := k.check(file)
	if p.New != 2 {
		t.Fatalf("got %+v", p)
	}
	for what, change := range map[string]func(){
		"the day is over":        func() { k.on("2027-01-12 00:01") },
		"the site is archived":   func() { k.exec(`UPDATE sites SET archived_at = '2027-01-11T08:00:00.000Z' WHERE id = ?`, k.mill) },
		"the person is disabled": func() { k.exec(`UPDATE users SET disabled_at = '2027-01-11T08:00:00.000Z' WHERE id = ?`, k.tom) },
	} {
		now := k.now
		change()
		if _, err := k.schedule.Import(t.Context(), k.who(k.amara), p.Plan, file); !errors.Is(err, schedule.ErrOtherNow) {
			t.Errorf("%s: got %v", what, err)
		}
		k.now = now
		k.exec(`UPDATE sites SET archived_at = NULL WHERE id = ?`, k.mill)
		k.exec(`UPDATE users SET disabled_at = NULL WHERE id = ?`, k.tom)
	}
	if _, err := k.schedule.Import(t.Context(), k.who(k.amara), p.Plan, table(nil, nil)); !errors.Is(err, schedule.ErrOtherNow) {
		t.Errorf("another file: got %v", err)
	}
	if n := k.text(`SELECT count(*) FROM schedules WHERE company_id = '` + k.company + `'`); n != "0" {
		t.Errorf("%s schedules", n)
	}
	if n := k.bring(file, p.Plan); n != 2 {
		t.Errorf("%d came in", n)
	}
}

func TestImportNames(t *testing.T) {
	k := newKit(t)
	// Two sites with one code, a site with the code of another as its name, two people with one name.
	k.exec(`UPDATE sites SET code = 'HS' WHERE id = ?`, k.kiosk)
	k.exec(`INSERT INTO sites (id, company_id, name, name_key, code, address, postcode, time_zone, created_at, updated_at)
		SELECT 'site-' || value, company_id, value, fold(value), '', '', '', time_zone, created_at, updated_at FROM sites, json_each('["MR","Old, Quay"]') WHERE sites.id = ?`, k.mill)
	k.exec(`UPDATE sites SET archived_at = '2027-01-10T08:00:00.000Z' WHERE name = 'Old, Quay'`)
	k.exec(`UPDATE users SET first_name = 'Tom', last_name = 'Lindqvist' WHERE id = ?`, k.priya)
	k.exec(`UPDATE users SET disabled_at = '2027-01-10T08:00:00.000Z' WHERE id = ?`, k.joel)
	k.exec(`UPDATE checklists SET current_version_id = NULL WHERE name = 'Food safety'`)
	k.exec(`UPDATE checklists SET archived_at = '2027-01-10T08:00:00.000Z' WHERE name = 'Opening checks'`)
	many := []string{}
	for i := range 51 {
		many = append(many, fmt.Sprint("Kiosk ", i))
		k.exec(`INSERT INTO sites (id, company_id, name, name_key, code, address, postcode, time_zone, created_at, updated_at)
			SELECT ?, company_id, ?, fold(?), '', '', '', time_zone, created_at, updated_at FROM sites WHERE id = ?`, testkit.NewID(), many[i], many[i], k.mill)
	}
	cases := []struct {
		cells map[string]string
		want  string
	}{
		{map[string]string{"Sites": "mill road"}, ""},
		{map[string]string{"Sites": "Harbour Street; Station Kiosk;; Harbour Street;"}, ""},
		{map[string]string{"Sites": strings.Join(many[:50], ";")}, ""},
		{map[string]string{"Sites": strings.Join(many, ";")}, "Sites: Pick 50 sites at most."},
		{map[string]string{"Sites": "HS"}, "Sites: More than one site has the code HS. Use the name, or give each its own code first."},
		{map[string]string{"Sites": "MR"}, "Sites: MR is the code of Mill Road and the name of another site. Type Mill Road for the first one, or the code of the other one."},
		{map[string]string{"Sites": "Old, Quay"}, "Sites: Old, Quay is archived. Bring it back first."},
		{map[string]string{"Sites": "Mill Road, Harbour Street"}, "Sites: There is no site with the code or name Mill Road, Harbour Street. Put a semicolon between two of them."},
		{map[string]string{"Sites": "Mill Road; Elsewhere site"}, "Sites: There is no site with the code or name Elsewhere site."},
		{map[string]string{"Sites": ";"}, "Sites: Pick at least one site."},
		{map[string]string{"People": "Amara Osei; tom@northside.example"}, ""},
		{map[string]string{"People": "Tom Lindqvist"}, "People: More than one person is called Tom Lindqvist. Use the email."},
		{map[string]string{"People": "joel@northside.example"}, "People: joel@northside.example cannot sign in any more. Choose somebody else."},
		{map[string]string{"People": "someone@elsewhere.example"}, "People: There is no person with the email or name someone@elsewhere.example."},
		{map[string]string{"Checklist": "FIRE safety"}, ""},
		{map[string]string{"Checklist": "Food safety"}, "Checklist: Food safety is not published yet. Publish it first."},
		{map[string]string{"Checklist": "Opening checks"}, "Checklist: Opening checks is archived. Bring it back first."},
		{map[string]string{"Checklist": "Elsewhere list"}, "Checklist: There is no checklist with the name Elsewhere list."},
	}
	rows := []map[string]string{}
	for _, c := range cases {
		if c.cells["Sites"] == "" {
			c.cells["Sites"] = "Mill Road"
		}
		rows = append(rows, c.cells)
	}
	p := k.check(table(rows...))
	for i, c := range cases {
		if got := problems(p, i+2); got != c.want || row(p, i+2).Row == 0 {
			t.Errorf("%v: got %q, want %q", c.cells, got, c.want)
		}
	}
	// The other company has its own names.
	out, err := k.schedule.CheckImport(t.Context(), stranger(), table(nil))
	if err != nil || out.Wrong != 1 || len(out.Rows[0].SiteNames)+len(out.Rows[0].PeopleNames) != 0 || out.Rows[0].ChecklistName != "" {
		t.Errorf("got %+v, %v", out, err)
	}
}

func TestImportRows(t *testing.T) {
	k := newKit(t)
	cases := []struct {
		cells map[string]string
		want  string
	}{
		{map[string]string{"Title": ""}, "Title: Type a title."},
		{map[string]string{"Checklist": "", "Sites": "", "People": "", "How often": "", "Start date": "", "Finish by": ""},
			"Checklist: Type the name of a checklist. | Sites: Type at least one site. | People: Type at least one person. | How often: Type daily, weekly, monthly, quarterly or yearly, or for example every 2 weeks. | Start date: Type a date such as 2027-01-31. | Finish by: Type a time such as 07:30."},
		{map[string]string{"Start date": "01/02/2027"}, "Start date: 01/02/2027 can be 1 February or 2 January. Type 2027-02-01 or 2027-01-02."},
		{map[string]string{"Start date": "2027-01-10"}, "Start date: Pick today or a later date."},
		{map[string]string{"How often": "every 100 days"}, "How often: Type a number from 1 to 99."},
		{map[string]string{"How often": "often", "Weekdays": "Monday"}, "How often: Type daily, weekly, monthly, quarterly or yearly, or for example every 2 weeks."},
		{map[string]string{"Weekdays": "Monday"}, "Weekdays: Leave this empty, or make it weekly or every few weeks."},
		{map[string]string{"How often": "weekly", "Day of the month": "3"}, "Day of the month: Leave this empty, or make it monthly, quarterly, yearly or every few months."},
		{map[string]string{"How often": "monthly", "Day of the month": "32"}, "Day of the month: Type a day from 1 to 31."},
		{map[string]string{"How often": "weekly", "Weekdays": "Monday", "Last date": "2027-01-15"}, "Start date: These choices give no day at all. Look at the days, the start date and the end."},
		{map[string]string{"Last date": "2027-01-11"}, "Last date: Pick the start date or a later one."},
		{map[string]string{"Last date": "2027-02-11", "Number of times": "3"}, "Number of times: Fill in a last date or a number of times, not both."},
		{map[string]string{"Number of times": "0"}, "Number of times: Type a number from 1 to 999."},
		{map[string]string{"Number of times": "a few"}, "Number of times: Type a number from 1 to 999."},
		{map[string]string{"Start time": "16:00"}, "Finish by: Finish after the start time."},
		{map[string]string{"Email before it is due": "24"}, "Email before it is due: Type a number with hours or days, such as 24 hours."},
		{map[string]string{"Notify someone else": "Bob"}, "Notify someone else: Check this email address."},
		{map[string]string{"Lock after the due date": "perhaps", "Allow reassign or swap": "no", "Allow early start": "soon"}, "Lock after the due date: Type yes or no. | Allow early start: Type days, hours or both, such as 1 day 6 hours."},
		{map[string]string{"Allow early start": "31 days"}, "Allow early start: Use up to 30 days and 23 hours."},
		{map[string]string{"Title": "Same", "Sites": "MR; HS", "People": "tom@northside.example; amara osei"}, ""},
		{map[string]string{"Title": "Same", "Sites": "Harbour Street; MR", "People": "Amara Osei; Tom Lindqvist"}, "Title: Row 21 is the same schedule. Keep one of them."},
	}
	rows := []map[string]string{}
	for _, c := range cases {
		rows = append(rows, c.cells)
	}
	file := table(rows...)
	p := k.check(file)
	for i, c := range cases {
		if got := problems(p, i+2); got != c.want {
			t.Errorf("row %d: got %q, want %q", i+2, got, c.want)
		}
	}
	// The file to correct has those rows with their reasons. Once they are right, it can come in again.
	out, kind, err := k.schedule.WrongRows(t.Context(), k.owner(), file)
	if err != nil || kind != sheets.CSV {
		t.Fatal(kind, err)
	}
	if again := k.check(out); again.Wrong != p.Wrong-1 || again.New != 1 {
		t.Errorf("got %d new and %d wrong in the file to correct: %s", again.New, again.Wrong, out)
	}

	// The days that are empty follow from the start date.
	p = k.check(table(map[string]string{"How often": "weekly"}, map[string]string{"How often": "monthly"}))
	if a, b := row(p, 2).Details.Rule, row(p, 3).Details.Rule; !slices.Equal(a.Weekdays, []int{2}) || b.MonthDay != model.MonthDayNumber || b.Day != 12 {
		t.Errorf("got %+v and %+v", a, b)
	}
}

func TestImportFiles(t *testing.T) {
	k := newKit(t)
	for file, want := range map[string]string{
		importHeadings:          "This file has no schedules under the headings.",
		"Title;Sites\nRound;MR": "This file has no columns with these headings: Checklist, People, How often, Start date, Finish by. Use the headings of the template.",
		"Checklist;Site;Person;Frequency;Start date;Finish by\nx": "This file has no column with the heading Title. Use the headings of the template.",
		importHeadings + strings.Repeat("\nRound", 501):           "This file has 501 schedules. Import up to 500 at a time.",
	} {
		if got := k.refusal([]byte(file)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if k.refusal(nil) == "" || k.refusal([]byte(importHeadings+";Site\nx")) == "" {
		t.Error("an empty file or a double column has no reason")
	}
	// A row that is half empty has its reasons, and one that is empty does not count, not even for the numbers.
	p := k.check([]byte(importHeadings + ";Colour\n;;;;;;\nRound;;MR;;daily;;15:00;red\n"))
	if p.Wrong != 1 || len(p.Rows) != 1 || !slices.Equal(p.Ignored, []string{"Colour"}) ||
		problems(p, 3) != "Checklist: Type the name of a checklist. | People: Type at least one person. | Start date: Type a date such as 2027-01-31." {
		t.Errorf("got %+v", p)
	}
	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		file, err := schedule.Template(kind)
		if err != nil {
			t.Fatal(err)
		}
		if got := k.refusal(file); got != "This file has no schedules under the headings." {
			t.Errorf("%s: got %q", kind, got)
		}
	}
}

// excel makes a workbook with the needed columns and a last date, and one row under them.
func excel(t *testing.T, set func(file *excelize.File)) []byte {
	t.Helper()
	file := excelize.NewFile()
	defer file.Close()
	file.SetSheetRow("Sheet1", "A1", &[]string{"Title", "Checklist", "Sites", "People", "How often", "Start date", "Finish by", "Last date", "Start time"})
	file.SetSheetRow("Sheet1", "A2", &[]string{"Round", "Fire safety", "MR", "Tom Lindqvist", "daily"})
	set(file)
	data, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestImportExcelDatesAndTimes(t *testing.T) {
	k := newKit(t)
	// Excel shows these dates as 01-02-27 and its times as 7:30.
	fill := func(file *excelize.File, start, until float64) {
		date, _ := file.NewStyle(&excelize.Style{NumFmt: 14})
		clock, _ := file.NewStyle(&excelize.Style{NumFmt: 20})
		for cell, value := range map[string]float64{"F2": start, "G2": 0.625, "H2": until, "I2": 0.3125} {
			file.SetCellValue("Sheet1", cell, value)
		}
		file.SetCellStyle("Sheet1", "F2", "H2", date)
		file.SetCellStyle("Sheet1", "G2", "G2", clock)
		file.SetCellStyle("Sheet1", "I2", "I2", clock)
	}
	for name, file := range map[string][]byte{
		"since 1900": excel(t, func(file *excelize.File) { fill(file, 46419, 46446) }),
		"since 1904": excel(t, func(file *excelize.File) {
			file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: new(true)})
			fill(file, 46419-1462, 46446-1462)
		}),
	} {
		p := k.check(file)
		if d := row(p, 2).Details; p.New != 1 || d.Rule.Start != "2027-02-01" || d.Rule.Until != "2027-02-28" || d.StartTime != "07:30" || d.FinishBy != "15:00" {
			t.Errorf("%s: got %+v", name, p.Rows)
		}
	}

	// A formula that no program worked out yet has nothing to read, and the row says so.
	p := k.check(excel(t, func(file *excelize.File) {
		fill(file, 46419, 46446)
		file.SetCellFormula("Sheet1", "F2", "TODAY()+21")
	}))
	if got := problems(p, 2); got != "Start date: Type a date such as 2027-01-31." {
		t.Errorf("got %q", got)
	}

	// In the file to correct they are texts that everybody reads the same way.
	wrong, _, err := k.schedule.WrongRows(t.Context(), k.owner(), excel(t, func(file *excelize.File) {
		fill(file, 46419, 46446)
		file.SetCellValue("Sheet1", "C2", "Nowhere")
	}))
	if err != nil {
		t.Fatal(err)
	}
	again, err := sheets.Read(t.Context(), wrong)
	if err != nil || strings.Join(again.Rows[1].Cells, "|") != "Round|Fire safety|Nowhere|Tom Lindqvist|daily|2027-02-01|15:00|2027-02-28|07:30|Sites: There is no site with the code or name Nowhere." {
		t.Errorf("got %+v, %v", again.Rows, err)
	}
}

func TestImportClashes(t *testing.T) {
	k := newKit(t)
	k.add(func(c *model.ScheduleChange) {
		c.Title, c.SiteIDs, c.Rule.Frequency, c.Rule.Weekdays = "Thursdays", []string{k.mill, k.harbour}, model.FrequencyWeekly, []int{4}
	})
	k.add(func(c *model.ScheduleChange) { c.Title, c.SiteIDs = "At the kiosk", []string{k.kiosk} })
	text := func(p model.ScheduleImport, number int) string {
		r := row(p, number)
		all := []string{fmt.Sprint(r.ClashCount)}
		for _, c := range r.Clashes {
			all = append(all, fmt.Sprintf("%s %s %s %d", c.Title, c.SiteName, c.Day, c.Row))
		}
		return strings.Join(all, ", ")
	}
	p := k.check(table(
		map[string]string{"Title": "A", "Sites": "HS; MR"},
		map[string]string{"Title": "B", "How often": "weekly", "Weekdays": "Friday"},
		map[string]string{"Title": "C", "Checklist": "Food safety"},
		map[string]string{"Title": "D", "How often": "monthly", "Day of the month": "last day", "Start date": "2028-02-01", "Sites": "MR; HS"},
		map[string]string{"Title": "E", "Sites": "Nowhere"},
	))
	for number, want := range map[int]string{
		// The 14th is the first Thursday and the 15th the first Friday. Of two sites the first of the row is named.
		2: "3, Thursdays Harbour Street 2027-01-14 0, B Mill Road 2027-01-15 3, D Harbour Street 2028-02-29 5",
		3: "2, A Mill Road 2027-01-15 2, D Mill Road 2028-03-31 5",
		4: "0",
		5: "2, A Harbour Street 2028-02-29 2, B Mill Road 2028-03-31 3",
		6: "0",
	} {
		if got := text(p, number); got != want {
			t.Errorf("row %d: got %q, want %q", number, got, want)
		}
	}
	// A row names three others and counts the rest.
	rows := []map[string]string{}
	for range 6 {
		rows = append(rows, map[string]string{"Sites": "SK"})
	}
	if r := row(k.check(table(rows...)), 2); r.ClashCount != 6 || len(r.Clashes) != 3 {
		t.Errorf("got %+v", r)
	}
}

func TestImport500Schedules(t *testing.T) {
	k := newKit(t)
	rows := []map[string]string{}
	for i := range 500 {
		cells := map[string]string{"Sites": "MR; HS; SK", "How often": "weekly", "Weekdays": []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}[i%5]}
		if i == 299 {
			cells["Finish by"] = "late"
		}
		rows = append(rows, cells)
	}
	file := table(rows...)
	began := time.Now()
	p := k.check(file)
	checked := time.Since(began)
	if p.New != 499 || p.Wrong != 1 || len(p.Rows) != 500 || problems(p, 301) != "Finish by: Type a time such as 07:30." || row(p, 2).ClashCount != 99 {
		t.Fatalf("got %d new and %d wrong, %+v", p.New, p.Wrong, row(p, 2))
	}
	began = time.Now()
	if n := k.bring(file, p.Plan); n != 499 {
		t.Fatalf("%d came in", n)
	}
	t.Logf("%s to check and %s to save", checked, time.Since(began))
	k.job()
	if n := k.text(`SELECT count(DISTINCT schedule_id) FROM occurrences WHERE company_id = '` + k.company + `'`); n != "499" {
		t.Errorf("%s of them are planned", n)
	}
	if p = k.check(file); p.Unchanged != 499 || p.New != 0 {
		t.Errorf("got %d new and %d unchanged", p.New, p.Unchanged)
	}
}
