package httpapi_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audit/internal/model"
)

func TestEditingOverHTTP(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, aPDF)
	owner := a.cookie()
	id, open := a.finished(owner), a.started(owner)
	path := "/api/audits/" + id + "/details"
	priya := a.text(`SELECT id FROM users WHERE first_name = 'Priya'`)
	var now model.AuditEditing
	a.send(owner, "GET", path, nil, &now)
	change := model.EditAudit{Rev: now.Rev, AuditorID: priya, Date: "2027-01-10"}
	for range 2 { // the same again changes nothing, also when the first answer got lost
		var got model.AuditReport
		if r := a.send(owner, "PUT", path, change, &got); r.StatusCode != http.StatusOK || got.Date != "2027-01-10" || len(got.Changes) != 2 {
			t.Fatalf("%d %+v", r.StatusCode, got.Changes)
		}
	}
	change.Date = "2027-01-09"
	e := refused(t, a.send(owner, "PUT", path, change, nil), http.StatusConflict, "audit_edited")
	if e.Editing == nil || e.Editing.Auditor.ID != priya || e.Editing.Date != "2027-01-10" {
		t.Fatalf("%+v", e)
	}
	change.Rev, change.Date = e.Editing.Rev, "2027-01-12"
	if e := refused(t, a.send(owner, "PUT", path, change, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["date"] == "" {
		t.Errorf("a date in the future: %+v", e)
	}
	refused(t, a.send("", "PUT", path, change, nil), http.StatusUnauthorized, "not_signed_in")
	refused(t, a.send(owner, "GET", "/api/audits/"+open.id+"/details", nil, nil), http.StatusConflict, "audit_open")
}

func TestDeletingForGoodOverHTTP(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, aPDF)
	owner := a.cookie()
	audit := a.started(owner)
	finish := func() *http.Response {
		return a.do(call{method: "PUT", path: "/api/audits/" + audit.id + "/finish", body: toJSON(t, audit.finish), cookie: owner})
	}
	finish()
	a.run()
	pdfs := func() []string {
		found, err := filepath.Glob(filepath.Join(a.reports, audit.id+"-*.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if len(pdfs()) != 1 {
		t.Fatal("there is no PDF")
	}
	path := "/api/audits/" + audit.id
	remove := func(name, cookie string) *http.Response {
		return a.do(call{method: "PUT", path: path + "/deletion", body: toJSON(t, model.DeleteAudit{ChecklistName: name}), cookie: cookie})
	}
	refused(t, remove("Opening checks", owner), http.StatusConflict, "audit_not_archived")
	archive := model.ArchiveAudits{IDs: []string{audit.id}, Archived: true}
	refused(t, a.send("", "PUT", "/api/audits/archived", archive, nil), http.StatusUnauthorized, "not_signed_in")
	for range 2 {
		var got model.ArchivedAudits
		if a.send(owner, "PUT", "/api/audits/archived", archive, &got); len(got.Done) != 1 || len(got.LeftOut) != 0 {
			t.Fatalf("%+v", got)
		}
	}
	refused(t, remove("Opening checks", ""), http.StatusUnauthorized, "not_signed_in")
	if e := refused(t, remove("Opening", owner), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["checklistName"] == "" {
		t.Errorf("the wrong name: %+v", e)
	}
	var shown model.AuditDeletion
	if a.send(owner, "GET", path+"/deletion", nil, &shown); shown.ChecklistName != "Opening checks" || shown.SiteName != "Harbour Street" {
		t.Errorf("%+v", shown)
	}
	a.wait(time.Minute)
	for range 2 {
		if r := remove("Opening checks", owner); r.StatusCode != http.StatusNoContent {
			t.Fatal(r.StatusCode, body(t, r))
		}
	}
	a.run()
	if left := pdfs(); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
	refused(t, a.do(call{method: "GET", path: path, cookie: owner}), http.StatusNotFound, "not_found")
	// A phone that still has it does not bring it back.
	for _, r := range []*http.Response{a.send(owner, "PUT", path, audit.details, nil), finish()} {
		if e := refused(t, r, http.StatusGone, "audit_deleted"); !strings.HasPrefix(e.Message, "Amara Osei deleted") {
			t.Errorf("%+v", e)
		}
	}
	if n := a.count(`SELECT count(*) FROM audits WHERE id = ?`, audit.id); n != 0 {
		t.Error("it is back")
	}
	if entries, err := os.ReadDir(a.reports); err != nil || len(entries) != 0 {
		t.Errorf("%v %v", entries, err)
	}
}
