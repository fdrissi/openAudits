package httpapi_test

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/httpapi"
	"audit/internal/model"
	"audit/internal/sheets"
	"audit/internal/testkit"
)

const outside = "contractor@outside.example"

// withActions finishes an audit with an action for somebody outside at the first question, another at the second, and
// a photo at each of the two. It returns the ids of both.
func (a *app) withActions(cookie string) (actions, photos []string) {
	a.t.Helper()
	mine := a.started(cookie)
	data := testkit.JPEG(a.t, 400, 300)
	for i := range 2 {
		q := mine.content.Sections[0].Groups[0].Questions[i]
		a.send(cookie, "PUT", "/api/audits/"+mine.id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[1].ID, Comment: "Not for others", Rev: 2}, &model.AnswerChange{})
		mine.finish.Answers[q.ID] = 2
		action, photo := testkit.NewID(), testkit.NewID()
		a.send(cookie, "PUT", "/api/actions/"+action, model.ActionDetails{
			AuditID: mine.id, QuestionID: q.ID, Text: "Mend it", FixerEmail: outside, Priority: model.PriorityHigh, DueDate: "2027-01-12", Rev: 1}, &model.ActionDetails{})
		mine.finish.Actions[action] = 1
		details := fileOf(mine, model.FileKindPhoto, "photo.jpg", data)
		details.QuestionID, details.Width, details.Height, details.Marks = q.ID, 400, 300, []model.Mark{}
		a.send(cookie, "PUT", "/api/files/"+photo, details, &model.FileDetails{})
		if r := a.do(content(cookie, photo, data)); r.StatusCode != http.StatusOK {
			a.t.Fatal(body(a.t, r))
		}
		mine.finish.Files[photo] = model.FileState{Rev: 1, SHA256: hash(data)}
		actions, photos = append(actions, action), append(photos, photo)
	}
	r := a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, nil)
	if text := body(a.t, r); r.StatusCode != http.StatusOK {
		a.t.Fatal(text)
	}
	return actions, photos
}

func (a *app) newLink(action string) string {
	a.t.Helper()
	var token string
	if err := a.db.Tx(a.t.Context(), func(tx *sql.Tx) (err error) {
		if token, err = a.actions.NewLink(a.t.Context(), tx, action, outside); err != nil {
			return err
		}
		return a.actions.LinkSent(a.t.Context(), tx, action, token)
	}); err != nil {
		a.t.Fatal(err)
	}
	return token
}

// openLink does what the page of a link does first.
func (a *app) openLink(token, session, address string) *http.Response {
	a.t.Helper()
	return a.do(call{method: "POST", path: "/api/fix", body: `{"token":"` + token + `"}`, cookie: session, address: address})
}

// byLink is a request with the cookie of a link and nothing else.
func byLink(method, path, body string, cookie *http.Cookie) call {
	return call{method: method, path: path, body: body, header: map[string]string{"Cookie": "fix=" + cookie.Value}}
}

