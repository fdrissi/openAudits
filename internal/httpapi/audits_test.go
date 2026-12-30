package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// send makes one change and reads what comes back.
func (a *app) send(cookie, method, path string, in, out any) *http.Response {
	a.t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		a.t.Fatal(err)
	}
	r := a.do(call{method: method, path: path, cookie: cookie, body: string(body)})
	if out != nil {
		if r.StatusCode != http.StatusOK {
			a.t.Fatalf("%s %s is %d", method, path, r.StatusCode)
		}
		if err := json.NewDecoder(r.Body).Decode(out); err != nil {
			a.t.Fatal(err)
		}
	}
	return r
}

// audit is one that a phone has started on the opening checks, with an answer to each question.
type audit struct {
	id      string
	details model.AuditDetails
	content model.Content
	finish  model.Finish
}

// started begins an audit and answers everything with Pass.
func (a *app) started(cookie string) audit {
	a.t.Helper()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	list := boot.Checklists[2]
	at := db.Time(a.clock())
	out := audit{id: testkit.NewID(), details: model.AuditDetails{
		ChecklistVersionID: list.VersionID, SiteID: boot.Sites[0].ID, AuditorID: boot.People[0].ID, Date: "2027-01-11", StartedAt: at, Rev: 1,
	}}
	if err := json.Unmarshal(list.Content, &out.content); err != nil {
		a.t.Fatal(err)
	}
	out.finish = model.Finish{
		Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at, Score: new(100), Result: model.ResultPassed,
		Signature: model.Signature{Name: "Amara Osei", SignedAt: at},
	}
	a.send(cookie, "PUT", "/api/audits/"+out.id, out.details, &model.AuditDetails{})
	for _, section := range out.content.Sections {
		for _, q := range section.Groups[0].Questions {
			a.send(cookie, "PUT", "/api/audits/"+out.id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[0].ID, Rev: 1}, &model.AnswerChange{})
			out.finish.Answers[q.ID] = 1
		}
	}
	return out
}

func TestAuditFromStartToFinish(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	path, question := "/api/audits/"+mine.id, mine.content.Sections[0].Groups[0].Questions[0]

	mine.finish.Answers[question.ID] = 2
	e := refused(t, a.send(cookie, "PUT", path+"/finish", mine.finish, nil), http.StatusConflict, "missing")
	if e.Missing == nil || len(e.Missing.Answers) != 1 || e.Missing.Answers[0] != question.ID {
		t.Errorf("missing %+v, want the one answer that is older here", e.Missing)
	}
	e = refused(t, a.send(cookie, "PUT", path+"/answers/"+question.ID, model.AnswerChange{Value: "nonsense", Rev: 2}, nil), http.StatusUnprocessableEntity, "invalid_fields")
	if e.Fields["value"] == "" || e.Message != e.Fields["value"] {
		t.Errorf("refused with %+v", e)
	}
	a.send(cookie, "PUT", path+"/answers/"+question.ID, model.AnswerChange{Value: question.Answers[1].ID, Comment: "Lock broken", Rev: 2}, &model.AnswerChange{})
	action := model.ActionDetails{AuditID: mine.id, QuestionID: question.ID, Text: "Repair the lock", FixerEmail: "locks@outside.example", Priority: model.PriorityHigh, DueDate: "2027-01-13", Rev: 1}
	a.send(cookie, "PUT", "/api/actions/"+testkit.NewID(), action, &model.ActionDetails{})

	refused(t, a.do(call{method: "GET", path: path + "/report.pdf", cookie: cookie}), http.StatusConflict, "audit_in_progress")
	var first, second, report model.AuditReport
	a.send(cookie, "PUT", path+"/finish", mine.finish, &first)
	a.send(cookie, "PUT", path+"/finish", mine.finish, &second)
	a.send(cookie, "GET", path, nil, &report)
	if first.Outcome.Failed != 1 || first.Outcome.Passed != 11 || *first.Outcome.Score != 92 || first.Actions[0].FixerName != "locks@outside.example" {
		t.Errorf("outcome %+v, actions %+v", first.Outcome, first.Actions)
	}
	if one, two, three := fmt.Sprintf("%+v", first.Outcome.Sections), fmt.Sprintf("%+v", second.Outcome.Sections), fmt.Sprintf("%+v", report.Outcome.Sections); one == "" || len(one) != len(two) || len(two) != len(three) || *first.FinishedAt != *second.FinishedAt {
		t.Error("finishing twice gives two results")
	}
	refused(t, a.send(cookie, "PUT", path+"/answers/"+question.ID, model.AnswerChange{Value: nil, Rev: 3}, nil), http.StatusConflict, "audit_finished")
	refused(t, a.do(call{method: "DELETE", path: path, cookie: cookie}), http.StatusConflict, "audit_finished")

	var list model.AuditList
	a.send(cookie, "GET", "/api/audits?status=finished&search=opening%20harbour", nil, &list)
	if len(list.Audits) != 1 || list.Audits[0].ID != mine.id || *list.Audits[0].Score != 92 {
		t.Errorf("list %+v", list)
	}
	for _, query := range []string{"after=x", "status=lost", "result=lost", "days=0", "days=x", "from=2027-02-30", "to=soon"} {
		refused(t, a.do(call{method: "GET", path: "/api/audits?" + query, cookie: cookie}), http.StatusBadRequest, "bad_request")
	}

	open := call{method: "DELETE", path: "/api/audits/" + a.started(cookie).id, cookie: cookie}
	if r := a.do(open); r.StatusCode != http.StatusNoContent {
		t.Errorf("deleting an audit in progress is %d", r.StatusCode)
	}
	refused(t, a.do(open), http.StatusNotFound, "not_found")
}

