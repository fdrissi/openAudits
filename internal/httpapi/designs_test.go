package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"audit/internal/model"
)

// What a design leaves out is not in what the browser of an approver gets either, nor under an address that it could guess.
func TestAnApproveLinkShowsWhatTheDesignShows(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, func(context.Context, string) ([]byte, bool, error) { return []byte("%PDF-1.7"), true, nil })
	owner := a.cookie()
	mark, left, right, unused := a.savedLogo(owner), a.savedLogo(owner), a.savedLogo(owner), a.savedLogo(owner)
	a.send(owner, "PUT", "/api/setup/branding", model.Branding{Name: "Northside", BrandColour: "#1F3A5F", LogoID: mark}, nil)
	rosa, _ := a.approver("Rosa Reyes")
	_, photos := a.withActions(owner)
	before := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
	checklist := a.text(`SELECT v.checklist_id FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?`, before)
	design := model.ReportDesign{LogoID: left, RightLogoID: right, Title: "For the client", PhotoSize: model.PhotoSizeSmall, Failures: true}
	path := "/api/checklists/" + checklist + "/design"
	for range 2 {
		var got model.ChecklistDesign
		if r := a.send(owner, "PUT", path, design, &got); r.StatusCode != http.StatusOK || got.ReportDesign != design {
			t.Fatalf("%d %+v", r.StatusCode, got)
		}
	}
	refused(t, a.send("", "PUT", path, design, nil), http.StatusUnauthorized, "not_signed_in")
	wrong := design
	wrong.Title = strings.Repeat("a", 201)
	if e := refused(t, a.send(owner, "PUT", path, wrong, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["title"] == "" {
		t.Errorf("%+v", e)
	}

	see := func(id string) (link, text string) {
		t.Helper()
		link = a.openApprove(a.approveLink(id, 1, rosa), "").Cookies()[0].Value
		return link, body(t, a.do(withLink("GET", "/api/approve/"+id, "", link)))
	}
	link, text := see(before)
	if !strings.Contains(text, "Not for others") || strings.Contains(text, "For the client") {
		t.Errorf("the one from before has another design: %s", text)
	}
	_, later := a.withActions(owner)
	now := a.text(`SELECT id FROM audits WHERE status = 'waiting' AND id <> ?`, before)
	refused(t, a.do(withLink("GET", "/api/approve/"+before+"/logos/"+left, "", link)), http.StatusNotFound, "not_found")
	link, text = see(now)
	if !strings.Contains(text, "For the client") || strings.Contains(text, "Mend it") || strings.Contains(text, later[0]) || !strings.Contains(text, "Not for others") {
		t.Errorf("only what failed is to be there: %s", text)
	}
	refused(t, a.do(withLink("GET", "/api/approve/"+now+"/files/"+later[0]+"/thumb", "", link)), http.StatusNotFound, "not_found")
	for logo, want := range map[string]int{left: http.StatusOK, right: http.StatusOK, mark: http.StatusNotFound, unused: http.StatusNotFound} {
		if r := a.do(withLink("GET", "/api/approve/"+now+"/logos/"+logo, "", link)); r.StatusCode != want {
			t.Errorf("a logo is %d, want %d", r.StatusCode, want)
		}
	}
	link, _ = see(before)
	if r := a.do(withLink("GET", "/api/approve/"+before+"/files/"+photos[0]+"/thumb", "", link)); r.StatusCode != http.StatusOK {
		t.Errorf("a photo of the one from before is %d", r.StatusCode)
	}

	// Rebuilt, the first one is as the second.
	var got model.AuditReport
	if r := a.send(owner, "PUT", "/api/audits/"+before+"/rebuilt", nil, &got); r.StatusCode != http.StatusOK || got.Design == nil || len(got.Changes) != 1 {
		t.Fatalf("%d %+v", r.StatusCode, got.Changes)
	}
	if text := body(t, a.do(withLink("GET", "/api/approve/"+before, "", link))); !strings.Contains(text, "For the client") || strings.Contains(text, `"changes"`) || strings.Contains(text, "Mend it") {
		t.Errorf("after rebuilding: %s", text)
	}
}