func TestALinkOpensOneActionAndNothingElse(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	session := a.cookie()
	actions, photos := a.withActions(session)
	token := a.newLink(actions[0])
	r := a.openLink(token, session, "")
	if r.StatusCode != http.StatusOK || len(r.Cookies()) != 1 {
		t.Fatalf("%d, %v: %s", r.StatusCode, r.Cookies(), body(t, r))
	}
	cookie := r.Cookies()[0]
	if cookie.Name != "fix" || cookie.Path != "/api/fix/"+actions[0] || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 12*60*60 {
		t.Errorf("the cookie is %+v", cookie)
	}
	if a.me(session) != http.StatusOK {
		t.Error("the link ended the session of somebody who signed in")
	}

	// Every address there is, also one that is added later.
	var tried, own int
	var auditID string
	if err := a.db.Read.QueryRow(`SELECT audit_id FROM actions WHERE id = ?`, actions[0]).Scan(&auditID); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"/api/print/": testkit.NewID(), "/api/audits/": auditID, "/api/files/": photos[0]}
	for _, pattern := range httpapi.Patterns() {
		method, path, _ := strings.Cut(pattern, " ")
		if strings.HasPrefix(path, "/api/fix/") {
			own++
			continue
		}
		if strings.HasPrefix(path, "/api/approve/") {
			refused(t, a.do(byLink(method, strings.NewReplacer("{id}", auditID, "{round}", "1", "{copy}", "full", "{fileId}", photos[0]).Replace(path), "{}", cookie)), http.StatusNotFound, "no_link")
			continue
		}
		tried++
		id := actions[0]
		for start, other := range ids {
			if strings.HasPrefix(path, start) {
				id = other
			}
		}
		path = strings.NewReplacer("{id}", id, "{copy}", "full", "{fileId}", photos[0], "{questionId}", "x", "{sendId}", testkit.NewID(), "{changeId}", testkit.NewID()).Replace(path)
		c := byLink(method, path, "{}", cookie)
		c.header["Cookie"] += "; session=" + cookie.Value
		switch r := a.do(c); method + " " + path {
		case "GET /api/health":
		case "POST /api/session", "DELETE /api/session", "POST /api/fix", "POST /api/approve", "GET /api/password", "POST /api/password/ask", "POST /api/password/link", "PUT /api/password": // these need nobody, and give nothing for an empty body
			if text := body(t, r); strings.Contains(text, "Mend it") || r.StatusCode == http.StatusOK && text != `{"mailServer":false}` {
				t.Errorf("%s %s is %d %s", method, path, r.StatusCode, text)
			}
		default:
			if want := http.StatusUnauthorized; r.StatusCode != want && !(strings.HasPrefix(path, "/api/print/") && r.StatusCode >= 400) {
				t.Errorf("%s %s is %d with the cookie of a link", method, path, r.StatusCode)
			}
		}
	}
	if tried < 60 || own != 6 {
		t.Errorf("%d addresses tried, and %d of the link", tried, own)
	}

	// Its own action: what it shows, and what it does not.
	home := "/api/fix/" + actions[0]
	r = a.do(byLink("GET", home, "", cookie))
	text := body(t, r)
	var shown map[string]any
	if err := json.Unmarshal([]byte(text), &shown); err != nil || r.StatusCode != http.StatusOK || shown["id"] != actions[0] || shown["giverName"] != "Amara Osei" {
		t.Fatalf("%d %s", r.StatusCode, text)
	}
	for _, not := range []string{auditID, actions[1], photos[1], "Not for others", "score", "passed", outside} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(not)) {
			t.Errorf("the page of a link learns %q: %s", not, text)
		}
	}
	for path, want := range map[string]int{
		home + "/files/" + photos[0] + "/full":                     http.StatusOK,
		home + "/files/" + photos[1] + "/full":                     http.StatusNotFound,
		home + "/files/" + testkit.NewID() + "/full":               http.StatusNotFound,
		"/api/fix/" + actions[1]:                                   http.StatusNotFound,
		"/api/fix/" + actions[1] + "/files/" + photos[1] + "/full": http.StatusNotFound,
	} {
		if r := a.do(byLink("GET", path, "", cookie)); r.StatusCode != want {
			t.Errorf("%s is %d, want %d", path, r.StatusCode, want)
		}
	}
	// A session of a person is not one of a link, and the other way round.
	if r := a.do(call{method: "GET", path: home, header: map[string]string{"Cookie": "fix=" + session}}); r.StatusCode != http.StatusNotFound {
		t.Errorf("the session of a person opens a link: %d", r.StatusCode)
	}

	// What only an approver may do.
	for _, step := range []model.ActionStep{model.ActionStepApprove, model.ActionStepSendBack, model.ActionStepOpenAgain, model.ActionStepAnswerTime, model.ActionStepChangeDate, model.ActionStepFixer, model.ActionStepNewLink} {
		change := toJSON(t, model.ActionChange{Rev: 1, Step: step, Text: "x", Date: "2027-01-20", Answer: "", FixerEmail: "", At: db.Time(a.clock())})
		refused(t, a.do(byLink("PUT", home+"/changes/"+testkit.NewID(), change, cookie)), http.StatusForbidden, "not_allowed")
	}

	reportNow := func(want ...model.FixedAction) model.AuditReport {
		t.Helper()
		var report model.AuditReport
		a.send(session, "GET", "/api/audits/"+auditID, nil, &report)
		if !reflect.DeepEqual(report.Fixed, want) {
			t.Errorf("the page of the report has as fixed %+v, want %+v", report.Fixed, want)
		}
		report.Fixed = nil
		return report
	}
	signed := reportNow()

	// A fix with a photo, sent twice.
	photo, change, data := testkit.NewID(), testkit.NewID(), testkit.JPEG(t, 300, 200)
	details := toJSON(t, model.FileDetails{Kind: model.FileKindPhoto, Name: "fix.jpg", Size: len(data), SHA256: hash(data), Width: 300, Height: 200, Marks: []model.Mark{}, TakenAt: db.Time(a.clock()), Rev: 1})
	bytes := byLink("PUT", home+"/files/"+photo+"/content", string(data), cookie)
	bytes.header["X-Content-Sha256"] = hash(data)
	fixed := toJSON(t, model.ActionChange{Rev: 1, Step: model.ActionStepFixed, Text: "It is mended", Date: "2027-01-11", Photos: []string{photo}, At: db.Time(a.clock())})
	refused(t, a.do(byLink("PUT", home+"/changes/"+change, fixed, cookie)), http.StatusConflict, "missing")
	for range 2 {
		for _, c := range []call{byLink("PUT", home+"/files/"+photo, details, cookie), bytes, byLink("PUT", home+"/changes/"+change, fixed, cookie)} {
			if r := a.do(c); r.StatusCode != http.StatusOK {
				t.Fatalf("%s %s is %d %s", c.method, c.path, r.StatusCode, body(t, r))
			}
		}
	}
	if n := a.count(`SELECT count(*) FROM action_events WHERE action_id = ?`, actions[0]); n != 2 {
		t.Errorf("%d lines of history, want 2", n)
	}
	refused(t, a.do(byLink("DELETE", home+"/files/"+photo, "", cookie)), http.StatusUnprocessableEntity, "invalid_fields")

	// The owner sees the photo, and an old copy of the action is refused with the action as it is.
	if r := a.do(call{method: "GET", path: "/api/files/" + photo + "/thumb", cookie: session}); r.StatusCode != http.StatusOK {
		t.Errorf("the owner gets %d for a photo of the fix", r.StatusCode)
	}
	detail := refused(t, a.send(session, "PUT", "/api/actions/"+actions[0]+"/changes/"+testkit.NewID(),
		model.ActionChange{Rev: 1, Step: model.ActionStepOpenAgain, Text: "x", At: db.Time(a.clock())}, nil), http.StatusConflict, "action_changed")
	if detail.Action == nil || detail.Action.Rev != 2 || detail.Action.Status != model.ActionStatusClosed {
		t.Errorf("the refusal has %+v", detail.Action)
	}

	// The page of the report has the fix next to what was signed.
	ofFix := model.ActionPhoto{ID: photo, Width: 300, Height: 200, Marks: []model.Mark{}, EventID: change}
	if now := reportNow(model.FixedAction{ActionID: actions[0], On: "2027-01-11", Photos: []model.ActionPhoto{ofFix}}); !reflect.DeepEqual(now, signed) {
		t.Errorf("what was signed is now %+v, want %+v", now, signed)
	}

	// Signing out ends the session and not the link; a new fixer ends the link that is open in a window.
	a.send(session, "PUT", "/api/actions/"+actions[0]+"/changes/"+testkit.NewID(), model.ActionChange{Rev: 2, Step: model.ActionStepOpenAgain, Text: "x", At: db.Time(a.clock())}, &model.ActionDetail{})
	reportNow()
	a.do(call{method: "DELETE", path: "/api/session", cookie: session})
	if r := a.do(byLink("GET", home, "", cookie)); r.StatusCode != http.StatusOK {
		t.Errorf("after signing out the link is %d", r.StatusCode)
	}
	session = a.cookie()
	a.send(session, "PUT", "/api/actions/"+actions[0]+"/changes/"+testkit.NewID(),
		model.ActionChange{Rev: 3, Step: model.ActionStepFixer, FixerEmail: "second@outside.example", At: db.Time(a.clock())}, &model.ActionDetail{})
	refused(t, a.do(byLink("GET", home, "", cookie)), http.StatusNotFound, "no_link")
	for name, secret := range map[string]string{"token": token, "cookie": cookie.Value} {
		if strings.Contains(a.log.String(), secret) {
			t.Errorf("the log has the %s", name)
		}
	}
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestLinksThatDoNotWork(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	actions, _ := a.withActions(a.cookie())
	ended := a.newLink(actions[0])
	a.newLink(actions[0])
	a.wait(8 * 24 * time.Hour)
	works := a.newLink(actions[0])
	other := "x"
	if works[0] == 'x' {
		other = "y"
	}
	changed := other + works[1:]
	var texts []string
	for _, token := range []string{ended, changed, "", strings.Repeat("A", 43)} {
		r := a.openLink(token, "", "192.0.2.7")
		if len(r.Cookies()) > 0 {
			t.Error("a link that does not work gives a cookie")
		}
		texts = append(texts, body(t, r))
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("%d", r.StatusCode)
		}
	}
	if len(slices.Compact(texts)) != 1 || !strings.Contains(texts[0], "Ask the person who gave you the action") {
		t.Errorf("the answers differ: %v", texts)
	}
	for range 6 {
		a.openLink("wrong", "", "192.0.2.7")
	}
	r := a.openLink(works, "", "192.0.2.7")
	if wait := r.Header.Get("Retry-After"); wait == "" {
		t.Error("no Retry-After")
	}
	refused(t, r, http.StatusTooManyRequests, "too_many_tries")
	if r := a.openLink(works, "", "192.0.2.8"); r.StatusCode != http.StatusOK {
		t.Errorf("from another address it is %d", r.StatusCode)
	}
	for _, token := range []string{ended, changed, works} {
		if strings.Contains(a.log.String(), token) {
			t.Error("a token is in the log")
		}
	}
}