func TestSiteFromAPhone(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	other := testkit.Elsewhere(t, a.db)
	cookie, id := a.cookie(), testkit.NewID()
	var first, again model.Site
	a.send(cookie, "PUT", "/api/sites/"+id, model.NewSite{Name: " Quay Side ", Code: "LON-CENTRAL-014-EAST", Address: "1 Quay Side"}, &first)
	a.send(cookie, "PUT", "/api/sites/"+id, model.NewSite{Name: "Another name", Code: "AN", Address: "2 Quay Side"}, &again)
	if first.ID != id || first.Name != "Quay Side" || first.TimeZone != "Europe/London" || again != first {
		t.Errorf("first %+v, again %+v", first, again)
	}
	e := refused(t, a.send(cookie, "PUT", "/api/sites/"+testkit.NewID(), model.NewSite{Name: " ", Code: "LON-CENTRAL-014-NORTH"}, nil), http.StatusUnprocessableEntity, "invalid_fields")
	if len(e.Fields) != 3 {
		t.Errorf("fields %v, want name, code and address", e.Fields)
	}
	good := model.NewSite{Name: "Theirs", Code: "TH", Address: "There"}
	refused(t, a.send(cookie, "PUT", "/api/sites/"+other.Site, good, nil), http.StatusNotFound, "not_found")
	refused(t, a.send(cookie, "PUT", "/api/sites/not-an-id", good, nil), http.StatusNotFound, "not_found")
}

