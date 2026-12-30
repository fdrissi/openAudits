package setup_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

const zone = "Europe/London"

const headings = "Name,Code,Address,Postcode,Time zone,Latitude,Longitude,Department,To,Cc,Bcc,Tags,Usual fixer\n"

func (k *kit) check(file string) model.ImportPreview {
	k.Helper()
	out, err := k.setup.CheckImport(k.Context(), k.me(), zone, []byte(file))
	if err != nil {
		k.Fatal(err)
	}
	return out
}

func (k *kit) save(file, plan string) model.ImportDone {
	k.Helper()
	out, err := k.setup.Import(k.Context(), k.me(), zone, plan, []byte(file))
	if err != nil {
		k.Fatal(err)
	}
	return out
}

func (k *kit) counts(p model.ImportPreview, added, changed, unchanged, wrong int) {
	k.Helper()
	if p.New != added || p.Changed != changed || p.Unchanged != unchanged || p.Wrong != wrong {
		k.Errorf("got %d new, %d changed, %d unchanged and %d wrong, want %d, %d, %d and %d: %+v", p.New, p.Changed, p.Unchanged, p.Wrong, added, changed, unchanged, wrong, p.Rows)
	}
}

// problems are the ones of a row, one after the other.
func problems(p model.ImportPreview, row int) string {
	for _, r := range p.Rows {
		if r.Row == row {
			var all []string
			for _, problem := range r.Problems {
				all = append(all, problem.Column+": "+problem.Reason)
			}
			return strings.Join(all, " | ")
		}
	}
	return "no such row"
}

func TestImport(t *testing.T) {
	k := newKit(t)
	fixer := k.fixer(model.FixerDetails{Name: "Coldline Repairs", Email: "repairs@coldline.example"})
	kiosks := k.department("Kiosks")
	_, tags := k.tags("Building", model.TagUseSites, "Seating")
	before := k.everything()

	file := "\ufeffPOSTCODE;name *;Manager;code;Latitude;longitude;Department;Report emails to;CC;Tags;Fixer;Time zone\r\n" +
		"NT9;Quay;Ann;QY;55,01;-1,5;kiosks;a@northside.example b@northside.example;c@northside.example;seating, Waterfront;COLDLINE repairs;Europe/Paris\r\n" +
		";;;;;;;;;;;\r\n" +
		"NT8;Harbour Street West;;hs;;;Cafes;;;;;\r\n" +
		"NT3 7MR;Mill Road;;MR;;;;;;;;\r\n" +
		";;;SK;;;;;;Waterfront;repairs@coldline.example;\r\n"
	p := k.check(file)
	k.counts(p, 1, 2, 1, 0)
	if !slices.Equal(p.Ignored, []string{"Manager"}) || !slices.Equal(p.NewDepartments, []string{"Cafes"}) || !slices.Equal(p.NewTags, []string{"Waterfront"}) || p.TagCategory != "Building" {
		t.Errorf("got %+v", p)
	}
	want := model.ImportRow{Row: 4, Kind: "changed", Name: "Harbour Street West", Code: "hs", Problems: []model.ImportProblem{}, Changes: []model.ImportChange{
		{Column: "Name", Before: "Harbour Street", After: "Harbour Street West"}, {Column: "Postcode", Before: "NT1 4HS", After: "NT8"}, {Column: "Department", After: "Cafes"}}}
	if !reflect.DeepEqual(p.Rows[1], want) {
		t.Errorf("got %+v", p.Rows[1])
	}
	if k.everything() != before {
		t.Fatal("the preview changed something")
	}

	if done := k.save(file, p.Plan); done != (model.ImportDone{New: 1, Changed: 2}) {
		t.Errorf("got %+v", done)
	}
	list, err := k.setup.Sites(t.Context(), k.me(), setup.SiteFilter{})
	if err != nil {
		t.Fatal(err)
	}
	sites := map[string]model.SiteDetails{}
	for _, s := range list.Sites {
		sites[s.Code] = s.SiteDetails
	}
	all, err := k.setup.All(t.Context(), k.me())
	if err != nil {
		t.Fatal(err)
	}
	waterfront, cafes := all.TagCategories[0].Tags[1].ID, all.Departments[0].ID
	quay := model.SiteDetails{Name: "Quay", Code: "QY", Postcode: "NT9", TimeZone: "Europe/Paris", DepartmentID: kiosks, Latitude: new(55.01), Longitude: new(-1.5),
		To: []string{"a@northside.example", "b@northside.example"}, Cc: []string{"c@northside.example"}, Bcc: []string{}, UsualFixerID: fixer}
	got := sites["QY"]
	if slices.Sort(got.TagIDs); !slices.Equal(got.TagIDs, sorted(tags[0].ID, waterfront)) {
		t.Errorf("got the tags %v", got.TagIDs)
	}
	if got.TagIDs = nil; !reflect.DeepEqual(got, quay) {
		t.Errorf("got %+v, want %+v", got, quay)
	}
	// An empty cell left the field as it was.
	if hs := sites["HS"]; hs.Name != "Harbour Street West" || hs.DepartmentID != cafes || hs.Address != "12 Harbour Street" || *hs.Latitude != 55.01 || len(hs.To) != 1 {
		t.Errorf("got %+v", hs)
	}
	if sk := sites["SK"]; sk.Name != "Station Kiosk" || !slices.Equal(sk.TagIDs, []string{waterfront}) || sk.UsualFixerID != fixer {
		t.Errorf("got %+v", sk)
	}

	// Sent again it says that something changed, and then that there is nothing left to do.
	saved := k.everything()
	if _, err := k.setup.Import(t.Context(), k.me(), zone, p.Plan, []byte(file)); !errors.Is(err, setup.ErrChanged) {
		t.Errorf("got %v", err)
	}
	k.counts(k.check(file), 0, 0, 4, 0)
	if k.everything() != saved {
		t.Error("the second time changed something")
	}
}