func TestActionsOverHTTP(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	other := testkit.Elsewhere(t, a.db)
	if _, err := a.db.Write.Exec(`UPDATE actions SET given_at = created_at, given_by = fixer_user_id WHERE id = ?`, other.Action); err != nil {
		t.Fatal(err)
	}
	cookie := a.cookie()
	actions, _ := a.withActions(cookie)
	var list model.ActionList
	a.send(cookie, "GET", "/api/actions?tab=open", nil, &list)
	if len(list.Actions) != 2 || list.Counts.Open != 2 {
		t.Errorf("%+v", list)
	}
	a.send(cookie, "GET", "/api/actions?tab=open&mine=1", nil, &list)
	if len(list.Actions) != 0 || list.Counts.Open != 0 {
		t.Errorf("mine: %+v", list)
	}
	for _, query := range []string{"", "?tab=some", "?tab=open&from=-1", "?tab=open&from=x"} {
		refused(t, a.do(call{method: "GET", path: "/api/actions" + query, cookie: cookie}), http.StatusBadRequest, "bad_request")
	}
	var choices model.ActionChoices
	a.send(cookie, "GET", "/api/actions/choices", nil, &choices)
	if len(choices.Sites) != 1 || len(choices.Fixers) == 0 || len(choices.Priorities) == 0 {
		t.Fatalf("%+v", choices)
	}
	// Every filter gets through: each one alone finds something, and with one that fits nothing there is nothing.
	for name, value := range map[string]string{"site": choices.Sites[0].ID, "fixer": choices.Fixers[0].ID, "priority": choices.Priorities[0], "search": strings.ToUpper(choices.Sites[0].Name)} {
		a.send(cookie, "GET", "/api/actions?tab=all&"+url.Values{name: {value}}.Encode(), nil, &list)
		if len(list.Actions) == 0 || list.Counts.Open != len(list.Actions) {
			t.Errorf("%s: %+v", name, list)
		}
		a.send(cookie, "GET", "/api/actions?tab=all&"+url.Values{name: {value + "?"}}.Encode(), nil, &list)
		if len(list.Actions) != 0 || list.Counts.Open != 0 {
			t.Errorf("%s of nothing: %+v", name, list)
		}
	}
	mine := call{method: "GET", path: "/api/actions/mine", cookie: cookie}
	r := a.do(mine)
	if text := body(t, r); text != "[]" {
		t.Errorf("mine: %s", text)
	}
	mine.header = map[string]string{"If-None-Match": r.Header.Get("ETag")}
	if r := a.do(mine); r.StatusCode != http.StatusNotModified {
		t.Errorf("the same again is %d", r.StatusCode)
	}
	change := model.ActionChange{Rev: 1, Step: model.ActionStepStart, At: db.Time(a.clock())}
	for _, c := range []struct {
		method, path string
		in           any
	}{{"GET", "/api/actions/" + other.Action, nil}, {"PUT", "/api/actions/" + other.Action + "/changes/" + testkit.NewID(), change}} {
		refused(t, a.send(cookie, c.method, c.path, c.in, nil), http.StatusNotFound, "not_found")
	}
	// A photo that is on its way to a fix belongs to the one who sends it, and to that action.
	data, photo := testkit.JPEG(t, 300, 200), testkit.NewID()
	details := model.FileDetails{ActionID: actions[0], Kind: model.FileKindPhoto, Name: "fix.jpg", Size: len(data), SHA256: hash(data), Width: 300, Height: 200, Marks: []model.Mark{}, TakenAt: db.Time(a.clock()), Rev: 1}
	a.send(cookie, "PUT", "/api/files/"+photo, details, &model.FileDetails{})
	if r := a.do(content(cookie, photo, data)); r.StatusCode != http.StatusOK {
		t.Fatal(body(t, r))
	}
	password := `(SELECT password_hash FROM users WHERE is_owner = 1 AND company_id <> 'other')`
	if _, err := a.db.Write.Exec(`UPDATE users SET password_hash = ` + password + ` WHERE first_name = 'Tom'`); err != nil {
		t.Fatal(err)
	}
	tom := sessionCookie(t, a.signIn("tom@northside.example", testkit.Password)).Value
	for _, c := range []call{
		{method: "GET", path: "/api/files/" + photo + "/thumb", cookie: tom}, content(tom, photo, data), {method: "DELETE", path: "/api/files/" + photo, cookie: tom},
		{method: "GET", path: "/api/actions/" + actions[0], cookie: tom},
	} {
		refused(t, a.do(c), http.StatusNotFound, "not_found")
	}
	if r := a.do(call{method: "DELETE", path: "/api/files/" + photo, cookie: cookie}); r.StatusCode != http.StatusNoContent {
		t.Errorf("taking the photo away is %d", r.StatusCode)
	}

	// A reminder: the ids of what is shown, the question, and the emails. Only for who may approve.
	var ids []string
	a.send(cookie, "GET", "/api/actions/open-ones?tab=open", nil, &ids)
	var question model.ReminderQuestion
	a.send(cookie, "POST", "/api/actions/reminder", model.ReminderAsk{Actions: append(ids, other.Action)}, &question)
	if len(ids) != 2 || question.New.Actions != 2 || question.Gone != 1 {
		t.Errorf("%v, %+v", ids, question)
	}
	path, press := "/api/actions/reminders/"+testkit.NewID(), model.ReminderSend{Actions: ids, Seen: question.Seen}
	var first, again model.ReminderSize
	a.send(cookie, "PUT", path, press, &first)
	a.send(cookie, "PUT", path, press, &again)
	if n := a.count(`SELECT count(*) FROM reminders`); n != 1 || first.Actions != 2 || again != first {
		t.Errorf("%d reminders, %+v and %+v", n, first, again)
	}
	refused(t, a.send(cookie, "POST", "/api/actions/reminder", model.ReminderAsk{}, nil), http.StatusUnprocessableEntity, "invalid_fields")
	refused(t, a.do(call{method: "GET", path: "/api/actions/open-ones", cookie: cookie}), http.StatusBadRequest, "bad_request")
	for _, session := range []struct {
		cookie, code string
		status       int
	}{{tom, "not_allowed", http.StatusForbidden}, {"", "not_signed_in", http.StatusUnauthorized}} {
		refused(t, a.do(call{method: "GET", path: "/api/actions/open-ones?tab=open", cookie: session.cookie}), session.status, session.code)
		refused(t, a.send(session.cookie, "POST", "/api/actions/reminder", model.ReminderAsk{Actions: ids}, nil), session.status, session.code)
		refused(t, a.send(session.cookie, "PUT", "/api/actions/reminders/"+testkit.NewID(), press, nil), session.status, session.code)
	}
}

