package setup_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (k *kit) list(name string) (id string) {
	k.Helper()
	k.get(`SELECT id FROM checklists WHERE company_id = ? AND name = ?`, &id, k.company, name)
	return id
}

func (k *kit) field(f model.ExtraFieldDetails) string {
	k.Helper()
	id := testkit.NewID()
	if _, err := k.setup.SaveField(k.Context(), k.me(), id, f); err != nil {
		k.Fatal(err)
	}
	return id
}

// fieldRow is an extra field as somebody has it in the rules, or nil.
func (k *kit) fieldRow(who access.Person, id string) *model.ExtraFieldRow {
	k.Helper()
	all, err := k.setup.All(k.Context(), who)
	if err != nil {
		k.Fatal(err)
	}
	for _, f := range all.ExtraFields {
		if f.ID == id {
			return &f
		}
	}
	return nil
}

func text(name string) model.ExtraFieldDetails {
	return model.ExtraFieldDetails{Name: name, Label: name, Type: model.FieldTypeText}
}

func TestExtraField(t *testing.T) {
	k := newKit(t)
	food, kiosks := k.list("Food safety"), k.department("Kiosks")
	want := model.ExtraFieldDetails{ChecklistID: food, DepartmentID: kiosks, Name: " Shift \n type ", Label: " Shift ", Type: model.FieldTypeList, Choices: []string{" Early ", "Late", "", "Early", "early"}, InList: true, Required: true}
	id := k.field(want)
	want.Name, want.Label, want.Choices = "Shift type", "Shift", []string{"Early", "Late", "early"}
	if got := k.fieldRow(k.me(), id); got == nil || got.Archived || got.Version != 1 || !reflect.DeepEqual(got.ExtraFieldDetails, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	before := k.everything()
	if _, err := k.setup.SaveField(t.Context(), k.me(), id, want); err != nil {
		t.Fatal(err)
	}
	if k.everything() != before {
		t.Error("the same again changed something")
	}
	for _, c := range []struct {
		change         func(*model.ExtraFieldDetails)
		field, message string
	}{
		{func(f *model.ExtraFieldDetails) { f.Name = " " }, "name", "Type a field name."},
		{func(f *model.ExtraFieldDetails) { f.Name = "SHIFT type" }, "name", "This field name is already used."},
		{func(f *model.ExtraFieldDetails) { f.Name, f.ChecklistID = "shift TYPE", "" }, "name", "This field name is already used."},
		{func(f *model.ExtraFieldDetails) { f.Name = strings.Repeat("ü", 201) }, "name", "Use up to 200 characters."},
		{func(f *model.ExtraFieldDetails) { f.Label = "" }, "label", "Type a label."},
		{func(f *model.ExtraFieldDetails) { f.Label = strings.Repeat("x", 201) }, "label", "Use up to 200 characters."},
		{func(f *model.ExtraFieldDetails) { f.Type = "date" }, "type", "Pick a type."},
		{func(f *model.ExtraFieldDetails) { f.Type = "" }, "type", "Pick a type."},
		{func(f *model.ExtraFieldDetails) { f.Choices = []string{"One", " One "} }, "choices", "Type at least two choices."},
		{func(f *model.ExtraFieldDetails) { f.Choices = []string{"One", strings.Repeat("x", 201)} }, "choices", "Use up to 200 characters."},
		{func(f *model.ExtraFieldDetails) { f.Choices = numbered(101) }, "choices", "Use up to 100 choices."},
		{func(f *model.ExtraFieldDetails) { f.ChecklistID = "other-list" }, "checklistId", "Choose a checklist from the list."},
		{func(f *model.ExtraFieldDetails) { f.DepartmentID = "none" }, "departmentId", "Choose a department from the list."},
	} {
		f := want
		f.Name = "Another"
		c.change(&f)
		_, err := k.setup.SaveField(t.Context(), k.me(), testkit.NewID(), f)
		k.refused(err, c.field, c.message)
	}
	if k.everything() != before {
		t.Error("something changed")
	}

	// Its place changes no version, and what people see does. Choices are only for a list.
	want.ChecklistID, want.InList = "", false
	for i, change := range []func(){func() {}, func() { want.Label = "Which shift" }, func() { want.Choices = []string{"Early", "Late"} }, func() { want.Type = model.FieldTypeText }} {
		change()
		if _, err := k.setup.SaveField(t.Context(), k.me(), id, want); err != nil {
			t.Fatal(err)
		}
		if want.Type != model.FieldTypeList {
			want.Choices = []string{}
		}
		if got := k.fieldRow(k.me(), id); got.Version != i+1 || !reflect.DeepEqual(got.ExtraFieldDetails, want) {
			t.Errorf("got %+v, want version %d of %+v", got, i+1, want)
		}
	}
	if n := k.count(`SELECT count(*) FROM extra_field_versions WHERE field_id = ?`, id); n != 4 {
		t.Errorf("%d versions are kept, want 4", n)
	}
	phone, err := companies.ExtraFields(t.Context(), k.db.Read, k.me(), nil)
	if err != nil || len(phone) != 1 || phone[0].ID != id || phone[0].Version != 4 || phone[0].Label != "Which shift" || !phone[0].Required {
		t.Errorf("phones have %+v, %v", phone, err)
	}
}

func numbered(n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprint("Choice ", i))
	}
	return out
}

