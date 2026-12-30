package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"testing"

	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

func logo(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// upload sends bytes with their sum, as the browser does.
func (a *app) upload(cookie, method, path string, data []byte) *http.Response {
	return a.do(call{method: method, path: path, body: string(data), cookie: cookie, header: map[string]string{"X-Content-Sha256": hash(data)}})
}

func (a *app) count(query string, args ...any) (n int) {
	a.t.Helper()
	if err := a.db.Read.QueryRowContext(a.t.Context(), query, args...).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func (a *app) savedLogo(cookie string) string {
	a.t.Helper()
	id := testkit.NewID()
	if r := a.upload(cookie, "PUT", "/api/setup/logos/"+id, logo(a.t, 60, 20)); r.StatusCode != http.StatusOK {
		a.t.Fatalf("the logo is refused: %s", body(a.t, r))
	}
	return id
}

func TestSetUpOfAnotherCompany(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	other := testkit.Elsewhere(t, a.db)
	theirs := func() string {
		var all string
		if err := a.db.Read.QueryRowContext(t.Context(), `SELECT
			(SELECT group_concat(name || department_id || usual_fixer_id || coalesce(archived_at, '')) FROM sites WHERE company_id = 'other') ||
			(SELECT group_concat(name || logo_id || coalesce(archived_at, '')) FROM departments WHERE company_id = 'other') ||
			(SELECT group_concat(name || email || is_default || coalesce(archived_at, '')) FROM fixers WHERE company_id = 'other') ||
			(SELECT group_concat(name || coalesce(archived_at, '')) FROM tag_categories WHERE company_id = 'other') ||
			(SELECT group_concat(name) FROM tags WHERE company_id = 'other') ||
			(SELECT group_concat(name || is_default || coalesce(archived_at, '')) FROM priorities WHERE company_id = 'other') ||
			(SELECT hex(content) FROM logos WHERE company_id = 'other')`).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	before := theirs()
	mark := logo(t, 40, 20)
	for _, c := range []struct {
		path, id string
		body     any
	}{
		{"/api/setup/departments/%s", other.Department, model.DepartmentDetails{Name: "Ours", ExtraTimeBy: model.ExtraTimeByAdmin}},
		{"/api/setup/departments/%s/archived", other.Department, model.Archive{Archived: true}},
		{"/api/setup/fixers/%s", other.Fixer, model.FixerDetails{Name: "Ours", Email: "ours@northside.example"}},
		{"/api/setup/fixers/%s/archived", other.Fixer, model.Archive{Archived: true}},
		{"/api/setup/priorities/%s", other.Priority, model.PriorityDetails{Name: "Ours", Colour: model.PriorityColourRed}},
		{"/api/setup/priorities/%s/archived", other.Priority, model.Archive{Archived: true}},
		{"/api/setup/tags/%s", other.TagCategory, model.TagCategoryDetails{Name: "Ours", ShownOn: model.TagUseSites, Active: true}},
		{"/api/setup/sites/%s", other.Site, model.SiteDetails{Name: "Ours", TimeZone: "Europe/London"}},
		{"/api/setup/sites/%s/archived", other.Site, model.Archive{Archived: true}},
	} {
		refused(t, a.send(cookie, "PUT", fmt.Sprintf(c.path, c.id), c.body, nil), http.StatusNotFound, "not_found")
		refused(t, a.send(cookie, "PUT", fmt.Sprintf(c.path, "not-an-id"), c.body, nil), http.StatusNotFound, "not_found")
	}
	refused(t, a.upload(cookie, "PUT", "/api/setup/logos/"+other.Logo, mark), http.StatusNotFound, "not_found")
	refused(t, a.do(call{method: "GET", path: "/api/logos/" + other.Logo, cookie: cookie}), http.StatusNotFound, "not_found")

	// Their ids are not taken inside what is ours either.
	mine := a.started(cookie).details.SiteID
	for _, d := range []model.SiteDetails{{DepartmentID: other.Department}, {UsualFixerID: other.Fixer}, {TagIDs: []string{other.Tag}}} {
		d.Name, d.TimeZone = "Ours", "Europe/London"
		refused(t, a.send(cookie, "PUT", "/api/setup/sites/"+mine, d, nil), http.StatusUnprocessableEntity, "invalid_fields")
	}
	if got := theirs(); got != before {
		t.Errorf("it is\n%s\nand was\n%s", got, before)
	}
	for _, path := range []string{"/api/setup", "/api/setup/sites", "/api/setup/sites?archived=true", "/api/setup/sites?tag=" + other.Tag, "/api/bootstrap"} {
		if text := body(t, a.do(call{method: "GET", path: path, cookie: cookie})); strings.Contains(text, "lsewhere") {
			t.Errorf("%s shows another company", path)
		}
	}
}

func TestSettingUp(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	department, fixer, category, tag, site, priority := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	var all model.SetUp
	for range 2 { // each of them sent twice
		a.send(cookie, "PUT", "/api/setup/fixers/"+fixer, model.FixerDetails{Name: "Lock Service", Email: "locks@outside.example", ApprovalRequired: true}, &all)
		a.send(cookie, "PUT", "/api/setup/departments/"+department, model.DepartmentDetails{Name: "Bakery", ExtraTimeBy: model.ExtraTimeByAuditor, FixerIDs: []string{fixer}}, &all)
		a.send(cookie, "PUT", "/api/setup/priorities/"+priority, model.PriorityDetails{Name: "At once", Colour: model.PriorityColourRed, IsDefault: true}, &all)
		a.send(cookie, "PUT", "/api/setup/tags/"+category, model.TagCategoryDetails{Name: "Region", ShownOn: model.TagUseSites, Active: true, Tags: []model.Tag{{ID: tag, Name: "North"}}}, &all)
	}
	if len(all.Departments) != 1 || len(all.Fixers) != 1 || len(all.TagCategories) != 1 || all.Fixers[0].DepartmentID != department || len(all.Priorities) != 4 {
		t.Fatalf("%+v", all)
	}
	details := model.SiteDetails{
		Name: "Quay Side", DepartmentID: department, TimeZone: "Europe/Paris", To: []string{"quay@northside.example"}, TagIDs: []string{tag}, UsualFixerID: fixer,
		Latitude: new(51.5), Longitude: new(-0.1),
	}
	var row model.SiteRow
	for range 2 {
		a.send(cookie, "PUT", "/api/setup/sites/"+site, details, &row)
	}
	var list model.SiteList
	a.send(cookie, "GET", "/api/setup/sites?search=quay&tag="+tag, nil, &list)
	if list.Total != 1 || list.Sites[0].ID != site || list.Sites[0].TimeZone != "Europe/Paris" || !slices.Equal(list.Sites[0].To, details.To) {
		t.Errorf("%+v", list)
	}
	if e := refused(t, a.send(cookie, "PUT", "/api/setup/sites/"+testkit.NewID(), model.SiteDetails{Name: "QUAY SIDE", TimeZone: "Europe/Paris"}, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["name"] != "Another site has this name." || e.Message != e.Fields["name"] {
		t.Errorf("%+v", e)
	}
	for _, archived := range []bool{true, true, false, false} {
		for _, path := range []string{"departments/" + department, "fixers/" + fixer, "priorities/" + priority} {
			a.send(cookie, "PUT", "/api/setup/"+path+"/archived", model.Archive{Archived: archived}, &all)
		}
		a.send(cookie, "PUT", "/api/setup/sites/"+site+"/archived", model.Archive{Archived: archived}, &row)
		if n := a.count(`SELECT count(*) FROM priorities WHERE id = ? AND archived_at IS NOT NULL`, priority); (n == 1) != archived {
			t.Errorf("%d archived priorities, want archived to be %t", n, archived)
		}
		if all.Departments[0].Archived != archived || all.Fixers[0].Archived != archived || row.Archived != archived {
			t.Errorf("archived is %t, %t and %t, want %t", all.Departments[0].Archived, all.Fixers[0].Archived, row.Archived, archived)
		}
	}
}

func TestLogoFromTheBrowser(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	id, good := testkit.NewID(), logo(t, 60, 20)
	path := "/api/setup/logos/" + id
	refused(t, a.do(call{method: "PUT", path: path, body: string(good), cookie: cookie}), http.StatusUnprocessableEntity, "mismatch")
	for name, data := range map[string][]byte{
		"SVG":             []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"HTML":            []byte(`<!doctype html><script>alert(1)</script>`),
		"damaged":         good[:len(good)-20],
		"too many bytes":  make([]byte, setup.MaxLogoSize+1),
		"far too many":    make([]byte, 5*setup.MaxLogoSize),
		"too many pixels": logo(t, 2001, 1),
	} {
		if e := refused(t, a.upload(cookie, "PUT", path, data), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["logoId"] == "" {
			t.Errorf("%s: %+v", name, e)
		}
	}
	for range 2 {
		if r := a.upload(cookie, "PUT", path, good); r.StatusCode != http.StatusOK {
			t.Fatalf("status %d", r.StatusCode)
		}
	}
	r := a.do(call{method: "GET", path: "/api/logos/" + id, cookie: cookie})
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/png" || !strings.Contains(r.Header.Get("Cache-Control"), "private, max-age") || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%d %v", r.StatusCode, r.Header)
	}
	refused(t, a.do(call{method: "GET", path: "/api/logos/" + id}), http.StatusUnauthorized, "not_signed_in")
	refused(t, a.do(call{method: "GET", path: "/api/logos/" + testkit.NewID(), cookie: cookie}), http.StatusNotFound, "not_found")
	var saved model.Branding
	for range 2 {
		a.send(cookie, "PUT", "/api/setup/branding", model.Branding{Name: "Northside Cafes", LogoID: id, BrandColour: "#6b2737"}, &saved)
	}
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	if boot.Company.Name != "Northside Cafes" || boot.Company.LogoID != id || boot.Company.BrandColour != saved.BrandColour {
		t.Errorf("%+v", boot.Company)
	}
}

// What a finished report was made with stays, whatever happens to the company, the department and the site.
func TestAFinishedReportKeepsItsLook(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	path := "/api/audits/" + mine.id
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	was := boot.Sites[0]
	department, first := testkit.NewID(), a.savedLogo(cookie)
	bakery := model.DepartmentDetails{Name: "Bakery", ShortName: "BK", LogoID: first, ExtraTimeBy: model.ExtraTimeByAdmin}
	a.send(cookie, "PUT", "/api/setup/departments/"+department, bakery, &model.SetUp{})
	details := model.SiteDetails{Name: was.Name, Code: was.Code, Address: was.Address, DepartmentID: department, TimeZone: was.TimeZone}
	a.send(cookie, "PUT", "/api/setup/sites/"+was.ID, details, &model.SiteRow{})
	a.send(cookie, "PUT", path+"/finish", mine.finish, &model.AuditReport{})
	before := body(t, a.do(call{method: "GET", path: path, cookie: cookie}))
	var report model.AuditReport
	if err := json.Unmarshal([]byte(before), &report); err != nil {
		t.Fatal(err)
	}
	if report.Company.Name != "Bakery" || report.Company.LogoID != first || report.Company.BrandColour != boot.Company.BrandColour {
		t.Fatalf("%+v", report.Company)
	}

	second := a.savedLogo(cookie)
	bakery.Name, bakery.LogoID = "Kitchens", second
	a.send(cookie, "PUT", "/api/setup/departments/"+department, bakery, &model.SetUp{})
	a.send(cookie, "PUT", "/api/setup/branding", model.Branding{Name: "Other name", LogoID: second, BrandColour: "#6B2737"}, &model.Branding{})
	details.Name, details.DepartmentID = "Other site", ""
	a.send(cookie, "PUT", "/api/setup/sites/"+was.ID, details, &model.SiteRow{})
	a.send(cookie, "PUT", "/api/setup/sites/"+was.ID+"/archived", model.Archive{Archived: true}, &model.SiteRow{})
	a.send(cookie, "PUT", "/api/setup/departments/"+department+"/archived", model.Archive{Archived: true}, &model.SetUp{})
	if after := body(t, a.do(call{method: "GET", path: path, cookie: cookie})); after != before {
		t.Errorf("the report is\n%s\nand was\n%s", after, before)
	}
	if r := a.do(call{method: "GET", path: "/api/logos/" + first, cookie: cookie}); r.StatusCode != http.StatusOK {
		t.Errorf("its logo is %d", r.StatusCode)
	}
}

// A phone started here before the site was archived, and sends everything after that.
func TestAnArchivedSiteTakesWhatIsUnderWay(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	calls, names := a.wholeAudit(cookie)
	var site, audit string
	for id, name := range names {
		switch name {
		case "<site>":
			site = id
		case "<audit>":
			audit = id
		}
	}
	if status := a.do(calls[0]).StatusCode; status != http.StatusOK {
		t.Fatalf("the site is %d", status)
	}
	a.send(cookie, "PUT", "/api/setup/sites/"+site+"/archived", model.Archive{Archived: true}, &model.SiteRow{})
	for _, c := range calls {
		if status := a.do(c).StatusCode; status >= 300 {
			t.Errorf("%s %s is %d", c.method, c.path, status)
		}
	}
	var report model.AuditReport
	a.send(cookie, "GET", "/api/audits/"+audit, nil, &report)
	if report.FinishedAt == nil || report.Site.ID != site {
		t.Errorf("%+v", report.Site)
	}
	if n := a.count(`SELECT count(*) FROM sites WHERE id = ? AND archived_at IS NOT NULL`, site); n != 1 {
		t.Error("the site came back")
	}
}

func TestAnActionNeedsTheApprovalOfItsFixer(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	fixer := testkit.NewID()
	details := model.FixerDetails{Name: "Lock Service", Email: "locks@outside.example", ApprovalRequired: true, IsDefault: true}
	a.send(cookie, "PUT", "/api/setup/fixers/"+fixer, details, &model.SetUp{})
	action, rev := testkit.NewID(), 1
	save := func() {
		a.send(cookie, "PUT", "/api/actions/"+action, model.ActionDetails{
			AuditID: mine.id, QuestionID: mine.content.Sections[0].Groups[0].Questions[0].ID, Text: "Repair the lock", FixerEmail: "Locks@Outside.example", Priority: model.PriorityHigh, DueDate: "2027-01-13", Rev: rev,
		}, &model.ActionDetails{})
		rev++
	}
	save()
	needed := func() int { return a.count(`SELECT approval_required FROM actions WHERE id = ?`, action) }
	if needed() != 1 {
		t.Error("the action does not need approval")
	}
	// It was agreed when the action was made. Another rule for the fixer does not change that.
	details.ApprovalRequired = false
	a.send(cookie, "PUT", "/api/setup/fixers/"+fixer, details, &model.SetUp{})
	a.send(cookie, "PUT", "/api/setup/fixers/"+fixer+"/archived", model.Archive{Archived: true}, &model.SetUp{})
	if needed() != 1 {
		t.Error("the action no longer needs approval")
	}
}

func TestWeeklyReminderSwitch(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	testkit.Elsewhere(t, a.db)
	after := func() (own, theirs string) {
		t.Helper()
		if err := a.db.Read.QueryRowContext(t.Context(), `SELECT (SELECT coalesce(weekly_after, 'off') FROM companies WHERE id <> 'other'), (SELECT coalesce(weekly_after, 'off') FROM companies WHERE id = 'other')`).Scan(&own, &theirs); err != nil {
			t.Fatal(err)
		}
		return own, theirs
	}
	var all model.SetUp
	a.send(cookie, "GET", "/api/setup", nil, &all)
	if all.Weekly.On || all.Weekly.TimeZone == "" {
		t.Fatalf("%+v", all.Weekly)
	}
	var first string
	for _, on := range []bool{true, true, false, false, true} {
		a.send(cookie, "PUT", "/api/setup/weekly", model.WeeklySwitch{On: on}, &all)
		own, theirs := after()
		if all.Weekly.On != on || (own != "off") != on || theirs != "off" {
			t.Errorf("switched to %t: %+v, %s here and %s elsewhere", on, all.Weekly, own, theirs)
		}
		if first == "" {
			first = own
		}
		if on && own < first {
			t.Errorf("counts from %s, before %s", own, first)
		}
	}
}

func TestImportOverHTTP(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	const path = "/api/setup/sites/import"
	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		r := a.do(call{method: "GET", path: "/api/setup/sites/template?type=" + string(kind), cookie: cookie})
		if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="Sites template.`+string(kind)+`"` {
			t.Errorf("%s: %d %v", kind, r.StatusCode, r.Header)
		}
		if table, err := sheets.Read(t.Context(), []byte(body(t, r))); err != nil || table.Kind != kind || table.Rows[0].Cell(0) != "Name *" {
			t.Errorf("%s: %+v, %v", kind, table, err)
		}
	}
	refused(t, a.do(call{method: "GET", path: "/api/setup/sites/template?type=xls", cookie: cookie}), http.StatusNotFound, "not_found")

	file := []byte("Name;Code;Address\nQuay Side;QS;1 Quay Lane\n;NO;\n")
	var preview model.ImportPreview
	check := func(data []byte) {
		t.Helper()
		r := a.upload(cookie, "POST", path+"/check", data)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", r.StatusCode, body(t, r))
		}
		preview = model.ImportPreview{}
		if err := json.NewDecoder(r.Body).Decode(&preview); err != nil {
			t.Fatal(err)
		}
	}
	check(file)
	sites := a.count(`SELECT count(*) FROM sites`)
	if preview.New != 1 || preview.Wrong != 1 {
		t.Fatalf("%+v", preview)
	}
	r := a.upload(cookie, "POST", path+"/wrong", file)
	if text := body(t, r); !strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") || !strings.Contains(text, "Name: Type a name.") {
		t.Errorf("%v %s", r.Header, text)
	}
	for _, step := range []string{"/check", "/wrong", "?plan=" + preview.Plan} {
		refused(t, a.do(call{method: "POST", path: path + step, body: string(file), cookie: cookie}), http.StatusUnprocessableEntity, "mismatch")
		if e := refused(t, a.upload(cookie, "POST", path+step, make([]byte, sheets.MaxSize+1)), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["file"] == "" {
			t.Errorf("%s: %+v", step, e)
		}
	}
	// Another file with the same plan, and the same file after somebody else added the site.
	refused(t, a.upload(cookie, "POST", path+"?plan="+preview.Plan, bytes.Replace(file, []byte("Quay"), []byte("Bay"), 1)), http.StatusConflict, "changed")
	a.send(cookie, "PUT", "/api/sites/"+testkit.NewID(), model.NewSite{Name: "Quay Side", Code: "QS", Address: "1 Quay Side"}, &model.Site{})
	refused(t, a.upload(cookie, "POST", path+"?plan="+preview.Plan, file), http.StatusConflict, "changed")
	if n := a.count(`SELECT count(*) FROM sites`); n != sites+1 {
		t.Errorf("%d sites, want %d", n, sites+1)
	}
	check(file)
	if preview.Changed != 1 || preview.New != 0 {
		t.Fatalf("%+v", preview)
	}
	if r := a.upload(cookie, "POST", path+"?plan="+preview.Plan, file); r.StatusCode != http.StatusOK || body(t, r) != `{"new":0,"changed":1}` {
		t.Errorf("status %d", r.StatusCode)
	}
	refused(t, a.upload(cookie, "POST", path+"?plan="+preview.Plan, file), http.StatusConflict, "changed")
}

func TestImportSchedulesOverHTTP(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	const path = "/api/schedules/import"
	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		r := a.do(call{method: "GET", path: "/api/schedules/template?type=" + string(kind), cookie: cookie})
		if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="Schedules template.`+string(kind)+`"` {
			t.Errorf("%s: %d %v", kind, r.StatusCode, r.Header)
		}
		if table, err := sheets.Read(t.Context(), []byte(body(t, r))); err != nil || table.Kind != kind || table.Rows[0].Cell(0) != "Title *" {
			t.Errorf("%s: %+v, %v", kind, table, err)
		}
	}
	refused(t, a.do(call{method: "GET", path: "/api/schedules/template?type=xls", cookie: cookie}), http.StatusNotFound, "not_found")

	file := []byte("Title;Checklist;Site;People;How often;Start date;Finish by\nRound;Food safety;MR;tom@northside.example;daily;2090-01-31;15:00\nWrong;Food safety;ELSE;someone@elsewhere.example;daily;2090-01-31;15:00\n")
	check := func() (preview model.ScheduleImport) {
		t.Helper()
		r := a.upload(cookie, "POST", path+"/check", file)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", r.StatusCode, body(t, r))
		}
		if err := json.NewDecoder(r.Body).Decode(&preview); err != nil {
			t.Fatal(err)
		}
		return preview
	}
	schedules := a.count(`SELECT count(*) FROM schedules`)
	preview := check()
	if preview.New != 1 || preview.Wrong != 1 {
		t.Fatalf("%+v", preview)
	}
	r := a.upload(cookie, "POST", path+"/wrong", file)
	if text := body(t, r); !strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") || !strings.Contains(text, "There is no site with the code or name ELSE.") || strings.Contains(text, "Round") {
		t.Errorf("%v %s", r.Header, text)
	}
	for _, step := range []string{"/check", "/wrong", "?plan=" + preview.Plan} {
		refused(t, a.do(call{method: "POST", path: path + step, body: string(file), cookie: cookie}), http.StatusUnprocessableEntity, "mismatch")
		if e := refused(t, a.upload(cookie, "POST", path+step, make([]byte, sheets.MaxSize+1)), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["file"] == "" {
			t.Errorf("%s: %+v", step, e)
		}
	}
	refused(t, a.upload(cookie, "POST", path+"?plan="+preview.Plan, bytes.Replace(file, []byte("Round"), []byte("Other"), 1)), http.StatusConflict, "changed")
	if r := a.upload(cookie, "POST", path+"?plan="+preview.Plan, file); r.StatusCode != http.StatusOK || body(t, r) != `{"new":1,"changed":0}` {
		t.Errorf("status %d", r.StatusCode)
	}
	refused(t, a.upload(cookie, "POST", path+"?plan="+preview.Plan, file), http.StatusConflict, "changed")
	if n := a.count(`SELECT count(*) FROM schedules`); n != schedules+1 {
		t.Errorf("%d schedules, want %d", n, schedules+1)
	}
	if preview = check(); preview.New != 0 || preview.Unchanged != 1 {
		t.Errorf("%+v", preview)
	}
}