func sorted(ids ...string) []string { return slices.Sorted(slices.Values(ids)) }

func TestImportMakesACategoryForItsTags(t *testing.T) {
	k := newKit(t)
	k.tags("Site tags", model.TagUsePeople, "First aid")
	file := "Name,Tags\nQuay,\"Seating; Gas\"\n"
	p := k.check(file)
	if p.TagCategory != "Site tags 2" {
		t.Errorf("got %q", p.TagCategory)
	}
	k.save(file, p.Plan)
	if n := k.count(`SELECT count(*) FROM site_tags st JOIN tags t ON t.id = st.tag_id JOIN tag_categories c ON c.id = t.category_id WHERE c.name = 'Site tags 2' AND c.shown_on = 'sites'`); n != 2 {
		t.Errorf("%d tags, want 2", n)
	}
}

func TestWrongRows(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	k.fixer(model.FixerDetails{Name: "Tom Lindqvist", Email: "tom@fix.example"})
	k.fixer(model.FixerDetails{UserID: k.person})
	_, seating := k.tags("Building", model.TagUseSites, "Old tag")
	seating[0].Archived = true
	k.tags("Skills", model.TagUsePeople, "First aid")
	old := k.department("Old department")
	if _, err := k.setup.ArchiveDepartment(ctx, k.me(), old, true); err != nil {
		t.Fatal(err)
	}
	if _, err := k.setup.ArchiveSite(ctx, k.me(), k.site, true); err != nil {
		t.Fatal(err)
	}
	k.saveSite(testkit.NewID(), details("No code"))
	twin := details("Twin 1")
	twin.Code = "TW"
	k.saveSite(testkit.NewID(), twin)
	twin.Name = "Twin 2"
	k.saveSite(testkit.NewID(), twin)

	rows := []struct{ row, want string }{
		{",A1", "Name: Type a name."},
		{"Quay,HS", "Code: An archived site has this code. Bring it back first."},
		{"Quay,TW", "Code: More than one site has this code. Give each of them its own first."},
		{"Quay,B1", "Code: Another row has this code too."},
		{",b1", "Code: Another row has this code too."},
		{"Mill Road", "Name: This site is there already. Put its code, MR, in this row to change it."},
		{"no code", "Name: This site is there already. Give it a code first, and put that in this row to change it."},
		{"mill road,XX", "Name: Another site has this name."},
		{"Pier", "Name: Another row has this name too."},
		{"PIER,P2", "Name: Another row has this name too."},
		{"Lane,LON-CENTRAL-014-NORTH", "Code: Use up to 20 characters."},
		{"Lane,,,,Mars/Base", "Time zone: Choose a time zone from the list."},
		{"Lane,,,,,north,1", "Latitude: Type a number, such as 51.5072."},
		{"Lane,,,,,NaN,1", "Latitude: Type a number, such as 51.5072."},
		{"Lane,,,,,1", "Longitude: Type the longitude too."},
		{"Lane,,,,,91,181", "Latitude: Type a number from -90 to 90. | Longitude: Type a number from -180 to 180."},
		{"Lane,,,,,,,old DEPARTMENT", "Department: The department old DEPARTMENT is archived. Bring it back first."},
		{"Lane,,,,,,,,nobody", "Report emails to: Type a full email, like name@example.com."},
		{"Lane,,,,,,,,a@b.example,A@b.example", "Report emails cc: That email is already in the list."},
		{"Lane,,,,,,,,,,,first aid", "Tags: The tag first aid is in Skills, which is not for sites."},
		{"Lane,,,,,,,,,,,,nobody", "Usual fixer: There is no fixer with this name or email. Add them under Fixers first."},
		{"Lane,,,,,,,,,,,,Tom Lindqvist", "Usual fixer: More than one fixer has this name. Use the email."},
	}
	file := headings
	for _, row := range rows {
		file += row.row + "\n"
	}
	file += "Good place,LON-CENTRAL-014-EAST,=1+1\n"
	p := k.check(file)
	k.counts(p, 1, 0, 0, len(rows))
	for i, row := range rows {
		if got := problems(p, i+2); got != row.want {
			t.Errorf("%q: got %q, want %q", row.row, got, row.want)
		}
	}

	// The wrong ones come back with the reasons, and the file can be used again as it is.
	out, kind, err := k.setup.WrongRows(ctx, k.me(), zone, []byte(file))
	if err != nil || kind != sheets.CSV {
		t.Fatal(kind, err)
	}
	table, err := sheets.Read(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Rows) != len(rows)+1 || table.Rows[0].Cell(13) != "What to change" || table.Rows[1].Cell(13) != "Name: Type a name." || table.Rows[1].Cell(1) != "A1" {
		t.Errorf("got %+v", table.Rows)
	}
	again := k.check(string(out))
	k.counts(again, 0, 0, 0, len(rows))
	if len(again.Ignored) != 0 || problems(again, 2) != rows[0].want {
		t.Errorf("got %+v", again)
	}
	if done := k.save(file, p.Plan); done != (model.ImportDone{New: 1}) {
		t.Errorf("got %+v", done)
	}
}