func TestArchiveField(t *testing.T) {
	k := newKit(t)
	archive := func(id string, archived bool) error {
		_, err := k.setup.ArchiveField(t.Context(), k.me(), id, archived)
		return err
	}
	id := k.field(text("Contract"))
	for range 2 {
		if err := archive(id, true); err != nil {
			t.Fatal(err)
		}
	}
	if phone, err := companies.ExtraFields(t.Context(), k.db.Read, k.me(), nil); err != nil || len(phone) != 0 || !k.fieldRow(k.me(), id).Archived {
		t.Errorf("phones have %+v, %v", phone, err)
	}
	again := k.field(text("contract"))
	k.refused(archive(id, false), "name", "Another field is called Contract now. Give this one another name first.")
	if err := archive(again, true); err != nil {
		t.Fatal(err)
	}
	if err := archive(id, false); err != nil || k.fieldRow(k.me(), id).Archived {
		t.Error(err)
	}
	k.notFound("no such field", archive(testkit.NewID(), true))
	k.notFound("no id", archive("x", true))
}

// A checklist asks for at most 20, those for every checklist among them.
func TestTooManyFields(t *testing.T) {
	k := newKit(t)
	food, fire := k.list("Food safety"), k.list("Fire safety")
	of := func(name, checklist string) model.ExtraFieldDetails {
		f := text(name)
		f.ChecklistID = checklist
		return f
	}
	var one string
	for i := range 12 {
		one = k.field(of(fmt.Sprint("Food ", i), food))
	}
	for i := range 8 {
		k.field(of(fmt.Sprint("All ", i), ""))
	}
	for _, checklist := range []string{food, ""} {
		_, err := k.setup.SaveField(t.Context(), k.me(), testkit.NewID(), of("Too many", checklist))
		k.refused(err, "checklistId", "This checklist already has 20 extra fields. Archive one first.")
	}
	k.field(of("Fire", fire))
	if _, err := k.setup.SaveField(t.Context(), k.me(), one, of("Another name", food)); err != nil {
		t.Errorf("one of the 20 cannot change: %v", err)
	}
	if _, err := k.setup.ArchiveField(t.Context(), k.me(), one, true); err != nil {
		t.Fatal(err)
	}
	k.field(of("The last one", ""))
	_, err := k.setup.ArchiveField(t.Context(), k.me(), one, false)
	k.refused(err, "checklistId", "This checklist already has 20 extra fields. Archive one first.")
}

