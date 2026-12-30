package setup_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"audit/internal/companies"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (k *kit) row(id string) model.PriorityRow {
	k.Helper()
	all, err := k.setup.All(k.Context(), k.me())
	if err != nil {
		k.Fatal(err)
	}
	i := slices.IndexFunc(all.Priorities, func(p model.PriorityRow) bool { return p.ID == id })
	if i < 0 {
		k.Fatalf("no priority %s in %+v", id, all.Priorities)
	}
	return all.Priorities[i]
}

func TestPriority(t *testing.T) {
	k := newKit(t)
	department := k.department("Kiosks")
	var checklist string
	k.get(`SELECT id FROM checklists WHERE company_id = ? ORDER BY name LIMIT 1`, &checklist, k.company)
	want := model.PriorityDetails{ChecklistID: checklist, Name: " Before \n opening ", DepartmentID: department, DueInDays: 0, Colour: model.PriorityColourBlue, IsDefault: true}
	id := k.priority(want)
	want.Name = "Before opening"
	if got := k.row(id); got.Archived || got.PriorityDetails != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// The one for every checklist stays the default of those.
	if n := k.count(`SELECT count(*) FROM priorities WHERE company_id = ? AND is_default = 1`, k.company); n != 2 {
		t.Errorf("%d defaults, want one for every checklist and one for this one", n)
	}

	before := k.everything()
	for _, c := range []struct {
		change         func(*model.PriorityDetails)
		field, message string
	}{
		{func(p *model.PriorityDetails) { p.Name = " " }, "name", "Type a name."},
		{func(p *model.PriorityDetails) { p.Name = "BEFORE opening" }, "name", "This checklist already has this priority."},
		{func(p *model.PriorityDetails) { p.ChecklistID, p.Name = "", "medium" }, "name", "This checklist already has this priority."},
		{func(p *model.PriorityDetails) { p.DueInDays = -1 }, "dueInDays", "Type a whole number from 0 to 365."},
		{func(p *model.PriorityDetails) { p.DueInDays = 366 }, "dueInDays", "Type a whole number from 0 to 365."},
		{func(p *model.PriorityDetails) { p.Colour = "#ff0000" }, "colour", "Choose a colour."},
		{func(p *model.PriorityDetails) { p.ChecklistID = "gone" }, "checklistId", "Choose a checklist from the list."},
		{func(p *model.PriorityDetails) { p.DepartmentID = k.other.Department }, "departmentId", "Choose a department from the list."},
	} {
		p := want
		p.Name = "New"
		c.change(&p)
		_, err := k.setup.SavePriority(t.Context(), k.me(), testkit.NewID(), p)
		k.refused(err, c.field, c.message)
	}
	if k.everything() != before {
		t.Error("something changed")
	}
	// The same name is fine for another checklist, and for the priority itself.
	everywhere := want
	everywhere.ChecklistID = ""
	k.priority(everywhere)
	want.DueInDays = 365
	if _, err := k.setup.SavePriority(t.Context(), k.me(), id, want); err != nil {
		t.Fatal(err)
	}

	// A checklist that is archived keeps its priorities, and they can still be changed.
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE checklists SET archived_at = 'now' WHERE id = ?`, checklist); err != nil {
		t.Fatal(err)
	}
	want.Name = "Before noon"
	if _, err := k.setup.SavePriority(t.Context(), k.me(), id, want); err != nil {
		t.Error(err)
	}
	_, err := k.setup.SavePriority(t.Context(), k.me(), testkit.NewID(), model.PriorityDetails{ChecklistID: checklist, Name: "Another", Colour: "red"})
	k.refused(err, "checklistId", "Choose a checklist from the list.")
	phone, err := companies.Priorities(t.Context(), k.db.Read, k.me(), nil)
	if err != nil || !slices.ContainsFunc(phone, func(p model.PriorityOption) bool { return p.ID == id && p.Name == "Before noon" }) {
		t.Errorf("an audit under way has %+v, %v", phone, err)
	}
}

func TestArchivePriority(t *testing.T) {
	k := newKit(t)
	of := func(standard string) (id string) {
		k.get(`SELECT id FROM priorities WHERE company_id = ? AND standard = ?`, &id, k.company, standard)
		return id
	}
	archive := func(id string, archived bool) error {
		_, err := k.setup.ArchivePriority(t.Context(), k.me(), id, archived)
		return err
	}
	low, medium, high := of("low"), of("medium"), of("high")

	// Archiving the default leaves none, and bringing it back does not make it the default again.
	for range 2 {
		if err := archive(medium, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := k.row(medium); !got.Archived || got.IsDefault {
		t.Errorf("got %+v", got)
	}
	if phone, err := companies.Priorities(t.Context(), k.db.Read, k.me(), nil); err != nil || len(phone) != 2 || phone[0].IsDefault || phone[1].IsDefault {
		t.Errorf("phones have %+v, %v", phone, err)
	}
	p := k.row(medium).PriorityDetails
	p.IsDefault = true
	if _, err := k.setup.SavePriority(t.Context(), k.me(), medium, p); err != nil || k.row(medium).IsDefault {
		t.Errorf("an archived one is the default, %v", err)
	}
	again := k.priority(model.PriorityDetails{Name: "MEDIUM", DueInDays: 3, Colour: "grey"})
	k.refused(archive(medium, false), "name", "Another priority is called Medium now. Give this one another name first.")
	if err := archive(again, true); err != nil {
		t.Fatal(err)
	}
	if err := archive(medium, false); err != nil || k.row(medium).Archived || k.row(medium).IsDefault {
		t.Errorf("got %+v, %v", k.row(medium), err)
	}

	// A new action always has one to choose.
	const last = "This is the last priority for every checklist and department. Add another one first."
	for _, id := range []string{medium, high} {
		if err := archive(id, true); err != nil {
			t.Fatal(err)
		}
	}
	var checklist string
	k.get(`SELECT id FROM checklists WHERE company_id = ? LIMIT 1`, &checklist, k.company)
	k.priority(model.PriorityDetails{Name: "Own", ChecklistID: checklist, Colour: "red"})
	k.refused(archive(low, true), "checklistId", last)
	p = k.row(low).PriorityDetails
	p.ChecklistID = checklist
	_, err := k.setup.SavePriority(t.Context(), k.me(), low, p)
	k.refused(err, "checklistId", last)
	p.ChecklistID, p.DepartmentID = "", k.department("Kiosks")
	_, err = k.setup.SavePriority(t.Context(), k.me(), low, p)
	k.refused(err, "checklistId", last)
}

func TestOneDefaultPriority(t *testing.T) {
	k := newKit(t)
	var checklist string
	k.get(`SELECT id FROM checklists WHERE company_id = ? LIMIT 1`, &checklist, k.company)
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			p := model.PriorityDetails{Name: fmt.Sprint("Priority ", i), Colour: "green", IsDefault: true}
			if i%2 == 1 {
				p.ChecklistID = checklist
			}
			if _, err := k.setup.SavePriority(t.Context(), k.me(), testkit.NewID(), p); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for _, where := range []string{"IS NULL", "IS NOT NULL"} {
		if n := k.count(`SELECT count(*) FROM priorities WHERE company_id = ? AND is_default = 1 AND checklist_id `+where, k.company); n != 1 {
			t.Errorf("%d default priorities where the checklist %s, want 1", n, where)
		}
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE priorities SET is_default = 1 WHERE company_id = ? AND checklist_id IS NULL`, k.company); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Errorf("the database took two defaults: %v", err)
	}
}
