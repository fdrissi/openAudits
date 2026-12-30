package audits_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

// field adds an extra field, or a newer version of one.
func (k *kit) field(id string, version int, f model.ExtraFieldDetails) {
	k.t.Helper()
	k.exec(`INSERT INTO extra_fields (id, company_id, checklist_id, department_id, name, name_key, version, in_list, required, place, created_at, updated_at)
		SELECT ?1, ?2, nullif(?3, ''), nullif(?4, ''), ?5, ?1, ?6, ?7, ?8, coalesce(max(place), 0) + 1, '', '' FROM extra_fields WHERE true ON CONFLICT (id) DO UPDATE SET version = excluded.version`,
		id, k.company, f.ChecklistID, f.DepartmentID, f.Label, version, f.InList, f.Required)
	k.exec(`INSERT INTO extra_field_versions (field_id, version, label, type, choices) VALUES (?, ?, ?, ?, ?)`, id, version, f.Label, f.Type, db.List(f.Choices))
}

// said is what the extra fields of an audit say, such as "Shift=Early, Contract=".
func said(fields []model.AuditField) string {
	var all []string
	for _, f := range fields {
		one := f.Label + "=" + f.Value
		if f.Refused != "" {
			one += " (" + f.Refused + ")"
		}
		all = append(all, one)
	}
	return strings.Join(all, ", ")
}

func TestExtraFieldsOfAnAudit(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	shift, area, missing, elsewhere, later := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	k.field(shift, 1, model.ExtraFieldDetails{Label: "Shift", Type: model.FieldTypeList, Choices: []string{"Early", "Late"}, InList: true, Required: true})
	k.field(area, 1, model.ExtraFieldDetails{Label: "Area", Type: model.FieldTypeNumber})
	var food string
	k.get(`SELECT id FROM checklists WHERE name = 'Food safety'`, &food)
	k.field(elsewhere, 1, model.ExtraFieldDetails{ChecklistID: food, Label: "Of another checklist", Type: model.FieldTypeText, Required: true})

	id, d := testkit.NewID(), k.details(1)
	d.Fields = []model.FieldValue{{ID: shift, Version: 1, Value: "Early"}, {ID: area, Version: 1, Value: "12,50"}, {ID: later, Version: 1, Value: "x"}}
	want := []model.FieldValue{{ID: shift, Version: 1, Value: "Early"}, {ID: area, Version: 1, Value: "12.5"}}
	for range 2 {
		if got, err := k.audits.Save(t.Context(), k.me(), id, d); err != nil || !reflect.DeepEqual(got.Fields, want) {
			t.Errorf("got %+v, %v, want %+v", got.Fields, err, want)
		}
	}
	if !strings.Contains(k.log.String(), "an audit has an extra field that is not there") {
		t.Error("nobody hears of the field that is not there")
	}
	// The definition moves on, and the audit stays with the one that its phone showed.
	k.field(shift, 2, model.ExtraFieldDetails{Label: "Part of the day", Type: model.FieldTypeList, Choices: []string{"Morning"}})
	k.field(missing, 1, model.ExtraFieldDetails{Label: "Contract", Type: model.FieldTypeText, Required: true})
	k.field(later, 1, model.ExtraFieldDetails{Label: "Optional", Type: model.FieldTypeText})
	k.answer(id, "plain", "good", "", 1)
	if got := said(k.report(id).Fields); got != "Shift=Early, Area=12.5" {
		t.Errorf("while it is under way it has %s", got)
	}

	f := finish(map[string]int{"plain": 1}, nil)
	f.Fields = []model.FieldValue{{ID: shift, Version: 1, Value: "Late"}, {ID: area, Version: 1, Value: "about 12"}}
	for range 2 {
		report, err := k.audits.Finish(t.Context(), k.me(), id, f)
		if err != nil {
			t.Fatal(err)
		}
		if got := said(report.Fields); got != "Shift=Late, Area= (Type a number, such as 12 or 12.5.), Contract=" {
			t.Errorf("the report has %s", got)
		}
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{}, "")
	if err != nil || len(list.Audits) != 1 || !reflect.DeepEqual(list.Audits[0].Fields, []model.RowField{{ID: shift, Label: "Shift", Value: "Late"}}) {
		t.Errorf("the list has %+v, %v", list.Audits, err)
	}
	k.exec(`UPDATE extra_fields SET archived_at = 'now'`)
	if got := said(k.report(id).Fields); got != "Shift=Late, Area= (Type a number, such as 12 or 12.5.), Contract=" {
		t.Errorf("after archiving the report has %s", got)
	}

	// One that is archived is not missing any more.
	other := k.finished()
	if got := k.report(other).Fields; got != nil {
		t.Errorf("an audit without any has %+v", got)
	}
	if got := jsonOf(t, k.report(other)); strings.Contains(got, `"fields"`) {
		t.Error("a report without extra fields says something about them, so its PDF would have another name")
	}
}