func TestReportTag(t *testing.T) {
	k := newKit(t)
	food, fire := k.list("Food safety"), k.list("Fire safety")
	save := func(id string, d model.ReportTagDetails) error {
		_, err := k.setup.SaveReportTag(t.Context(), k.me(), id, d)
		return err
	}
	row := func(id string) (row model.ReportTagRow) {
		t.Helper()
		all, err := k.setup.All(t.Context(), k.me())
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all.ReportTags, func(r model.ReportTagRow) bool { return r.ID == id })
		if i < 0 {
			t.Fatalf("no tag %s in %+v", id, all.ReportTags)
		}
		return all.ReportTags[i]
	}
	id, want := testkit.NewID(), model.ReportTagDetails{ChecklistID: food, Code: " HYG ", Description: " Hygiene \n of people "}
	if err := save(id, want); err != nil {
		t.Fatal(err)
	}
	want.Code, want.Description = "HYG", "Hygiene of people"
	if got := row(id); got.Archived || got.ReportTagDetails != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	before := k.everything()
	if err := save(id, want); err != nil || k.everything() != before {
		t.Errorf("the same again: %v", err)
	}
	for _, c := range []struct {
		id             string
		change         func(*model.ReportTagDetails)
		field, message string
	}{
		{"", func(d *model.ReportTagDetails) { d.Code = " " }, "code", "Type a code."},
		{"", func(d *model.ReportTagDetails) { d.Code = "ninechars" }, "code", "Use up to 8 characters."},
		{"", func(d *model.ReportTagDetails) { d.Code = "hyg" }, "code", "This code is already used."},
		{"", func(d *model.ReportTagDetails) { d.Code, d.ChecklistID = "hyg", "" }, "code", "This code is already used."},
		{"", func(d *model.ReportTagDetails) { d.Description = "" }, "description", "Type a description."},
		{"", func(d *model.ReportTagDetails) { d.Description = strings.Repeat("x", 201) }, "description", "Use up to 200 characters."},
		{"", func(d *model.ReportTagDetails) { d.ChecklistID = "other-list" }, "checklistId", "Choose a checklist from the list."},
		{id, func(d *model.ReportTagDetails) { d.Code = "HYGI" }, "code", "A code cannot change. Add another tag."},
		{id, func(d *model.ReportTagDetails) { d.ChecklistID = fire }, "checklistId", "The checklist of a tag cannot change. Add another tag."},
		{id, func(d *model.ReportTagDetails) { d.Description = "" }, "description", "Type a description."},
	} {
		d := want
		if c.id == "" {
			c.id, d.Code = testkit.NewID(), "NEW"
		}
		c.change(&d)
		k.refused(save(c.id, d), c.field, c.message)
	}
	if k.everything() != before {
		t.Error("something changed")
	}
	// Another checklist can have the same code.
	if err := save(testkit.NewID(), model.ReportTagDetails{ChecklistID: fire, Code: "HYG", Description: "Hygiene"}); err != nil {
		t.Error(err)
	}
	archive := func(id string, archived bool) error {
		_, err := k.setup.ArchiveReportTag(t.Context(), k.me(), id, archived)
		return err
	}
	if err := archive(id, true); err != nil || !row(id).Archived {
		t.Error(err)
	}
	again := testkit.NewID()
	if err := save(again, want); err != nil {
		t.Fatal(err)
	}
	k.refused(archive(id, false), "code", "Another tag has the code HYG now. Archive that one first.")
	if err := errors.Join(archive(again, true), archive(id, false)); err != nil || row(id).Archived {
		t.Error(err)
	}
	k.notFound("no such tag", archive(testkit.NewID(), true))
}

