package setup_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"audit/internal/companies"
	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/testkit"
)

func TestDepartment(t *testing.T) {
	k := newKit(t)
	fixer := k.fixer(model.FixerDetails{UserID: k.person, IsDefault: true})
	id := testkit.NewID()
	want := model.DepartmentDetails{Name: "Cafes", ShortName: "CF", UsualStart: "07:30", UsualFinish: "18:00", ExtraTimeBy: model.ExtraTimeByAuditor, FixerIDs: []string{fixer}}
	for range 2 {
		out := k.saveDepartment(id, want)
		if len(out.Departments) != 1 || !reflect.DeepEqual(out.Departments[0].DepartmentDetails, want) {
			t.Fatalf("got %+v", out.Departments)
		}
		if f := out.Fixers[0]; f.DepartmentID != id || f.IsDefault {
			t.Errorf("a fixer who moves is the default one of the new department: %+v", f)
		}
	}
	want.FixerIDs = []string{}
	if out := k.saveDepartment(id, want); out.Fixers[0].DepartmentID != "" {
		t.Errorf("the fixer is still there: %+v", out.Fixers[0])
	}

	save := func(d model.DepartmentDetails) error {
		_, err := k.setup.SaveDepartment(t.Context(), k.me(), testkit.NewID(), d)
		return err
	}
	k.refused(save(model.DepartmentDetails{Name: "  "}), "name", "Type a name.")
	k.refused(save(model.DepartmentDetails{Name: "CAFES"}), "name", "Another department has this name.")
	k.refused(save(model.DepartmentDetails{Name: strings.Repeat("a", 201)}), "name", "Use up to 200 characters.")
	k.refused(save(model.DepartmentDetails{ShortName: strings.Repeat("é", 21)}), "shortName", "Use up to 20 characters.")
	k.refused(save(model.DepartmentDetails{UsualStart: "7:30"}), "usualStart", "Type a time such as 07:30.")
	k.refused(save(model.DepartmentDetails{UsualFinish: "24:30"}), "usualFinish", "Type a time such as 07:30.")
	k.refused(save(model.DepartmentDetails{ExtraTimeBy: "nobody"}), "extraTimeBy", "Choose who approves more time.")
	k.refused(save(model.DepartmentDetails{FixerIDs: []string{k.other.Fixer}}), "fixerIds", "Choose the fixers from the list.")
	k.refused(save(model.DepartmentDetails{LogoID: k.other.Logo}), "logoId", "Choose the logo again.")
}