func TestAnotherCompanyLooksLikeNothing(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	other := testkit.Elsewhere(t, a.db)
	cookie := a.cookie()
	mine := a.started(cookie)
	action := model.ActionDetails{AuditID: mine.id, QuestionID: mine.content.Sections[0].Groups[0].Questions[0].ID, Text: "x", FixerUserID: mine.details.AuditorID, Priority: model.PriorityLow, DueDate: "2027-01-13", Rev: 9}
	photo := fileOf(mine, model.FileKindPhoto, "photo.jpg", testkit.JPEG(t, 40, 30))
	aSend := model.SaveSend{Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "tom@northside.example"}}, Subject: "x"}
	for _, c := range []struct {
		method, path, theirs string
		body                 any
	}{
		{"GET", "/api/audits/%s", other.Audit, nil},
		{"PUT", "/api/audits/%s", other.Audit, mine.details},
		{"DELETE", "/api/audits/%s", other.Audit, nil},
		{"GET", "/api/audits/%s/report.pdf", other.Audit, nil},
		{"PUT", "/api/audits/%s/finish", other.Audit, mine.finish},
		{"PUT", "/api/audits/%s/answers/q", other.Audit, model.AnswerChange{Rev: 9}},
		{"PUT", "/api/actions/%s", other.Action, action},
		{"PUT", "/api/files/%s", other.File, photo},
		{"PUT", "/api/files/%s/content", other.File, nil},
		{"GET", "/api/files/%s/full", other.File, nil},
		{"DELETE", "/api/files/%s", other.File, nil},
		{"GET", "/api/audits/%s/sends", other.Audit, nil},
		{"PUT", "/api/audits/%s/sends/" + testkit.NewID(), other.Audit, aSend},
		{"PUT", "/api/checklists/%s/delivery", "other-list", model.Delivery{Subject: "x"}},
		{"GET", "/api/setup/checklists/%s", "other-list", nil},
		{"GET", "/api/setup/checklists/%s/file?type=xlsx", "other-list", nil},
		{"PUT", "/api/setup/checklists/%s/name", "other-list", model.ChecklistName{Name: "x"}},
		{"PUT", "/api/setup/checklists/%s/archived", "other-list", model.ArchiveChecklist{Archived: true}},
		{"PUT", "/api/setup/checklists/%s/draft", "other-list", model.SaveDraft{}},
		{"POST", "/api/setup/checklists/%s/publish", "other-list", model.Publish{}},
		{"GET", "/api/schedules/%s", other.Schedule, nil},
		{"PUT", "/api/schedules/%s/stopped", other.Schedule, model.ScheduleStop{From: "2027-01-12", Rev: 2}},
		{"GET", "/api/occurrences/%s", other.Occurrence, nil},
		{"PUT", "/api/occurrences/%s/person", other.Occurrence, model.OccurrencePerson{PersonID: mine.details.AuditorID, Rev: 1}},
		{"PUT", "/api/occurrences/%s/skipped", other.Occurrence, model.OccurrenceSkip{Skipped: true, Reason: "x", Rev: 1}},
	} {
		theirs := a.send(cookie, c.method, fmt.Sprintf(c.path, c.theirs), c.body, nil)
		text := body(t, theirs)
		if theirs.StatusCode != http.StatusNotFound && theirs.StatusCode != http.StatusConflict || strings.Contains(text, "lsewhere") {
			t.Errorf("%s %s is %d %s", c.method, c.path, theirs.StatusCode, text)
		}
		if c.path == "/api/actions/%s" || c.method == "PUT" && c.path == "/api/files/%s" || c.method == "PUT" && c.path == "/api/audits/%s" {
			continue // the same id would be made anew
		}
		nobodys := a.send(cookie, c.method, fmt.Sprintf(c.path, testkit.NewID()), c.body, nil)
		if other := body(t, nobodys); nobodys.StatusCode != theirs.StatusCode || other != text {
			t.Errorf("%s %s: %d %s for theirs, %d %s for an id nobody has", c.method, c.path, theirs.StatusCode, text, nobodys.StatusCode, other)
		}
	}
}