func TestWhoChangesFieldsAndTags(t *testing.T) {
	k := newKit(t)
	food, fire, kiosks, bakery := k.list("Food safety"), k.list("Fire safety"), k.department("Kiosks"), k.department("Bakery")
	of := func(name, checklist, department string) model.ExtraFieldDetails {
		f := text(name)
		f.ChecklistID, f.DepartmentID = checklist, department
		return f
	}
	forAll, forFood, forFire := k.field(of("All", "", "")), k.field(of("Food", food, "")), k.field(of("Fire", fire, ""))
	tag := func(checklist string) string {
		id := testkit.NewID()
		if _, err := k.setup.SaveReportTag(t.Context(), k.me(), id, model.ReportTagDetails{ChecklistID: checklist, Code: "T" + id[len(id)-6:], Description: "Tag"}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	allTag, foodTag, fireTag := tag(""), tag(food), tag(fire)
	saveField := func(who access.Person, id string, f model.ExtraFieldDetails) error {
		_, err := k.setup.SaveField(t.Context(), who, id, f)
		return err
	}
	saveTag := func(who access.Person, id, checklist, code string) error {
		_, err := k.setup.SaveReportTag(t.Context(), who, id, model.ReportTagDetails{ChecklistID: checklist, Code: code, Description: "Changed"})
		return err
	}
	auditor := testkit.Who(t, k.db, k.person)
	if err := saveField(auditor, testkit.NewID(), of("Theirs", food, "")); !errors.Is(err, access.ErrNotAllowed) {
		t.Errorf("an auditor: %v", err)
	}

	for _, query := range []string{
		`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?1`,
		`INSERT INTO user_places (user_id, checklist_id) SELECT ?1, '` + food + `'`,
	} {
		if _, err := k.db.Write.ExecContext(t.Context(), query, k.person); err != nil {
			t.Fatal(err)
		}
	}
	narrow := testkit.Who(t, k.db, k.person)
	if k.fieldRow(narrow, forFire) != nil || k.fieldRow(narrow, forAll) == nil || k.fieldRow(narrow, forFood) == nil {
		t.Error("they see other fields than those of their checklist and of every one")
	}
	all, err := k.setup.All(t.Context(), narrow)
	if err != nil || !slices.ContainsFunc(all.ReportTags, func(r model.ReportTagRow) bool { return r.ID == foodTag }) || slices.ContainsFunc(all.ReportTags, func(r model.ReportTagRow) bool { return r.ID == fireTag }) {
		t.Errorf("they have the tags %+v, %v", all.ReportTags, err)
	}
	for name, err := range map[string]error{"a field of another checklist": saveField(narrow, forFire, of("Fire", fire, "")), "a tag of another checklist": saveTag(narrow, fireTag, fire, "X")} {
		if !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, err := range map[string]error{"a field for everything": saveField(narrow, forAll, of("All", "", "")), "a field for every department": saveField(narrow, forFood, of("Food", food, "")), "a tag for every checklist": saveTag(narrow, allTag, "", "X")} {
		if !errors.Is(err, access.ErrNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	k.refused(saveField(narrow, testkit.NewID(), of("New", "", kiosks)), "checklistId", "Choose one checklist. Only somebody with access to everything can change the extra fields for all of them.")
	k.refused(saveField(narrow, testkit.NewID(), of("New", food, "")), "departmentId", "Choose one department. Only somebody with access to everything can change the extra fields for all of them.")
	k.refused(saveField(narrow, testkit.NewID(), of("New", fire, kiosks)), "checklistId", "Choose a checklist from the list.")
	k.refused(saveTag(narrow, testkit.NewID(), "", "NEW"), "checklistId", "Choose one checklist. Only somebody with access to everything can change the tags for all of them.")
	k.refused(saveTag(narrow, testkit.NewID(), fire, "NEW"), "checklistId", "Choose a checklist from the list.")
	if err := errors.Join(saveField(narrow, testkit.NewID(), of("New", food, bakery)), saveTag(narrow, testkit.NewID(), food, "NEW")); err != nil {
		t.Errorf("their own: %v", err)
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `INSERT INTO extra_fields (id, company_id, name, name_key, version, in_list, required, place, created_at, updated_at) VALUES ('0190a000-0000-7000-8000-0000000000aa', 'other', 'T', 't', 1, 1, 1, 1, '', '')`); err != nil {
		t.Fatal(err)
	}
	k.notFound("a field of another company", saveField(k.me(), "0190a000-0000-7000-8000-0000000000aa", text("Mine")))
}
