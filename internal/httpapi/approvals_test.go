package httpapi_test

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// approver adds an admin who has to approve every audit from now on.
func (a *app) approver(name string) (id, cookie string) {
	a.t.Helper()
	id, cookie = a.person(name, model.RoleTypeAdmin, where{})
	a.exec(`INSERT INTO approval_rules (id, company_id, kind, approver_id, created_at, updated_at) SELECT ?1, company_id, 'audits', id, ?2, ?2 FROM users WHERE id = ?3`, testkit.NewID(), db.Time(a.clock()), id)
	return id, cookie
}

func (a *app) approveLink(audit string, round int, person string) string {
	a.t.Helper()
	var token string
	if err := a.db.Tx(a.t.Context(), func(tx *sql.Tx) (err error) {
		token, err = audits.NewLink(a.t.Context(), tx, audit, round, person, a.clock())
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
	return token
}

func (a *app) openApprove(token, address string) *http.Response {
	a.t.Helper()
	return a.do(call{method: "POST", path: "/api/approve", body: `{"token":"` + token + `"}`, address: address})
}

// opened opens a link and returns its cookie.
func (a *app) opened(token string) string {
	a.t.Helper()
	r := a.openApprove(token, "")
	if r.StatusCode != http.StatusOK || len(r.Cookies()) != 1 {
		a.t.Fatalf("the link is %d with %d cookies", r.StatusCode, len(r.Cookies()))
	}
	return r.Cookies()[0].Value
}

// withLink is a request with the cookie of a link and nothing else.
func withLink(method, path, body, cookie string) call {
	return call{method: method, path: path, body: body, header: map[string]string{"Cookie": "approve=" + cookie}}
}

const (
	approves  = `{"decision":"approved","comment":"","signature":{"name":"Rosa Reyes","strokes":[[[0,0],[1,1]]],"signedAt":""}}`
	sendsBack = `{"decision":"sent_back","comment":"Look at the door again."}`
)

func TestAnApproveLinkOpensOneAuditAndNothingElse(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, func(context.Context, string) ([]byte, bool, error) { return []byte("%PDF-1.7"), true, nil })
	owner := a.cookie()
	a.withActions(owner)
	mark := a.savedLogo(owner)
	a.send(owner, "PUT", "/api/setup/branding", model.Branding{Name: "Northside", BrandColour: "#1F3A5F", LogoID: mark}, nil)
	rosa, _ := a.approver("Rosa Reyes")
	actions, photos := a.withActions(owner)
	mine := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
	otherActions, otherPhotos := a.withActions(owner)
	other := a.text(`SELECT id FROM audits WHERE status = 'waiting' AND id <> ?`, mine)

	r := a.openApprove(a.approveLink(mine, 1, rosa), "")
	cookies := r.Cookies()
	if r.StatusCode != http.StatusOK || len(cookies) != 1 {
		t.Fatalf("the link is %d with %d cookies", r.StatusCode, len(cookies))
	}
	if c := cookies[0]; c.Name != "approve" || c.Path != "/api/approve/"+mine || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 12*60*60 {
		t.Errorf("the cookie is %+v", c)
	}
	link := cookies[0].Value
	got := a.do(withLink("GET", "/api/approve/"+mine, "", link))
	text := body(t, got)
	if got.StatusCode != http.StatusOK || !strings.Contains(text, "Not for others") || !strings.Contains(text, `"may":true`) || !strings.Contains(text, `"own":false`) {
		t.Fatalf("%d %s", got.StatusCode, text)
	}
	for _, path := range []string{"/files/" + photos[0] + "/thumb", "/files/" + photos[1] + "/full", "/logos/" + mark} {
		if r := a.do(withLink("GET", "/api/approve/"+mine+path, "", link)); r.StatusCode != http.StatusOK {
			t.Errorf("%s is %d", path, r.StatusCode)
		}
	}
	// Nothing else, neither with the cookie at the address of something else nor as if it were a session.
	for _, c := range []call{
		withLink("GET", "/api/approve/"+other, "", link),
		withLink("PUT", "/api/approve/"+other+"/approvals/1", approves, link),
		withLink("GET", "/api/approve/"+other+"/files/"+otherPhotos[0]+"/thumb", "", link),
	} {
		refused(t, a.do(c), http.StatusNotFound, "no_link")
	}
	refused(t, a.do(withLink("GET", "/api/approve/"+mine+"/files/"+otherPhotos[0]+"/thumb", "", link)), http.StatusNotFound, "not_found")
	refused(t, a.do(withLink("PUT", "/api/approve/"+mine+"/approvals/2", approves, link)), http.StatusNotFound, "not_found")
	for _, path := range []string{"/api/bootstrap", "/api/me", "/api/audits", "/api/audits/" + mine, "/api/audits/" + mine + "/approval", "/api/audits/" + mine + "/report.pdf", "/api/actions?tab=all", "/api/actions/" + actions[0],
		"/api/actions/" + otherActions[0], "/api/files/" + photos[0] + "/thumb", "/api/people", "/api/schedule/week"} {
		refused(t, a.do(withLink("GET", path, "", link)), http.StatusUnauthorized, "not_signed_in")
		refused(t, a.do(call{method: "GET", path: path, cookie: link}), http.StatusUnauthorized, "not_signed_in")
	}
	refused(t, a.do(withLink("GET", "/api/fix/"+actions[0], "", link)), http.StatusNotFound, "no_link")
	refused(t, a.do(call{method: "GET", path: "/api/fix/" + actions[0], header: map[string]string{"Cookie": "fix=" + link}}), http.StatusNotFound, "no_link")
	if n := a.count(`SELECT count(*) FROM approval_links WHERE instr(token_hash, ?) > 0`, link); n > 0 {
		t.Error("the session is stored as it is")
	}

	// The auditor got it forwarded and is signed in in the same browser.
	forwarded := withLink("PUT", "/api/approve/"+mine+"/approvals/1", approves, link)
	forwarded.header["Cookie"] += "; session=" + owner
	refused(t, a.do(forwarded), http.StatusForbidden, "other_person")

	// Decided: whoever opens it hears who and when, and nothing of the audit.
	for range 2 {
		if r := a.do(withLink("PUT", "/api/approve/"+mine+"/approvals/1", sendsBack, link)); r.StatusCode != http.StatusOK {
			t.Fatal(body(t, r))
		}
	}
	e := refused(t, a.do(withLink("PUT", "/api/approve/"+mine+"/approvals/1", approves, link)), http.StatusConflict, "decided")
	if e.Decided == nil || e.Decided.ByName != "Rosa Reyes" || e.Decided.Decision != model.DecisionSentBack || e.Decided.At == "" || e.Decided.Comment != "" || e.Decided.TimeZone != "Europe/London" {
		t.Errorf("late: %+v", e.Decided)
	}
	refused(t, a.do(withLink("GET", "/api/approve/"+mine, "", link)), http.StatusConflict, "decided")
	refused(t, a.do(withLink("GET", "/api/approve/"+mine+"/files/"+photos[0]+"/thumb", "", link)), http.StatusNotFound, "no_link")
	refused(t, a.do(withLink("GET", "/api/approve/"+mine+"/logos/"+mark, "", link)), http.StatusNotFound, "no_link")
	r = a.openApprove(a.approveLink(mine, 1, rosa), "")
	if text := body(t, r); r.StatusCode != http.StatusOK || len(r.Cookies()) != 0 || !strings.Contains(text, "Rosa Reyes") || !strings.Contains(text, `"timeZone":"Europe/London"`) || strings.Contains(text, "door") {
		t.Errorf("a link of what is decided: %d %s", r.StatusCode, text)
	}
	if n := a.count(`SELECT count(*) FROM approval_mails WHERE kind = 'sent_back'`); n != 1 {
		t.Errorf("%d emails about sending it back, want 1", n)
	}
}

func TestAnApproveLinkEnds(t *testing.T) {
	t.Parallel()
	for name, ends := range map[string]func(a *app, rosa, audit string){
		"after 30 days":          func(a *app, _, _ string) { a.wait(30 * 24 * time.Hour) },
		"for somebody disabled":  func(a *app, rosa, _ string) { a.exec(`UPDATE users SET disabled_at = 'x' WHERE id = ?`, rosa) },
		"without the permission": func(a *app, rosa, _ string) { a.exec(`UPDATE users SET role_id = NULL WHERE id = ?`, rosa) },
		"away from the site": func(a *app, rosa, _ string) {
			a.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE name = 'Mill Road'`, rosa)
		},
		"for the new auditor": func(a *app, rosa, audit string) {
			a.exec(`UPDATE audits SET auditor_id = ? WHERE id = ?`, rosa, audit)
		},
		"in another company": func(a *app, rosa, _ string) {
			testkit.Elsewhere(a.t, a.db)
			a.exec(`UPDATE users SET company_id = 'other', role_id = NULL, is_owner = 1 WHERE id = ?`, rosa)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			rosa, _ := a.approver("Rosa Reyes")
			a.withActions(a.cookie())
			audit := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
			token := a.approveLink(audit, 1, rosa)
			link := a.opened(token)
			ends(a, rosa, audit)
			refused(t, a.do(withLink("GET", "/api/approve/"+audit, "", link)), http.StatusNotFound, "no_link")
			refused(t, a.do(withLink("PUT", "/api/approve/"+audit+"/approvals/1", approves, link)), http.StatusNotFound, "no_link")
			refused(t, a.openApprove(token, ""), http.StatusNotFound, "no_link")
		})
	}
	t.Run("the window after 12 hours", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		rosa, _ := a.approver("Rosa Reyes")
		a.withActions(a.cookie())
		audit := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
		token := a.approveLink(audit, 1, rosa)
		link := a.opened(token)
		a.wait(12 * time.Hour)
		refused(t, a.do(withLink("GET", "/api/approve/"+audit, "", link)), http.StatusNotFound, "no_link")
		a.opened(token)
	})
	t.Run("guessing", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		rosa, _ := a.approver("Rosa Reyes")
		a.withActions(a.cookie())
		token := a.approveLink(a.text(`SELECT id FROM audits WHERE status = 'waiting'`), 1, rosa)
		for range 10 {
			refused(t, a.openApprove(testkit.NewID(), "192.0.2.9"), http.StatusNotFound, "no_link")
		}
		refused(t, a.openApprove(token, "192.0.2.9"), http.StatusTooManyRequests, "too_many_tries")
		a.opened(token)
	})
}

// TestTheOwnersLinkForTheirOwnAudit has the owner asked while nobody else may approve what they did themselves.
func TestTheOwnersLinkForTheirOwnAudit(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	rosa, _ := a.approver("Rosa Reyes")
	a.withActions(a.cookie())
	audit, owner := a.text(`SELECT id FROM audits WHERE status = 'waiting'`), a.text(`SELECT id FROM users WHERE is_owner = 1`)
	path := "/api/approve/" + audit
	token := a.approveLink(audit, 1, owner)
	refused(t, a.openApprove(token, ""), http.StatusNotFound, "no_link")
	disabled := func(at any) {
		t.Helper()
		a.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, at, rosa)
		if err := a.db.Tx(t.Context(), func(tx *sql.Tx) error {
			return audits.AskAgain(t.Context(), tx, a.text(`SELECT company_id FROM audits WHERE id = ?`, audit), a.clock())
		}); err != nil {
			t.Fatal(err)
		}
	}
	disabled("x")
	link := a.opened(token)
	disabled(nil)
	refused(t, a.do(withLink("GET", path, "", link)), http.StatusNotFound, "no_link")
	refused(t, a.do(withLink("PUT", path+"/approvals/1", approves, link)), http.StatusNotFound, "no_link")
	disabled("x")
	if r := a.do(withLink("PUT", path+"/approvals/1", approves, link)); r.StatusCode != http.StatusOK {
		t.Fatalf("the owner approves with %d", r.StatusCode)
	}
	refused(t, a.do(withLink("GET", path, "", link)), http.StatusConflict, "decided")
}

// TestDecideInTheApp has two people decide at the same time, one signed in and one with a link.
func TestDecideInTheApp(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, func(context.Context, string) ([]byte, bool, error) { return []byte("%PDF-1.7"), true, nil })
	owner := a.cookie()
	rosa, _ := a.approver("Rosa Reyes")
	_, ben := a.person("Ben Hale", model.RoleTypeAdmin, where{})
	_, photos := a.withActions(owner)
	audit := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
	path := "/api/audits/" + audit
	send := model.SaveSend{Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "ann@northside.example"}, {Kind: model.RecipientCc, Email: "tom@northside.example"}}, Subject: "The report"}
	var saved model.Send
	a.send(owner, "PUT", path+"/sends/"+testkit.NewID(), send, &saved)
	if !saved.Held {
		t.Error("the report does not wait")
	}
	var page model.Approving
	a.send(ben, "GET", path+"/approval", nil, &page)
	if !page.May || page.Own || page.Recipients != 2 || page.Report.Approval == nil || page.Report.Approval.AskedName != "Rosa Reyes" {
		t.Errorf("Ben sees %+v", page.Report.Approval)
	}
	a.send(owner, "GET", path+"/approval", nil, &page)
	if !page.Own {
		t.Error("the auditor is not told that it is their own")
	}
	refused(t, a.do(call{method: "PUT", path: path + "/approvals/1", cookie: owner, body: approves}), http.StatusForbidden, "own_audit")
	if e := refused(t, a.do(call{method: "PUT", path: path + "/approvals/1", cookie: ben, body: `{"decision":"sent_back","comment":"  "}`}), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["comment"] == "" {
		t.Errorf("%+v", e)
	}
	for _, round := range []string{"0", "2", "x", "-1"} {
		refused(t, a.do(call{method: "PUT", path: path + "/approvals/" + round, cookie: ben, body: approves}), http.StatusNotFound, "not_found")
	}

	link := a.opened(a.approveLink(audit, 1, rosa))
	var both sync.WaitGroup
	var texts [2]string
	var codes [2]int
	for i, c := range []call{{method: "PUT", path: path + "/approvals/1", cookie: ben, body: sendsBack}, withLink("PUT", "/api/approve/"+audit+"/approvals/1", approves, link)} {
		both.Go(func() {
			r := a.do(c)
			codes[i], texts[i] = r.StatusCode, body(t, r)
		})
	}
	both.Wait()
	if codes[0]+codes[1] != http.StatusOK+http.StatusConflict {
		t.Fatalf("both decide: %v %v", codes, texts)
	}
	first, second := "Ben Hale", "Rosa Reyes"
	late := 1
	if codes[0] == http.StatusConflict {
		first, second, late = second, first, 0
	}
	if !strings.Contains(texts[late], `"code":"decided"`) || !strings.Contains(texts[late], first) || strings.Contains(texts[late], second) {
		t.Errorf("the second one gets %s", texts[late])
	}
	if codes[0] == http.StatusOK {
		// It was sent back. Its photos can still be looked at there, though the audit goes on.
		if r := a.do(call{method: "GET", path: path + "/versions/1/files/" + photos[0] + "/thumb", cookie: ben}); r.StatusCode != http.StatusOK {
			t.Errorf("a photo of the earlier version is %d", r.StatusCode)
		}
	}
	if n := a.count(`SELECT count(*) FROM approval_mails WHERE kind IN ('approved', 'sent_back')`); n != 1 {
		t.Errorf("%s emails about the decision, want 1", strconv.Itoa(n))
	}
}

// The PDF of an audit that waits is another file than the one after the approval.
func TestPDFBeforeAndAfterTheApproval(t *testing.T) {
	t.Parallel()
	var printed []string
	made := newAppWith(t, func(_ context.Context, address string) ([]byte, bool, error) {
		printed = append(printed, address)
		return []byte("%PDF-1.7 " + strconv.Itoa(len(printed))), true, nil
	})
	owner := made.cookie()
	_, rosa := made.approver("Rosa Reyes")
	made.withActions(owner)
	audit := made.text(`SELECT id FROM audits WHERE status = 'waiting'`)
	get := func() string {
		t.Helper()
		if err := made.queue.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		r := made.do(call{method: "GET", path: "/api/audits/" + audit + "/report.pdf", cookie: owner})
		if r.StatusCode != http.StatusOK {
			t.Fatalf("the PDF is %d", r.StatusCode)
		}
		return body(t, r)
	}
	if first, again := get(), get(); first != "%PDF-1.7 1" || again != first {
		t.Errorf("before: %q and %q", first, again)
	}
	if r := made.do(call{method: "PUT", path: "/api/audits/" + audit + "/approvals/1", cookie: rosa, body: approves}); r.StatusCode != http.StatusOK {
		t.Fatal(body(t, r))
	}
	if after := get(); after != "%PDF-1.7 2" {
		t.Errorf("after: %q", after)
	}
}

// Any phone of the auditor gets the whole of an audit that was sent back.
func TestSentBackOnAnotherPhone(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	_, rosa := a.approver("Rosa Reyes")
	mine := a.started(owner)
	path := "/api/audits/" + mine.id
	refused(t, a.do(call{method: "GET", path: path + "/sent-back", cookie: owner}), http.StatusNotFound, "not_found")
	a.send(owner, "PUT", path+"/finish", mine.finish, nil)
	boot := func(cookie string) []model.OwnApproval {
		t.Helper()
		var boot model.Bootstrap
		a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
		return boot.Approvals
	}
	if got := boot(owner); len(got) != 1 || got[0].ID != mine.id || got[0].Status != model.AuditStatusWaiting || got[0].Comment != "" {
		t.Errorf("waiting: %+v", got)
	}
	refused(t, a.do(call{method: "GET", path: path + "/sent-back", cookie: owner}), http.StatusNotFound, "not_found")
	a.send(rosa, "PUT", path+"/approvals/1", model.Decide{Decision: model.DecisionSentBack, Comment: "Look at the door again."}, nil)

	got := boot(owner)
	if len(got) != 1 || got[0].Status != model.AuditStatusSentBack || got[0].Round != 1 || got[0].ByName != "Rosa Reyes" || got[0].Comment != "Look at the door again." || got[0].ChecklistName == "" || got[0].SiteName == "" {
		t.Errorf("sent back: %+v", got)
	}
	if got := boot(rosa); len(got) != 0 {
		t.Errorf("somebody else hears of %+v", got)
	}
	// A phone that does not know of this one has to look first.
	a.exec(`INSERT INTO answers (audit_id, question_id, value, rev, updated_at) VALUES (?, 'not-asked', 'null', 1, ?)`, mine.id, db.Time(a.clock()))
	mine.finish.Round = 1
	refused(t, a.send(owner, "PUT", path+"/finish", mine.finish, nil), http.StatusConflict, "audit_changed")
	mine.finish.Answers["not-asked"] = 1
	var whole model.AuditSentBack
	a.send(owner, "GET", path+"/sent-back", nil, &whole)
	if whole.ChecklistVersionID != mine.details.ChecklistVersionID || whole.Rev != mine.details.Rev || len(whole.Answers) != len(mine.finish.Answers) || whole.Approval == nil || whole.Approval.Round != 1 || whole.Signature != nil {
		t.Errorf("the whole audit has rev %d, %d answers of %d and the approval %+v", whole.Rev, len(whole.Answers), len(mine.finish.Answers), whole.Approval)
	}
	for _, answer := range whole.Answers {
		if mine.finish.Answers[answer.QuestionID] != answer.Rev {
			t.Errorf("%s has rev %d", answer.QuestionID, answer.Rev)
		}
	}
	refused(t, a.do(call{method: "GET", path: path + "/sent-back", cookie: rosa}), http.StatusNotFound, "not_found")
	refused(t, a.do(call{method: "GET", path: path + "/sent-back"}), http.StatusUnauthorized, "not_signed_in")

	// What it lists is all that the next finish needs.
	var report model.AuditReport
	a.send(owner, "PUT", path+"/finish", mine.finish, &report)
	if report.Status != model.AuditStatusWaiting || report.Approval.Round != 2 {
		t.Errorf("finished again it is %s with %+v", report.Status, report.Approval)
	}
}