func TestArchiveAndBringBack(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	first := k.department("Kiosks")
	d := details("Harbour Street")
	d.DepartmentID = first
	k.saveSite(k.site, d)

	out, err := k.setup.ArchiveDepartment(ctx, k.me(), first, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Departments[0]; !got.Archived || got.Sites != 1 {
		t.Errorf("got %+v", got)
	}
	if got := k.find(k.site, false); got.DepartmentID != first {
		t.Error("the site is not in its archived department any more")
	}
	k.saveSite(k.site, d) // it can stay there
	d.Name = "New place"
	_, err = k.setup.SaveSite(ctx, k.me(), testkit.NewID(), d)
	k.refused(err, "departmentId", "Choose a department from the list.")

	k.department("KIOSKS")
	_, err = k.setup.ArchiveDepartment(ctx, k.me(), first, false)
	k.refused(err, "name", "Another department is called Kiosks now. Give this one another name first.")
	_, err = k.setup.SaveDepartment(ctx, k.me(), first, model.DepartmentDetails{Name: "kiosks", ExtraTimeBy: "admin"})
	k.refused(err, "name", "Another department has this name.")
	k.saveDepartment(first, model.DepartmentDetails{Name: "Old kiosks", ExtraTimeBy: "admin"})
	for range 2 {
		if out, err = k.setup.ArchiveDepartment(ctx, k.me(), first, false); err != nil || out.Departments[1].Archived {
			t.Errorf("got %+v, %v", out.Departments, err)
		}
	}

	if site, err := k.setup.ArchiveSite(ctx, k.me(), k.site, true); err != nil || !site.Archived {
		t.Fatalf("got %+v, %v", site, err)
	}
	sites, err := companies.Sites(ctx, k.db.Read, k.me(), nil)
	if err != nil || slices.ContainsFunc(sites, func(s model.Site) bool { return s.ID == k.site }) {
		t.Errorf("an archived site is offered for a new audit, %v", err)
	}
	k.find(k.site, true)
	k.saveSite(testkit.NewID(), details("HARBOUR STREET"))
	_, err = k.setup.ArchiveSite(ctx, k.me(), k.site, false)
	k.refused(err, "name", "Another site is called Harbour Street now. Give this one another name first.")
	k.saveSite(k.site, details("Harbour Street East"))
	if site, err := k.setup.ArchiveSite(ctx, k.me(), k.site, false); err != nil || site.Archived {
		t.Errorf("got %+v, %v", site, err)
	}
}

func TestFixer(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	department := k.department("Kiosks")
	outside := testkit.NewID()
	want := model.FixerDetails{Name: "Coldline Repairs", Email: "Repairs@Coldline.example", Cc: []string{"desk@coldline.example"}, DepartmentID: department, ApprovalRequired: true, IsDefault: true}
	for range 2 {
		out := k.saveFixer(outside, want)
		got := out.Fixers[0]
		if got.Email != "repairs@coldline.example" || got.ShownName != "Coldline Repairs" || got.ShownEmail != got.Email {
			t.Fatalf("got %+v", got)
		}
		got.Email = want.Email
		if !reflect.DeepEqual(got.FixerDetails, want) || !slices.Equal(out.Departments[0].FixerIDs, []string{outside}) {
			t.Fatalf("got %+v", out)
		}
	}
	inside := k.fixer(model.FixerDetails{UserID: k.person, Name: "ignored", Email: "ignored"})
	out, err := k.setup.All(ctx, k.me())
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Fixers[1]; got.ID != inside || got.Name != "" || got.Email != "" || got.ShownName != "Tom Lindqvist" || got.ShownEmail != "tom@northside.example" {
		t.Errorf("got %+v", got)
	}

	save := func(f model.FixerDetails) error {
		_, err := k.setup.SaveFixer(ctx, k.me(), testkit.NewID(), f)
		return err
	}
	someone := model.FixerDetails{Name: "Someone", Email: "someone@fix.example"}
	with := func(change func(f *model.FixerDetails)) model.FixerDetails {
		f := someone
		change(&f)
		return f
	}
	k.refused(save(model.FixerDetails{Name: "Someone"}), "email", "Type an email address.")
	k.refused(save(model.FixerDetails{Email: someone.Email}), "name", "Type a name.")
	k.refused(save(model.FixerDetails{UserID: k.person}), "userId", "This person is a fixer already.")
	k.refused(save(model.FixerDetails{UserID: k.other.Person}), "userId", "Choose a person from the list.")
	k.refused(save(with(func(f *model.FixerDetails) { f.Name = "COLDLINE repairs" })), "name", "Another fixer has this name.")
	k.refused(save(with(func(f *model.FixerDetails) { f.Email = "REPAIRS@coldline.example" })), "email", "Another fixer has this email.")
	k.refused(save(with(func(f *model.FixerDetails) { f.Email = "tom@northside.example" })), "email", "This is the email of Tom Lindqvist. Choose them under Person.")
	k.refused(save(with(func(f *model.FixerDetails) { f.Cc = []string{"nobody"} })), "cc", "Type a full email, like name@example.com.")
	k.refused(save(with(func(f *model.FixerDetails) { f.Cc = []string{"someone@fix.example"} })), "cc", "That email is already in the list.")
	k.refused(save(with(func(f *model.FixerDetails) { f.DepartmentID = k.other.Department })), "departmentId", "Choose a department from the list.")

	if _, err := k.setup.ArchiveFixer(ctx, k.me(), outside, true); err != nil {
		t.Fatal(err)
	}
	again := k.fixer(model.FixerDetails{Name: "Coldline Repairs", Email: "new@coldline.example"})
	_, err = k.setup.ArchiveFixer(ctx, k.me(), outside, false)
	k.refused(err, "name", "Another fixer has this name. Change this one first.")
	k.saveFixer(again, model.FixerDetails{Name: "Coldline North", Email: "new@coldline.example"})
	if out, err = k.setup.ArchiveFixer(ctx, k.me(), outside, false); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(out.Fixers, func(f model.FixerRow) bool { return f.ID == outside }); out.Fixers[i].Archived || out.Fixers[i].IsDefault {
		t.Errorf("got %+v", out.Fixers[i])
	}
}

func TestOneDefaultFixer(t *testing.T) {
	k := newKit(t)
	department := k.department("Kiosks")
	var ids []string
	for i := range 8 {
		ids = append(ids, k.fixer(model.FixerDetails{Name: fmt.Sprint("Fixer ", i), Email: fmt.Sprintf("fixer%d@fix.example", i)}))
	}
	var group sync.WaitGroup
	for i, id := range ids {
		group.Go(func() {
			f := model.FixerDetails{Name: fmt.Sprint("Fixer ", i), Email: fmt.Sprintf("fixer%d@fix.example", i), IsDefault: true}
			if i%2 == 1 {
				f.DepartmentID = department
			}
			if _, err := k.setup.SaveFixer(t.Context(), k.me(), id, f); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for _, where := range []string{"IS NULL", "IS NOT NULL"} {
		if n := k.count(`SELECT count(*) FROM fixers WHERE company_id = ? AND is_default = 1 AND department_id `+where, k.company); n != 1 {
			t.Errorf("%d default fixers where the department %s, want 1", n, where)
		}
	}
	// The database holds it too, whatever the code does.
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE fixers SET is_default = 1 WHERE company_id = ? AND department_id IS NULL`, k.company); err == nil {
		t.Error("the database took two default fixers")
	}
}

func TestNamesAreUniqueInTheDatabase(t *testing.T) {
	k := newKit(t)
	var group sync.WaitGroup
	taken := make(chan error, 8)
	for range 8 {
		group.Go(func() {
			_, err := k.setup.SaveSite(t.Context(), k.me(), testkit.NewID(), details("École"))
			taken <- err
		})
	}
	group.Wait()
	close(taken)
	refused := 0
	for err := range taken {
		if err != nil {
			k.refused(err, "name", "Another site has this name.")
			refused++
		}
	}
	if refused != 7 {
		t.Errorf("%d of 8 were refused, want 7", refused)
	}
	d := details("éCOLE")
	_, err := k.setup.SaveSite(t.Context(), k.me(), testkit.NewID(), d)
	k.refused(err, "name", "Another site has this name.")
}

func TestTags(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	category, tags := k.tags("Building", model.TagUseSites, "Seating", "Gas kitchen")
	save := func(id string, d model.TagCategoryDetails) (model.SetUp, error) {
		return k.setup.SaveTagCategory(ctx, k.me(), id, d)
	}
	// They swap their names, one is added, and the one that is not listed stays.
	added := model.Tag{ID: testkit.NewID(), Name: "Waterfront"}
	if _, err := save(category, model.TagCategoryDetails{Name: "Building", ShownOn: "sites", Active: true, Tags: []model.Tag{added}}); err != nil {
		t.Fatal(err)
	}
	swapped := []model.Tag{{ID: tags[0].ID, Name: tags[1].Name}, {ID: tags[1].ID, Name: tags[0].Name}}
	out, err := save(category, model.TagCategoryDetails{Name: "Buildings", Description: "What is there", ShownOn: "sites", Active: true, Tags: swapped})
	if err != nil {
		t.Fatal(err)
	}
	want := model.TagCategoryDetails{Name: "Buildings", Description: "What is there", ShownOn: "sites", Active: true, Tags: []model.Tag{swapped[0], swapped[1], added}}
	if len(out.TagCategories) != 1 || !reflect.DeepEqual(out.TagCategories[0].TagCategoryDetails, want) {
		t.Fatalf("got %+v", out.TagCategories)
	}

	people, _ := k.tags("Skills", model.TagUsePeople, "First aid")
	double := model.Tag{ID: testkit.NewID(), Name: "SEATING"}
	_, err = save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "people", Active: true, Tags: []model.Tag{double}})
	k.refused(err, double.ID, "There is a tag with this name in Buildings.")
	_, err = save(people, model.TagCategoryDetails{Name: "buildings", ShownOn: "people", Active: true})
	k.refused(err, "name", "Another category has this name.")
	_, err = save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "cars", Active: true})
	k.refused(err, "shownOn", "Choose what the tags are for.")
	empty := model.Tag{ID: testkit.NewID()}
	_, err = save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "people", Active: true, Tags: []model.Tag{empty}})
	k.refused(err, empty.ID, "Type a name.")
	for what, id := range map[string]string{"a tag of another category": tags[0].ID, "a tag of another company": k.other.Tag} {
		_, err = save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "people", Active: true, Tags: []model.Tag{{ID: id, Name: "Mine now"}}})
		k.notFound(what, err)
	}

	// A site keeps a tag that nobody can choose any more, until it can be chosen again.
	d := details("Harbour Street")
	d.TagIDs = []string{tags[0].ID, added.ID}
	k.saveSite(k.site, d)
	added.Archived = true
	if _, err := save(category, model.TagCategoryDetails{Name: "Buildings", ShownOn: "sites", Active: true, Tags: []model.Tag{added}}); err != nil {
		t.Fatal(err)
	}
	d.TagIDs = nil
	if site := k.saveSite(k.site, d); !slices.Equal(site.TagIDs, []string{added.ID}) {
		t.Errorf("got the tags %v", site.TagIDs)
	}
	d.Name, d.TagIDs = "New place", []string{added.ID}
	_, err = k.setup.SaveSite(ctx, k.me(), testkit.NewID(), d)
	k.refused(err, "tagIds", "Choose the tags from the list.")

	// Not active, and back while another one has the name.
	if _, err := save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "people"}); err != nil {
		t.Fatal(err)
	}
	k.tags("Skills", model.TagUseReports)
	_, err = save(people, model.TagCategoryDetails{Name: "Skills", ShownOn: "people", Active: true})
	k.refused(err, "name", "Another category has this name.")
}

func TestSite(t *testing.T) {
	k := newKit(t)
	department := k.department("Kiosks")
	fixer := k.fixer(model.FixerDetails{UserID: k.person})
	_, tags := k.tags("Building", model.TagUseSites, "Seating")
	id := testkit.NewID()
	want := model.SiteDetails{
		Name: "Quay", DepartmentID: department, Code: "LON-CENTRAL-014-EAST", Address: "1 Quay", Postcode: "NT1", TimeZone: "Europe/Paris", Latitude: new(55.0), Longitude: new(-1.5),
		To: []string{"a@northside.example"}, Cc: []string{"b@northside.example"}, Bcc: []string{"c@northside.example"}, TagIDs: []string{tags[0].ID}, UsualFixerID: fixer,
	}
	for range 2 {
		if got := k.saveSite(id, want); !reflect.DeepEqual(got.SiteDetails, want) || got.LastResult != model.ResultNone || got.UsualAuditor != "" {
			t.Fatalf("got %+v", got)
		}
	}
	want.To, want.Cc, want.Bcc, want.Latitude, want.Longitude, want.UsualFixerID = []string{}, []string{}, []string{}, nil, nil, ""
	if got := k.saveSite(id, want); !reflect.DeepEqual(got.SiteDetails, want) {
		t.Fatalf("got %+v", got)
	}

	for _, wrong := range []struct {
		change         func(d *model.SiteDetails)
		field, message string
	}{
		{func(d *model.SiteDetails) { d.Name = "" }, "name", "Type a name."},
		{func(d *model.SiteDetails) { d.Code = strings.Repeat("1", 21) }, "code", "Use up to 20 characters."},
		{func(d *model.SiteDetails) { d.Address = strings.Repeat("a", 501) }, "address", "Use up to 500 characters."},
		{func(d *model.SiteDetails) { d.Postcode = strings.Repeat("a", 21) }, "postcode", "Use up to 20 characters."},
		{func(d *model.SiteDetails) { d.TimeZone = "" }, "timeZone", "Choose a time zone from the list."},
		{func(d *model.SiteDetails) { d.TimeZone = "Local" }, "timeZone", "Choose a time zone from the list."},
		{func(d *model.SiteDetails) { d.TimeZone = "../../etc/passwd" }, "timeZone", "Choose a time zone from the list."},
		{func(d *model.SiteDetails) { d.Latitude = nil }, "latitude", "Type the latitude too."},
		{func(d *model.SiteDetails) { d.Longitude = nil }, "longitude", "Type the longitude too."},
		{func(d *model.SiteDetails) { d.Latitude = new(90.1) }, "latitude", "Type a number from -90 to 90."},
		{func(d *model.SiteDetails) { d.Longitude = new(-180.1) }, "longitude", "Type a number from -180 to 180."},
		{func(d *model.SiteDetails) { d.To = []string{"nobody"} }, "to", "Type a full email, like name@example.com."},
		{func(d *model.SiteDetails) {
			d.To, d.Bcc = []string{"a@northside.example"}, []string{"A@northside.example"}
		}, "bcc", "That email is already in the list."},
		{func(d *model.SiteDetails) { d.DepartmentID = k.other.Department }, "departmentId", "Choose a department from the list."},
		{func(d *model.SiteDetails) { d.UsualFixerID = k.other.Fixer }, "usualFixerId", "Choose a fixer from the list."},
		{func(d *model.SiteDetails) { d.TagIDs = []string{k.other.Tag} }, "tagIds", "Choose the tags from the list."},
	} {
		d := want
		d.Latitude, d.Longitude = new(1.0), new(1.0)
		wrong.change(&d)
		_, err := k.setup.SaveSite(t.Context(), k.me(), id, d)
		k.refused(err, wrong.field, wrong.message)
	}
}

func TestSiteList(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	_, tags := k.tags("Building", model.TagUseSites, "Seating")
	for i := range 60 {
		d := details(fmt.Sprintf("Place %02d", i))
		d.Address = fmt.Sprintf("%d Église Row", i)
		if i%2 == 0 {
			d.TagIDs = []string{tags[0].ID}
		}
		k.saveSite(testkit.NewID(), d)
	}
	for _, test := range []struct {
		filter      setup.SiteFilter
		first       string
		rows, total int
	}{
		{setup.SiteFilter{}, "Harbour Street", 50, 63},
		{setup.SiteFilter{Page: 1}, "Place 48", 13, 63},
		{setup.SiteFilter{Page: 9}, "", 0, 63},
		{setup.SiteFilter{Search: "  ROW église 07 "}, "Place 07", 1, 1},
		{setup.SiteFilter{Search: "sk"}, "Station Kiosk", 1, 1},
		{setup.SiteFilter{Search: "100%"}, "", 0, 0},
		{setup.SiteFilter{TagID: tags[0].ID}, "Place 00", 30, 30},
		{setup.SiteFilter{TagID: tags[0].ID, Search: "place 1"}, "Place 10", 5, 5},
		{setup.SiteFilter{TagID: k.other.Tag}, "", 0, 0},
		{setup.SiteFilter{Archived: true}, "", 0, 0},
		{setup.SiteFilter{Search: "Elsewhere"}, "", 0, 0},
	} {
		got, err := k.setup.Sites(ctx, k.me(), test.filter)
		if err != nil {
			t.Fatal(err)
		}
		if got.Total != test.total || len(got.Sites) != test.rows || test.rows > 0 && got.Sites[0].Name != test.first {
			t.Errorf("%+v: got %d of %d sites, %+v", test.filter, len(got.Sites), got.Total, got.Sites)
		}
	}
}

func TestTheLastScoreComesFromFinishedAudits(t *testing.T) {
	k := newKit(t)
	var version string
	k.get(`SELECT current_version_id FROM checklists WHERE company_id = ? LIMIT 1`, &version, k.company)
	add := func(person, date, status string, score int, result model.Result) {
		if _, err := k.db.Write.ExecContext(t.Context(),
			`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, status, started_at, finished_at, rev, score, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, iif(? = 'finished', ?, NULL), 1, ?, ?, 0, 0, 0, 0, '[]', '[]', ?, ?)`,
			testkit.NewID(), k.company, version, k.site, person, date, status, date, status, date, score, result, date, date); err != nil {
			t.Fatal(err)
		}
	}
	add(k.owner, "2027-01-03", "finished", 90, model.ResultPassed)
	add(k.owner, "2027-01-04", "finished", 80, model.ResultPassed)
	add(k.person, "2027-01-05", "finished", 41, model.ResultFailed)
	add(k.person, "2027-01-06", "in_progress", 100, model.ResultPassed)
	add(k.person, "2027-01-07", "in_progress", 100, model.ResultPassed)
	got := k.find(k.site, false)
	if got.UsualAuditor != "Amara Osei" || got.LastDate != "2027-01-05" || *got.LastScore != 41 || got.LastResult != model.ResultFailed {
		t.Errorf("got %+v", got)
	}
}

// picture is a PNG of this size.
func picture(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestBranding(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	logo := testkit.NewID()
	good := picture(t, 40, 20)
	for range 2 {
		if _, err := k.setup.SaveLogo(ctx, k.me(), logo, sum(good), good); err != nil {
			t.Fatal(err)
		}
	}
	if kind, content, err := companies.Logo(ctx, k.db.Read, k.company, logo); err != nil || kind != "image/png" || len(content) == 0 {
		t.Errorf("got %s, %d bytes, %v", kind, len(content), err)
	}
	for name, test := range map[string]struct {
		data    []byte
		message string
	}{
		"SVG":             {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "This is not a PNG or JPG that can be opened. Choose another file."},
		"HTML":            {[]byte(`<!doctype html><script>alert(1)</script>`), "This is not a PNG or JPG that can be opened. Choose another file."},
		"nothing":         {nil, "This is not a PNG or JPG that can be opened. Choose another file."},
		"damaged":         {good[:len(good)-30], "This is not a PNG or JPG that can be opened. Choose another file."},
		"too many bytes":  {make([]byte, setup.MaxLogoSize+1), "This file is too large. Choose one of up to 150 KB."},
		"too many pixels": {picture(t, 2001, 1), "This picture is too large. Choose one of up to 2000 pixels on each side."},
	} {
		if _, err := k.setup.SaveLogo(ctx, k.me(), testkit.NewID(), sum(test.data), test.data); err == nil {
			t.Errorf("%s: taken", name)
		} else {
			k.refused(err, "logoId", test.message)
		}
	}
	if _, err := k.setup.SaveLogo(ctx, k.me(), testkit.NewID(), sum(good), good[1:]); !errors.Is(err, setup.ErrMismatch) {
		t.Errorf("got %v", err)
	}
	if n := k.count(`SELECT count(*) FROM logos WHERE company_id = ?`, k.company); n != 1 {
		t.Errorf("%d logos are kept, want 1", n)
	}

	want := model.Branding{Name: "Northside Cafes", LogoID: logo, BrandColour: "#6B2737"}
	for range 2 {
		if got, err := k.setup.SaveBranding(ctx, k.me(), want); err != nil || got != want {
			t.Errorf("got %+v, %v", got, err)
		}
	}
	if c, err := companies.Get(ctx, k.db.Read, k.company); err != nil || c.Name != want.Name || c.LogoID != logo || c.BrandColour != want.BrandColour {
		t.Errorf("got %+v, %v", c, err)
	}
	for _, wrong := range []struct {
		b              model.Branding
		field, message string
	}{
		{model.Branding{BrandColour: "#6B2737"}, "name", "Type a name."},
		{model.Branding{Name: "A", BrandColour: "red"}, "brandColour", "Use a hex colour, like #1F3A5F."},
		{model.Branding{Name: "A", BrandColour: "#6B2737", LogoID: k.other.Logo}, "logoId", "Choose the logo again."},
	} {
		_, err := k.setup.SaveBranding(ctx, k.me(), wrong.b)
		k.refused(err, wrong.field, wrong.message)
	}
}

func TestAnotherCompanyIsNotThere(t *testing.T) {
	k := newKit(t)
	ctx := t.Context()
	before := k.everything()
	_, err := k.setup.SaveDepartment(ctx, k.me(), k.other.Department, model.DepartmentDetails{Name: "Mine", ExtraTimeBy: "admin"})
	k.notFound("department", err)
	_, err = k.setup.ArchiveDepartment(ctx, k.me(), k.other.Department, true)
	k.notFound("archive a department", err)
	_, err = k.setup.SaveFixer(ctx, k.me(), k.other.Fixer, model.FixerDetails{Name: "Mine", Email: "a@b.example"})
	k.notFound("fixer", err)
	_, err = k.setup.ArchiveFixer(ctx, k.me(), k.other.Fixer, true)
	k.notFound("archive a fixer", err)
	_, err = k.setup.SavePriority(ctx, k.me(), k.other.Priority, model.PriorityDetails{Name: "Mine", Colour: "red"})
	k.notFound("priority", err)
	_, err = k.setup.ArchivePriority(ctx, k.me(), k.other.Priority, true)
	k.notFound("archive a priority", err)
	_, err = k.setup.SavePriority(ctx, k.me(), testkit.NewID(), model.PriorityDetails{Name: "Mine", Colour: "red", ChecklistID: "other-list"})
	k.refused(err, "checklistId", "Choose a checklist from the list.")
	_, err = k.setup.SaveTagCategory(ctx, k.me(), k.other.TagCategory, model.TagCategoryDetails{Name: "Mine", ShownOn: "sites"})
	k.notFound("tag category", err)
	_, err = k.setup.SaveSite(ctx, k.me(), k.other.Site, details("Mine"))
	k.notFound("site", err)
	_, err = k.setup.ArchiveSite(ctx, k.me(), k.other.Site, true)
	k.notFound("archive a site", err)
	good := picture(t, 4, 4)
	_, err = k.setup.SaveLogo(ctx, k.me(), k.other.Logo, sum(good), good)
	k.notFound("logo", err)
	if _, _, err := companies.Logo(ctx, k.db.Read, k.company, k.other.Logo); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("logo of another company: %v", err)
	}
	for what, archive := range map[string]func() error{
		"department": func() error { _, err := k.setup.ArchiveDepartment(ctx, k.me(), testkit.NewID(), true); return err },
		"fixer":      func() error { _, err := k.setup.ArchiveFixer(ctx, k.me(), testkit.NewID(), true); return err },
		"priority":   func() error { _, err := k.setup.ArchivePriority(ctx, k.me(), testkit.NewID(), true); return err },
		"site":       func() error { _, err := k.setup.ArchiveSite(ctx, k.me(), testkit.NewID(), true); return err },
	} {
		k.notFound("a "+what+" that does not exist", archive())
	}
	if k.everything() != before {
		t.Error("something changed")
	}
	if out, err := k.setup.All(ctx, k.me()); err != nil || len(out.Departments)+len(out.Fixers)+len(out.TagCategories) != 0 || len(out.Priorities) != 3 || len(out.Checklists) != 3 {
		t.Errorf("got %+v, %v", out, err)
	}
}