func TestExportOverHTTP(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	actions, _ := a.withActions(cookie)
	export := func(query string) *http.Response {
		return a.do(call{method: "GET", path: "/api/actions/export?" + query, cookie: cookie})
	}
	for kind, contentType := range map[string]string{"csv": "text/csv; charset=utf-8", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"} {
		r := export("tab=all&type=" + kind)
		if h := r.Header; r.StatusCode != http.StatusOK || h.Get("Content-Type") != contentType || h.Get("Content-Disposition") != `attachment; filename="Actions `+a.clock().Format(time.DateOnly)+`.`+kind+`"` || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d, %v", kind, r.StatusCode, h)
		}
		table, err := sheets.Read(t.Context(), []byte(body(t, r)))
		if err != nil || len(table.Rows) != 3 || table.Rows[1].Cells[1] != "Mend it" {
			t.Errorf("%s: %+v, %v", kind, table, err)
		}
		if table, err := sheets.Read(t.Context(), []byte(body(t, export("tab=done&type="+kind)))); err != nil || len(table.Rows) != 1 {
			t.Errorf("%s with nothing in it: %+v, %v", kind, table, err)
		}
	}
	refused(t, export("tab=all"), http.StatusNotFound, "not_found")
	refused(t, export("tab=all&type=pdf"), http.StatusNotFound, "not_found")
	refused(t, export("type=csv"), http.StatusBadRequest, "bad_request")
	refused(t, a.do(call{method: "GET", path: "/api/actions/export?tab=all&type=csv"}), http.StatusUnauthorized, "not_signed_in")

	// What goes wrong at the start is an answer like any other. What goes wrong later breaks the download off, also a
	// compressed one, so that nobody takes a part for all of it.
	if _, err := a.db.Write.Exec(`WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 1200)
		INSERT INTO actions (id, company_id, audit_id, question_id, text, fixer_user_id, fixer_email, priority, due_date, status, rev, created_at, updated_at,
			approval_required, given_at, given_by, question, priority_id, priority_name, priority_colour)
		SELECT printf('01900000-0000-7000-8000-%012d', i), company_id, audit_id, question_id, hex(randomblob(60)), fixer_user_id, fixer_email, priority, '2027-02-01', 'open', 1, created_at, updated_at,
			0, iif(i = 1100, 'x', given_at), given_by, question, priority_id, priority_name, priority_colour FROM actions, n WHERE id = ?`, actions[0]); err != nil {
		t.Fatal(err)
	}
	failed := export("tab=all&type=xlsx")
	if refused(t, failed, http.StatusInternalServerError, "unexpected"); failed.Header.Get("Content-Disposition") != "" {
		t.Errorf("an error comes as a file: %v", failed.Header)
	}
	server := httptest.NewServer(a.handler)
	defer server.Close()
	for _, compressed := range []bool{false, true} {
		r, err := http.NewRequest("GET", server.URL+"/api/actions/export?tab=all&type=csv", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Cookie", "session="+cookie)
		client := &http.Client{Transport: &http.Transport{DisableCompression: !compressed}}
		answer, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		part, err := io.ReadAll(answer.Body)
		answer.Body.Close()
		client.CloseIdleConnections()
		if err == nil || answer.StatusCode != http.StatusOK || answer.Uncompressed != compressed || len(part) < 20_000 {
			t.Errorf("compressed %v: %d with %d bytes and %v", compressed, answer.StatusCode, len(part), err)
		}
	}
}