func TestExtraFieldsOfOneSentBack(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	shift := testkit.NewID()
	k.field(shift, 1, model.ExtraFieldDetails{Label: "Shift", Type: model.FieldTypeList, Choices: []string{"Early", "Late"}, Required: true})
	id := k.by(k.joel, k.joel)
	f := round(0, map[string]int{"plain": 1}, nil)
	f.Fields = []model.FieldValue{{ID: shift, Version: 1, Value: "Early"}}
	k.finish(k.joel, id, f)
	if _, err := k.decide(k.tom, id, 1, back); err != nil {
		t.Fatal(err)
	}
	sent, err := k.audits.SentBack(t.Context(), k.who(k.joel), id)
	if err != nil || len(sent.Fields) != 1 || sent.Fields[0].Value != "Early" || sent.Fields[0].Version != 1 {
		t.Fatalf("the phone gets %+v, %v", sent.Fields, err)
	}
	f = round(1, map[string]int{"plain": 1}, nil)
	f.Fields = []model.FieldValue{{ID: shift, Version: 1, Value: "Late"}}
	if got := said(k.finish(k.joel, id, f).Fields); got != "Shift=Late" {
		t.Errorf("finished again it has %s", got)
	}
	// The one that was sent back stays as it was.
	first, err := k.audits.Version(t.Context(), k.who(k.tom), id, 1)
	if err != nil || said(first.Fields) != "Shift=Early" {
		t.Errorf("the first round has %s, %v", said(first.Fields), err)
	}
}