func TestNothingRunsInTheFileOfWrongRows(t *testing.T) {
	k := newKit(t)
	file := "Name,Address\n,=HYPERLINK(1)\n,+1\n,-1\n,@SUM(A1)\n,\"\t=1\"\n,\"\n=1\"\n"
	out, _, err := k.setup.WrongRows(t.Context(), k.me(), zone, []byte(file))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"'=HYPERLINK(1)", "'+1", "'-1", "'@SUM(A1)", "'=1"} {
		if !strings.Contains(string(out), ","+want) {
			t.Errorf("%s is not there: %q", want, out)
		}
	}
	excel, err := sheets.Write(sheets.Excel, 0, "Sites", [][]string{{"Name", "Address"}, {"", "=1+1"}})
	if err != nil {
		t.Fatal(err)
	}
	out, kind, err := k.setup.WrongRows(t.Context(), k.me(), zone, excel)
	if err != nil || kind != sheets.Excel {
		t.Fatal(kind, err)
	}
	table, err := sheets.Read(t.Context(), out)
	if err != nil || table.Rows[1].Cell(1) != "=1+1" {
		t.Errorf("got %+v, %v", table.Rows, err)
	}
}

func TestSitesSwapTheirNames(t *testing.T) {
	k := newKit(t)
	file := "Code,Name\nHS,Mill Road\nMR,Station Kiosk\nSK,Harbour Street\n"
	p := k.check(file)
	k.counts(p, 0, 3, 0, 0)
	k.save(file, p.Plan)
	if n := k.count(`SELECT count(*) FROM sites WHERE code || name IN ('HSMill Road', 'MRStation Kiosk', 'SKHarbour Street') AND name_key = lower(name)`); n != 3 {
		t.Errorf("%d sites have their new name, want 3", n)
	}
	// When one of them cannot change, the name that another one wants is not free.
	file = "Code,Name,Time zone\nHS,Harbour Street,\nSK,Station Kiosk,\nMR,Mill Road,Mars/Base\n"
	p = k.check(file)
	k.counts(p, 0, 0, 0, 3)
	if got := problems(p, 3); got != "Name: Another site has this name." {
		t.Errorf("got %q", got)
	}
}

func TestHeadings(t *testing.T) {
	k := newKit(t)
	for file, want := range map[string]string{
		"Title,Code\nQuay,QY\n":            "This file has no column with the heading Name. Use the headings of the template.",
		"Name,Site name\nQuay,Quay\n":      "Two columns of this file are for Name. Keep one of them.",
		headings:                           "This file has no sites under the headings.",
		"\n\n":                             "This file has no rows.",
		"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1": "This is an old Excel file, or one with a password. Save it as an Excel workbook (.xlsx) without a password and choose that.",
	} {
		_, err := k.setup.CheckImport(t.Context(), k.me(), zone, []byte(file))
		k.refused(err, "file", want)
		_, err = k.setup.Import(t.Context(), k.me(), zone, "", []byte(file))
		k.refused(err, "file", want)
		_, _, err = k.setup.WrongRows(t.Context(), k.me(), zone, []byte(file))
		k.refused(err, "file", want)
	}
	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		template, err := setup.Template(kind)
		if err != nil {
			t.Fatal(err)
		}
		_, err = k.setup.CheckImport(t.Context(), k.me(), zone, template)
		k.refused(err, "file", "This file has no sites under the headings.")
	}
}

