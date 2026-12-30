package setup_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (k *kit) checklist(name string) (id string) {
	k.Helper()
	k.get(`SELECT id FROM checklists WHERE name = ? AND company_id = ?`, &id, name, k.company)
	return id
}

// savedDesigns are the designs that the start-up data has, by the id of their checklist.
func (k *kit) savedDesigns(checklists ...string) map[string]model.ReportDesign {
	k.Helper()
	list := []model.Checklist{}
	for _, id := range checklists {
		list = append(list, model.Checklist{ID: id})
	}
	got, err := audits.Designs(k.Context(), k.db.Read, list)
	if err != nil {
		k.Fatal(err)
	}
	out := map[string]model.ReportDesign{}
	for _, d := range got {
		out[d.ChecklistID] = d.ReportDesign
	}
	return out
}

func (k *kit) logo() string {
	k.Helper()
	id := testkit.NewID()
	if _, err := k.db.Write.ExecContext(k.Context(), `INSERT INTO logos (id, company_id, type, content, created_at) VALUES (?, ?, 'image/png', x'00', ?)`, id, k.company, db.Time(testkit.Start)); err != nil {
		k.Fatal(err)
	}
	return id
}

func TestSaveDesign(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	fire, food := k.checklist("Fire safety"), k.checklist("Food safety")
	design := model.ReportDesign{
		LogoID: k.logo(), RightLogoID: k.logo(), Title: " Fire\nround\u0000 ", Description: " First line.\r\nSecond line.\u0007 ", Usage: "Read it.", Confidentiality: "Not for others.",
		Failures: true, Photos: true, PhotoSize: model.PhotoSizeLarge,
	}
	for range 2 {
		got, err := k.setup.SaveDesign(t.Context(), k.me(), fire, design)
		if err != nil || got.ChecklistID != fire || got.Title != "Fire round" || got.Description != "First line.\nSecond line." {
			t.Fatalf("%+v, %v", got, err)
		}
		if saved := k.savedDesigns(fire, food); len(saved) != 1 || saved[fire] != got.ReportDesign {
			t.Errorf("saved %+v", saved)
		}
	}
	before := k.savedDesigns(fire, food)

	wrong := design
	wrong.Title, wrong.Usage, wrong.PhotoSize = strings.Repeat("a", 201), strings.Repeat("a", 2001), "huge"
	wrong.LogoID, wrong.RightLogoID = k.other.Logo, testkit.NewID()
	_, err := k.setup.SaveDesign(t.Context(), k.me(), fire, wrong)
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal", err)
	}
	for _, field := range []string{"title", "usage", "photoSize", "logoId", "rightLogoId"} {
		if refusal.Fields[field] == "" {
			t.Errorf("nothing about %s: %+v", field, refusal.Fields)
		}
	}

	// Somebody who sets up one checklist, somebody who may not set up, and a checklist of others.
	if _, err := k.setup.SaveDesign(t.Context(), testkit.Who(t, k.db, k.person), fire, design); !errors.Is(err, access.ErrNotAllowed) {
		t.Errorf("an auditor: %v", err)
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, k.person); err != nil {
		t.Fatal(err)
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, k.person, food); err != nil {
		t.Fatal(err)
	}
	narrow := testkit.Who(t, k.db, k.person)
	if _, err := k.setup.SaveDesign(t.Context(), narrow, fire, design); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("outside of what they see: %v", err)
	}
	if _, err := k.setup.SaveDesign(t.Context(), k.me(), testkit.NewID(), design); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("no such checklist: %v", err)
	}
	if after := k.savedDesigns(fire, food); !reflect.DeepEqual(before, after) {
		t.Errorf("something changed: %+v", after)
	}
	if _, err := k.setup.SaveDesign(t.Context(), narrow, food, model.ReportDesign{PhotoSize: model.PhotoSizeSmall}); err != nil {
		t.Errorf("their own checklist: %v", err)
	}
	if got := k.savedDesigns(food)[food]; got.PhotoSize != model.PhotoSizeSmall {
		t.Errorf("saved %+v", got)
	}
}