func TestReportPDF(t *testing.T) {
	t.Parallel()
	fail := true
	var a *app
	var address *url.URL
	var picture, elsewhere, mark string // a photo of this report, one of another, and the logo
	a = newAppWith(t, func(_ context.Context, at string) ([]byte, bool, error) {
		if fail {
			return nil, false, errors.New("Chrome is not well")
		}
		var err error
		if address, err = url.Parse(at); err != nil {
			return nil, false, err
		}
		// As the page does: one request with the token.
		r := a.do(call{method: "GET", path: "/api" + address.Path, header: map[string]string{"X-Print-Token": address.Fragment}})
		if text := body(t, r); r.StatusCode != http.StatusOK || !strings.Contains(text, "Opening checks") {
			t.Errorf("the page got %d", r.StatusCode)
		}
		// Then every photo, with the token that came along.
		token := r.Header.Get("X-Print-Token")
		file := call{method: "GET", path: "/api" + address.Path + "/files/" + picture + "/report", header: map[string]string{"X-Print-Token": token}}
		for range 2 {
			if r := a.do(file); r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("the page got no photo: %d", r.StatusCode)
			}
		}
		file.path = "/api" + address.Path + "/logos/" + mark
		if r := a.do(file); r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/png" {
			t.Errorf("the page got no logo: %d", r.StatusCode)
		}
		file.path = "/api" + address.Path + "/files/" + elsewhere + "/report"
		refused(t, a.do(file), http.StatusNotFound, "not_found")
		file.path, file.header = "/api"+address.Path+"/files/"+picture+"/report", nil
		refused(t, a.do(file), http.StatusNotFound, "not_found")
		file.path = "/api" + address.Path + "/logos/" + mark
		refused(t, a.do(file), http.StatusNotFound, "not_found")
		if token == "" || strings.Contains(a.log.String(), token) {
			t.Error("the token for the photos is missing or in the log")
		}
		return []byte("%PDF-1.7 not really"), true, nil
	})
	cookie := a.cookie()
	mine := a.started(cookie)
	data := testkit.JPEG(t, 40, 30)
	for of, into := range map[*audit]*string{&mine: &picture, new(a.started(cookie)): &elsewhere} {
		*into = testkit.NewID()
		a.send(cookie, "PUT", "/api/files/"+*into, fileOf(*of, model.FileKindPhoto, "photo.jpg", data), &model.FileDetails{})
		if r := a.do(content(cookie, *into, data)); r.StatusCode != http.StatusOK {
			t.Fatalf("the photo is %d", r.StatusCode)
		}
	}
	mark = a.savedLogo(cookie)
	a.send(cookie, "PUT", "/api/setup/branding", model.Branding{Name: "Northside Coffee", LogoID: mark, BrandColour: "#1F3A5F"}, &model.Branding{})
	mine.finish.Files[picture] = model.FileState{Rev: 1, SHA256: hash(data)}
	get := call{method: "GET", path: "/api/audits/" + mine.id + "/report.pdf", cookie: cookie}
	run := func() {
		t.Helper()
		if err := a.queue.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &model.AuditReport{})
	for range 2 {
		if r := a.do(get); r.StatusCode != http.StatusAccepted || r.Header.Get("Retry-After") != "2" {
			t.Errorf("while it is made: %d %v", r.StatusCode, r.Header)
		}
	}
	for range 3 {
		run()
		a.wait(time.Minute)
	}
	refused(t, a.do(get), http.StatusServiceUnavailable, "pdf_failed")
	fail = false
	run()
	r := a.do(get)
	if text := body(t, r); r.StatusCode != http.StatusOK || !strings.HasPrefix(text, "%PDF") || r.Header.Get("Content-Type") != "application/pdf" ||
		r.Header.Get("Content-Disposition") != `attachment; filename="Opening checks, Harbour Street, 2027-01-11.pdf"` {
		t.Errorf("got %d %v %s", r.StatusCode, r.Header, text)
	}
	again := call{method: "GET", path: "/api" + address.Path, header: map[string]string{"X-Print-Token": address.Fragment}}
	refused(t, a.do(again), http.StatusNotFound, "not_found")
	again.header = nil
	refused(t, a.do(again), http.StatusNotFound, "not_found")
	if strings.Contains(a.log.String(), address.Fragment) {
		t.Error("the token is in the log")
	}

	// New names leave a finished report as it was, so the same file is given and nothing is queued.
	jobs := func() string {
		var list string
		if err := a.db.Read.QueryRowContext(t.Context(), `SELECT json_group_array(json_array(id, attempts, done_at)) FROM jobs`).Scan(&list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	before := jobs()
	for _, change := range []string{`UPDATE companies SET name = 'Renamed'`, `UPDATE sites SET name = 'Renamed'`, `UPDATE users SET first_name = 'Renamed'`, `UPDATE checklists SET name = 'Renamed'`} {
		if _, err := a.db.Write.ExecContext(t.Context(), change); err != nil {
			t.Fatal(err)
		}
	}
	if r := a.do(get); r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="Opening checks, Harbour Street, 2027-01-11.pdf"` {
		t.Errorf("after new names: %d %v", r.StatusCode, r.Header)
	}
	if after := jobs(); after != before {
		t.Errorf("new names queued a PDF: %s, before %s", after, before)
	}
}

func TestNoChrome(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &model.AuditReport{})
	if err := a.queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := refused(t, a.do(call{method: "GET", path: "/api/audits/" + mine.id + "/report.pdf", cookie: cookie}), http.StatusServiceUnavailable, "chrome_missing")
	if !strings.Contains(e.Message, "Google Chrome") || !strings.Contains(e.Message, "CHROME_PATH") {
		t.Errorf("message %q does not say what is missing", e.Message)
	}
}

func TestTheAppAnswersWhileAPDFIsMade(t *testing.T) {
	t.Parallel()
	started, carryOn := make(chan struct{}), make(chan struct{})
	a := newAppWith(t, func(context.Context, string) ([]byte, bool, error) {
		close(started)
		<-carryOn
		return []byte("%PDF-"), true, nil
	})
	cookie := a.cookie()
	mine := a.started(cookie)
	ctx, stop := context.WithCancel(t.Context())
	var work sync.WaitGroup
	work.Go(func() { a.queue.Run(ctx) })
	a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &model.AuditReport{})
	<-started
	var list model.AuditList
	a.send(cookie, "GET", "/api/audits", nil, &list)
	second := a.started(cookie)
	if len(list.Audits) != 1 || second.id == "" {
		t.Error("the list or a new audit did not work while a PDF was made")
	}
	close(carryOn)
	stop()
	work.Wait()
}