func TestWhatChangedSinceThePreviewIsNotSaved(t *testing.T) {
	k := newKit(t)
	file := "Code,Name,Tags,Department\nHS,Harbour Street East,Seating,Cafes\nQY,Quay,,\n"
	p := k.check(file)
	for name, change := range map[string]func(){
		"the file":            func() { file = strings.Replace(file, "East", "West", 1) },
		"a site":              func() { d := details("Harbour Street"); d.Code, d.Postcode = "HS", "NT5"; k.saveSite(k.site, d) },
		"a name is taken":     func() { k.saveSite(testkit.NewID(), details("Quay")) },
		"a tag is there now":  func() { k.tags("Building", model.TagUseSites, "Seating") },
		"a department is new": func() { k.department("Cafes") },
	} {
		change()
		before := k.everything()
		if _, err := k.setup.Import(t.Context(), k.me(), zone, p.Plan, []byte(file)); !errors.Is(err, setup.ErrChanged) {
			t.Errorf("%s: got %v", name, err)
		}
		if k.everything() != before {
			t.Errorf("%s: something was saved", name)
		}
		p = k.check(file)
	}
	k.save(file, p.Plan)
}

func TestTwoImportsAtOnce(t *testing.T) {
	k := newKit(t)
	file := headings
	for i := range 500 {
		file += fmt.Sprintf("Place %d,P%d,,,,,,Cafes,,,,Seating\n", i, i)
	}
	p := k.check(file)
	k.counts(p, 500, 0, 0, 0)
	var group sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		group.Go(func() {
			_, err := k.setup.Import(t.Context(), k.me(), zone, p.Plan, []byte(file))
			results <- err
		})
	}
	group.Wait()
	close(results)
	saved := 0
	for err := range results {
		if err == nil {
			saved++
		} else if !errors.Is(err, setup.ErrChanged) {
			t.Error(err)
		}
	}
	if n := k.count(`SELECT count(*) FROM sites WHERE company_id = ?`, k.company); saved != 1 || n != 503 {
		t.Errorf("%d imports were saved and there are %d sites, want 1 and 503", saved, n)
	}
}

func TestImportOfTheMostRows(t *testing.T) {
	k := newKit(t)
	rows := [][]string{{"Name", "Code", "Address", "Department", "Tags"}}
	for i := range sheets.MaxRows {
		rows = append(rows, []string{fmt.Sprint("Place ", i), fmt.Sprint("P", i), "1 Long Street", fmt.Sprint("Department ", i%20), fmt.Sprint("Tag ", i%50)})
	}
	data, err := sheets.Write(sheets.Excel, 0, "Sites", rows)
	if err != nil {
		t.Fatal(err)
	}
	p := k.check(string(data))
	k.counts(p, sheets.MaxRows, 0, 0, 0)
	if len(p.Rows) != 100 || len(p.NewDepartments) != 20 || len(p.NewTags) != 50 {
		t.Errorf("got %d rows, %d departments and %d tags", len(p.Rows), len(p.NewDepartments), len(p.NewTags))
	}
	if done := k.save(string(data), p.Plan); done.New != sheets.MaxRows {
		t.Errorf("got %+v", done)
	}
	k.counts(k.check(string(data)), 0, 0, sheets.MaxRows, 0)
}

func TestAnImportSeesOnlyItsCompany(t *testing.T) {
	k := newKit(t)
	file := "Name,Code,Department,Tags,Fixer\nElsewhere site,ELSE,Elsewhere department,Elsewhere tag,\nPier,,,,Elsewhere fixer\n"
	p := k.check(file)
	k.counts(p, 1, 0, 0, 1)
	if len(p.NewDepartments) != 1 || len(p.NewTags) != 1 {
		t.Errorf("got %+v", p)
	}
	other := `SELECT (SELECT count(*) FROM sites WHERE company_id = 'other') + (SELECT count(*) FROM departments WHERE company_id = 'other') + (SELECT count(*) FROM tags WHERE company_id = 'other')`
	k.save(file, p.Plan)
	if n := k.count(other); n != 3 {
		t.Errorf("%d things of the other company, want 3", n)
	}
}