func TestEditExtraFields(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	shift, area := testkit.NewID(), testkit.NewID()
	k.field(shift, 1, model.ExtraFieldDetails{Label: "Shift", Type: model.FieldTypeList, Choices: []string{"Early", "Late"}, InList: true})
	k.field(area, 1, model.ExtraFieldDetails{Label: "Area", Type: model.FieldTypeNumber, Required: true})
	id := k.by(k.joel, k.joel)
	f := round(0, map[string]int{"plain": 1}, nil)
	f.Fields = []model.FieldValue{{ID: shift, Version: 1, Value: "Early"}}
	k.finish(k.joel, id, f)
	k.field(shift, 2, model.ExtraFieldDetails{Label: "Other", Type: model.FieldTypeText})

	now := k.editing(id)
	if said(now.Fields) != "Shift=Early, Area=" || !slices.Equal(now.Fields[0].Choices, []string{"Early", "Late"}) {
		t.Fatalf("%+v", now.Fields)
	}
	in := model.EditAudit{Rev: now.Rev, AuditorID: now.Auditor.ID, Date: now.Date, Fields: map[string]string{shift: "Noon", area: "large"}}
	_, err := k.audits.Edit(t.Context(), k.me(), id, in)
	if got := fields(t, err).Fields; len(got) != 2 || got["fields."+shift] != "Choose one from the list." || got["fields."+area] != "Type a number, such as 12 or 12.5." {
		t.Errorf("refused %v", got)
	}
	in.Fields = map[string]string{shift: "Late", area: "12,5"}
	for range 2 {
		got, err := k.audits.Edit(t.Context(), k.me(), id, in)
		if err != nil || said(got.Fields) != "Shift=Late, Area=12.5" || got.Rev != 2 {
			t.Errorf("%+v, %v", got, err)
		}
	}
	report := k.report(id)
	if said(report.Fields) != "Shift=Late, Area=12.5" || len(report.Changes) != 2 {
		t.Fatalf("the report has %+v, %+v", report.Fields, report.Changes)
	}
	for _, c := range report.Changes {
		if want := map[string][2]string{"Shift": {"Early", "Late"}, "Area": {"", "12.5"}}[c.Label]; c.Kind != model.ChangeKindField || c.Before != want[0] || c.After != want[1] {
			t.Errorf("a change is %+v", c)
		}
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{Fields: map[string]string{shift: "Late", area: "12,50"}}, "")
	if err != nil || len(list.Audits) != 1 || list.Audits[0].Fields[0].Value != "Late" {
		t.Errorf("the list has %+v, %v", list.Audits, err)
	}
	in.Fields[shift] = "Early"
	var edited *audits.EditedError
	if _, err := k.audits.Edit(t.Context(), k.me(), id, in); !errors.As(err, &edited) || said(edited.Now.Fields) != "Shift=Late, Area=12.5" {
		t.Errorf("after somebody else: %v", err)
	}
	// A phone or a browser from before there were extra fields sends none, and they stay.
	if got, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{Rev: 2, AuditorID: now.Auditor.ID, Date: "2027-01-08"}); err != nil || said(got.Fields) != "Shift=Late, Area=12.5" {
		t.Errorf("%+v, %v", got.Fields, err)
	}
}

func TestExportOfExtraFields(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	one, two, area, unused := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	k.field(one, 1, model.ExtraFieldDetails{Label: "Contract", Type: model.FieldTypeText})
	k.field(two, 1, model.ExtraFieldDetails{Label: "Contract", Type: model.FieldTypeText})
	k.field(area, 1, model.ExtraFieldDetails{Label: "Area", Type: model.FieldTypeNumber})
	k.field(unused, 1, model.ExtraFieldDetails{Label: "Unused", Type: model.FieldTypeText})
	k.exec(`UPDATE extra_fields SET name = 'second' WHERE id = ?`, two)
	id, d := testkit.NewID(), k.details(1)
	d.Fields = []model.FieldValue{{ID: one, Version: 1, Value: "=1+1"}, {ID: two, Version: 1}, {ID: area, Version: 1, Value: "-4,50"}}
	if _, err := k.audits.Save(t.Context(), k.me(), id, d); err != nil {
		t.Fatal(err)
	}
	k.exec(`UPDATE audits SET started_at = '2027-01-10T07:00:00.000Z' WHERE id = ?`, id)
	k.finished() // has none
	for _, what := range []model.ExportWhat{model.ExportWhatSummary, model.ExportWhatAnswers} {
		for _, kind := range []sheets.Kind{sheets.CSV, sheets.Excel} {
			rows := k.export(k.me(), model.AuditFilter{}, what, kind)
			width := len(rows[0]) - 3
			if got := rows[0][width:]; !slices.Equal(got, []string{"Contract (Contract)", "Contract (second)", "Area"}) {
				t.Errorf("%s: the headings are %q", what, got)
			}
			if got := rows[1][width:]; !slices.Equal(got, []string{"", "", ""}) {
				t.Errorf("%s: the audit without any has %q", what, got)
			}
			if got := rows[len(rows)-1][width:]; !slices.Equal(got, []string{"=1+1", "Not filled in", "-4.5"}) {
				t.Errorf("%s: the cells are %q", what, got)
			}
		}
	}
}
