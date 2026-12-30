package httpapi_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/downloads"
	"audit/internal/files"
	"audit/internal/httpapi"
	"audit/internal/jobs"
	"audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/photos"
	"audit/internal/results"
	"audit/internal/schedule"
	"audit/internal/seed"
	"audit/internal/setup"
	"audit/internal/storages"
	"audit/internal/testkit"
)

const origin = "http://127.0.0.1:8080"

// app is the whole server with a clock that only moves when a test moves it.
type app struct {
	t        *testing.T
	db       *db.DB
	handler  http.Handler
	log      bytes.Buffer
	mu       sync.Mutex
	now      time.Time
	queue    *jobs.Queue
	actions  *actions.Service
	schedule *schedule.Service
	files    *files.Service
	storages *storages.Service
	dir      string // where the files are
	mails    string // where the emails are, because there is no mail server
	reports  string // where the PDFs are
	made     string // where the zips and the large exports are
}

func newApp(t *testing.T) *app {
	t.Helper()
	return newAppWith(t, nil)
}

// newAppWith takes something that stands in for Chrome. nil means there is no Chrome.
func newAppWith(t *testing.T, print pdf.Print) *app {
	t.Helper()
	return newAppDrawing(t, print, nil)
}

// newAppDrawing also takes something that draws the marks of photos.
func newAppDrawing(t *testing.T, print pdf.Print, draw photos.Draw) *app {
	t.Helper()
	a := &app{t: t, now: testkit.Start, mails: filepath.Join(t.TempDir(), "mail"), reports: filepath.Join(t.TempDir(), "reports"), made: filepath.Join(t.TempDir(), "downloads")}
	a.db, _, a.dir = testkit.SampleWithFiles(t)
	log := slog.New(slog.NewTextHandler(&a.log, nil))
	a.queue = jobs.New(a.db, log, a.clock)
	a.files, a.storages = testkit.FilesIn(t, storages.Options{DB: a.db, Queue: a.queue, Dir: a.dir, Log: log, Now: a.clock, Wait: 300 * time.Millisecond})
	a.queue.Handle(audits.DropJob, a.files.Drop)
	saved := audits.New(a.db, log, a.clock)
	a.actions = actions.New(a.db, testkit.Secret, a.clock)
	saved.OnFinish(a.actions.Give)
	a.schedule = schedule.New(a.db, a.clock)
	saved.OnBegin(a.schedule.Start)
	saved.OnFinish(a.schedule.Finish)
	saved.OnRemove(a.schedule.Remove)
	a.queue.Handle(schedule.Job, a.schedule.PlanAll)
	a.queue.Handle(schedule.WatchJob, a.schedule.Watch)
	told := messages.New(a.db, a.clock)
	a.queue.Handle(messages.SettleJob, told.SettleAll)
	a.queue.Handle(actions.WeeklyJob, a.actions.Weekly)
	if err := errors.Join(schedule.Begin(t.Context(), a.db.Write, a.now), actions.BeginWeekly(t.Context(), a.db.Write, a.now), messages.Begin(t.Context(), a.db.Write, a.now)); err != nil {
		t.Fatal(err)
	}
	reports := pdf.New(pdf.Options{DB: a.db, Audits: saved, Files: a.files, Queue: a.queue, Print: print, Base: origin, Dir: a.reports, Now: a.clock})
	seen := photos.New(photos.Options{DB: a.db, Files: a.files, Draw: draw, Base: origin, Now: a.clock})
	made, err := downloads.New(downloads.Options{DB: a.db, Audits: saved, PDFs: reports, Photos: seen, Queue: a.queue, Log: log, Dir: a.made, Now: a.clock})
	if err != nil {
		t.Fatal(err)
	}
	sending, err := mail.New(mail.Options{
		DB: a.db, Audits: saved, Actions: a.actions, Planned: a.schedule, PDFs: reports, Queue: a.queue, Log: log, Now: a.clock, Secret: testkit.Secret, Origin: origin, Dir: a.mails,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.New(httpapi.Options{
		DB: a.db, Auth: auth.New(a.db, testkit.Secret, a.clock), Audits: saved, Actions: a.actions, Files: a.files, Storages: a.storages, Reports: reports, Downloads: made, Mail: sending, SetUp: setup.New(a.db, a.clock), Checklists: checklists.New(a.db, a.clock), Schedule: a.schedule, Messages: told, Results: results.New(a.db, a.clock), Photos: seen, Queue: a.queue, Log: log, Now: a.clock, Origin: origin,
		Client: fstest.MapFS{
			"index.html":             {Data: []byte("<!doctype html><title>Audit</title>")},
			"fix.html":               {Data: []byte("<!doctype html><title>Fix action</title>")},
			"approve.html":           {Data: []byte("<!doctype html><title>Approve audit</title>")},
			"assets/app-1a2b3c4d.js": {Data: []byte("console.log('app')")},
			"sw.js":                  {Data: []byte("addEventListener('fetch', () => {})")},
			"manifest.webmanifest":   {Data: []byte(`{"name":"Audits"}`)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.handler = handler
	return a
}

func (a *app) clock() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now
}

func (a *app) wait(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = a.now.Add(d)
}

type call struct {
	method, path, body, cookie, address string
	header                              map[string]string
}

// do sends one request, with our own Origin unless the call names another.
func (a *app) do(c call) *http.Response {
	r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	r.RemoteAddr = "192.0.2.1:5000"
	if c.address != "" {
		r.RemoteAddr = c.address + ":5000"
	}
	r.Header.Set("Origin", origin)
	if c.cookie != "" {
		r.Header.Set("Cookie", "session="+c.cookie)
	}
	for name, value := range c.header {
		r.Header.Set(name, value)
		if value == "" {
			r.Header.Del(name)
		}
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w.Result()
}

func (a *app) signIn(email, password string) *http.Response {
	return a.do(call{method: "POST", path: "/api/session", body: fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)})
}

// cookie signs the owner in and returns the token.
func (a *app) cookie() string {
	a.t.Helper()
	return sessionCookie(a.t, a.signIn(seed.OwnerEmail, testkit.Password)).Value
}

func (a *app) me(cookie string) int {
	return a.do(call{method: "GET", path: "/api/me", cookie: cookie}).StatusCode
}

func sessionCookie(t *testing.T, r *http.Response) *http.Cookie {
	t.Helper()
	if r.StatusCode != http.StatusOK || len(r.Cookies()) != 1 {
		t.Fatalf("status %d with %d cookies, want 200 with one", r.StatusCode, len(r.Cookies()))
	}
	return r.Cookies()[0]
}

func body(t *testing.T, r *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// refused checks the status and the one shape of an error, and returns it.
func refused(t *testing.T, r *http.Response, status int, code string) model.ErrorDetail {
	t.Helper()
	var out model.ErrorResponse
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		t.Fatalf("status %d: %v", r.StatusCode, err)
	}
	if r.StatusCode != status || out.Error.Code != code || out.Error.Message == "" || out.Error.Fields == nil {
		t.Fatalf("got %d %+v, want %d %s with a message and fields", r.StatusCode, out.Error, status, code)
	}
	return out.Error
}

func TestSignInAndOut(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	r := a.signIn("  Owner@Northside.example ", testkit.Password)
	c := sessionCookie(t, r)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure || c.MaxAge != 90*24*60*60 || len(c.Value) != 43 {
		t.Errorf("cookie %+v", c)
	}
	var me model.Me
	if err := json.Unmarshal([]byte(body(t, r)), &me); err != nil || me.Email != seed.OwnerEmail || me.FirstName != "Amara" || !me.IsOwner {
		t.Errorf("signed in as %+v, %v", me, err)
	}
	var stored int
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT count(*) FROM sessions WHERE instr(token_hash, ?) > 0`, c.Value).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("the token itself is stored (%d, %v)", stored, err)
	}
	if got := a.me(c.Value); got != http.StatusOK {
		t.Fatalf("GET /api/me is %d after signing in", got)
	}
	// Signing out twice is the same as once.
	for range 2 {
		r := a.do(call{method: "DELETE", path: "/api/session", cookie: c.Value})
		if r.StatusCode != http.StatusNoContent || r.Cookies()[0].MaxAge >= 0 {
			t.Errorf("sign out: %d %v", r.StatusCode, r.Cookies())
		}
	}
	refused(t, a.do(call{method: "GET", path: "/api/me", cookie: c.Value}), http.StatusUnauthorized, "not_signed_in")
}

func TestSignInTwiceKeepsOneSession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	first := a.cookie()
	r := a.do(call{method: "POST", path: "/api/session", cookie: first, body: fmt.Sprintf(`{"email":%q,"password":%q}`, seed.OwnerEmail, testkit.Password)})
	second := sessionCookie(t, r).Value
	if a.me(first) != http.StatusUnauthorized || a.me(second) != http.StatusOK {
		t.Error("the second sign-in must replace the first session of the same browser")
	}
}

func TestWrongPasswordAndUnknownEmailLookTheSame(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	if _, err := a.db.Write.ExecContext(t.Context(), `UPDATE users SET password_hash = '' WHERE first_name = 'Tom'`); err != nil {
		t.Fatal(err)
	}
	wrong := refused(t, a.signIn(seed.OwnerEmail, "not the password"), http.StatusUnauthorized, "wrong_sign_in")
	unknown := refused(t, a.signIn("nobody@northside.example", testkit.Password), http.StatusUnauthorized, "wrong_sign_in")
	noPassword := refused(t, a.signIn("tom@northside.example", testkit.Password), http.StatusUnauthorized, "wrong_sign_in")
	if wrong.Message != unknown.Message || wrong.Message != noPassword.Message {
		t.Errorf("messages differ: %q, %q, %q", wrong.Message, unknown.Message, noPassword.Message)
	}
}

func TestDisabledPerson(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	if _, err := a.db.Write.ExecContext(t.Context(), `UPDATE users SET disabled_at = ?`, db.Time(a.now)); err != nil {
		t.Fatal(err)
	}
	refused(t, a.do(call{method: "GET", path: "/api/me", cookie: cookie}), http.StatusUnauthorized, "not_signed_in")
	// Only who knows the password learns that.
	ended := refused(t, a.signIn(seed.OwnerEmail, testkit.Password), http.StatusForbidden, "access_ended")
	wrong := refused(t, a.signIn(seed.OwnerEmail, "not the password"), http.StatusUnauthorized, "wrong_sign_in")
	var owner string
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT id FROM users WHERE is_owner = 1`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if ended.PersonID != owner || wrong.PersonID != "" {
		t.Errorf("the person is %q for the right password and %q for a wrong one", ended.PersonID, wrong.PersonID)
	}
}

func TestSignInFields(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	e := refused(t, a.signIn("owner", ""), http.StatusUnprocessableEntity, "invalid_fields")
	if len(e.Fields) != 2 || e.Fields["email"] == "" || e.Fields["password"] == "" {
		t.Errorf("fields %v, want email and password", e.Fields)
	}
}

func TestLockedAfterWrongTries(t *testing.T) {
	t.Parallel()
	t.Run("one email", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		for range 5 {
			refused(t, a.signIn(seed.OwnerEmail, "not the password"), http.StatusUnauthorized, "wrong_sign_in")
			a.wait(time.Minute)
		}
		r := a.signIn(seed.OwnerEmail, testkit.Password)
		if r.Header.Get("Retry-After") != "600" {
			t.Errorf("Retry-After %q, want 600", r.Header.Get("Retry-After"))
		}
		if e := refused(t, r, http.StatusTooManyRequests, "too_many_tries"); !strings.Contains(e.Message, "in 10 minutes") {
			t.Errorf("message %q, want the wait in words", e.Message)
		}
		a.wait(9*time.Minute + time.Second)
		if e := refused(t, a.signIn(seed.OwnerEmail, testkit.Password), http.StatusTooManyRequests, "too_many_tries"); !strings.Contains(e.Message, "in 1 minute.") {
			t.Errorf("message %q, want 1 minute", e.Message)
		}
		a.wait(59 * time.Second)
		sessionCookie(t, a.signIn(seed.OwnerEmail, testkit.Password))
	})
	t.Run("one address", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		for i := range 20 {
			refused(t, a.signIn(fmt.Sprintf("person%d@northside.example", i), "not the password"), http.StatusUnauthorized, "wrong_sign_in")
		}
		refused(t, a.signIn(seed.OwnerEmail, testkit.Password), http.StatusTooManyRequests, "too_many_tries")
		elsewhere := call{method: "POST", path: "/api/session", address: "192.0.2.2", body: fmt.Sprintf(`{"email":%q,"password":%q}`, seed.OwnerEmail, testkit.Password)}
		sessionCookie(t, a.do(elsewhere))
	})
	t.Run("a right password starts the count again", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		for range 3 {
			for range 4 {
				a.signIn(seed.OwnerEmail, "not the password")
			}
			a.cookie()
		}
	})
	t.Run("many at once", func(t *testing.T) {
		t.Parallel()
		a := newApp(t)
		var tries sync.WaitGroup
		statuses := make([]int, 12)
		for i := range statuses {
			tries.Go(func() { statuses[i] = a.signIn(seed.OwnerEmail, "not the password").StatusCode })
		}
		tries.Wait()
		checked := 0
		for _, status := range statuses {
			if status == http.StatusUnauthorized {
				checked++
			}
		}
		if checked != 5 {
			t.Errorf("%d passwords were checked, want 5: %v", checked, statuses)
		}
	})
}

func TestSessionLastsFromItsLastUse(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	a.wait(89 * 24 * time.Hour)
	r := a.do(call{method: "GET", path: "/api/me", cookie: cookie})
	if renewed := sessionCookie(t, r); renewed.Value != cookie || renewed.MaxAge != 90*24*60*60 {
		t.Errorf("renewed cookie %+v", renewed)
	}
	if r := a.do(call{method: "GET", path: "/api/me", cookie: cookie}); len(r.Cookies()) != 0 {
		t.Error("the cookie is sent again on every request")
	}
	a.wait(89 * 24 * time.Hour)
	if got := a.me(cookie); got != http.StatusOK {
		t.Errorf("status %d 89 days after the last use", got)
	}
	a.wait(90 * 24 * time.Hour)
	refused(t, a.do(call{method: "GET", path: "/api/me", cookie: cookie}), http.StatusUnauthorized, "not_signed_in")
}

// Someone else signed in on the same device, and a tab of the person before is still open.
func TestNothingForAnotherPerson(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	var me model.Me
	a.send(cookie, "GET", "/api/me", nil, &me)
	for person, want := range map[string]int{"": http.StatusOK, me.ID: http.StatusOK, testkit.NewID(): http.StatusUnauthorized} {
		if got := a.do(call{method: "GET", path: "/api/bootstrap", cookie: cookie, header: map[string]string{"X-Person": person}}).StatusCode; got != want {
			t.Errorf("asking for %q is %d, want %d", person, got, want)
		}
	}
	site := testkit.NewID()
	other := map[string]string{"X-Person": testkit.NewID()}
	refused(t, a.do(call{method: "PUT", path: "/api/sites/" + site, body: `{"name":"Mill Road"}`, cookie: cookie, header: other}), http.StatusUnauthorized, "not_signed_in")
	var stored int
	if err := a.db.Read.QueryRow(`SELECT count(*) FROM sites WHERE id = ?`, site).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("%d sites stored for another person, %v", stored, err)
	}
}

func TestOrigin(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	for name, value := range map[string]string{"missing": "", "foreign": "https://elsewhere.example", "null": "null", "same host, other port": "http://127.0.0.1:9999"} {
		t.Run(name, func(t *testing.T) {
			header := map[string]string{"Origin": value}
			for _, c := range []call{
				{method: "POST", path: "/api/session", body: `{}`, header: header},
				{method: "DELETE", path: "/api/session", cookie: cookie, header: header},
				{method: "PUT", path: "/api/not-there", header: header},
			} {
				refused(t, a.do(c), http.StatusForbidden, "wrong_origin")
			}
		})
	}
	if a.me(cookie) != http.StatusOK {
		t.Error("a request from elsewhere signed the person out")
	}
	if r := a.do(call{method: "GET", path: "/api/me", cookie: cookie, header: map[string]string{"Origin": ""}}); r.StatusCode != http.StatusOK {
		t.Errorf("reading without an Origin is %d", r.StatusCode)
	}
}

func TestBadBodies(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	for name, c := range map[string]struct {
		body   string
		status int
		code   string
	}{
		"unknown field":   {`{"email":"a@b.example","password":"x","isOwner":true}`, http.StatusBadRequest, "bad_request"},
		"not JSON":        {`email=a`, http.StatusBadRequest, "bad_request"},
		"empty":           {``, http.StatusBadRequest, "bad_request"},
		"two values":      {`{"email":"a@b.example","password":"x"}{}`, http.StatusBadRequest, "bad_request"},
		"too large":       {`{"email":"` + strings.Repeat("a", 1<<20) + `"}`, http.StatusRequestEntityTooLarge, "too_large"},
		"too large after": {`{"email":"a@b.example","password":"x"}` + strings.Repeat(" ", 1<<20), http.StatusRequestEntityTooLarge, "too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, a.do(call{method: "POST", path: "/api/session", body: c.body}), c.status, c.code)
		})
	}
}

func TestBootstrap(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	testkit.Elsewhere(t, a.db)
	cookie := a.cookie()
	r := a.do(call{method: "GET", path: "/api/bootstrap?company=other", cookie: cookie})
	text, tag := body(t, r), r.Header.Get("ETag")
	if strings.Contains(text, "lsewhere") || strings.Contains(text, `"other`) {
		t.Error("another company's data is in the answer")
	}
	var out model.Bootstrap
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if out.Company.Name != "Northside" || len(out.Sites) != 3 || len(out.Checklists) != 3 || len(out.People) != 4 {
		t.Errorf("company %q with %d sites, %d checklists and %d people", out.Company.Name, len(out.Sites), len(out.Checklists), len(out.People))
	}

	if p := out.Priorities; len(p) != 3 || p[0].Name != "High" || p[0].DueInDays != 1 || p[1].Standard != model.PriorityMedium || !p[1].IsDefault || p[2].Name != "Low" || p[2].IsDefault {
		t.Errorf("priorities %+v", p)
	}

	same := call{method: "GET", path: "/api/bootstrap", cookie: cookie, header: map[string]string{"If-None-Match": tag}}
	if r := a.do(same); tag == "" || r.StatusCode != http.StatusNotModified || body(t, r) != "" {
		t.Errorf("tag %q gives %d, want 304 and no body", tag, r.StatusCode)
	}
	if _, err := a.db.Write.ExecContext(t.Context(), `UPDATE sites SET name = 'Mill Lane' WHERE code = 'MR'`); err != nil {
		t.Fatal(err)
	}
	if r := a.do(same); r.StatusCode != http.StatusOK || r.Header.Get("ETag") == tag {
		t.Errorf("status %d with the same tag after a change", r.StatusCode)
	}
}

func TestLogHoldsNoSecrets(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	const typed = "typed-in-the-wrong-box"
	a.signIn(seed.OwnerEmail, typed)
	a.signIn(typed+"@northside.example", "x")
	cookie := a.cookie()
	r := a.do(call{method: "GET", path: "/api/bootstrap?token=" + typed, cookie: cookie})
	a.do(call{method: "DELETE", path: "/api/session", cookie: cookie})
	log := a.log.String()
	for name, secret := range map[string]string{"password": testkit.Password, "wrong password": typed, "cookie": cookie, "email": seed.OwnerEmail, "secret": "a secret for tests"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds the %s", name)
		}
	}
	id := r.Header.Get("X-Request-Id")
	if id == "" || strings.Count(log, "id="+id) != 1 || !strings.Contains(log, "path=/api/bootstrap status=200") {
		t.Errorf("request %q is not in the log once:\n%s", id, log)
	}
}

func TestUnexpectedErrorsStayInTheLog(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	if _, err := a.db.Write.ExecContext(t.Context(), `ALTER TABLE sites RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	e := refused(t, a.do(call{method: "GET", path: "/api/bootstrap", cookie: cookie}), http.StatusInternalServerError, "unexpected")
	if strings.Contains(e.Message, "sites") || !strings.Contains(a.log.String(), "no such table: sites") {
		t.Errorf("message %q, log %s", e.Message, a.log.String())
	}
}

func TestHeaders(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	for _, path := range []string{"/", "/api/health", "/api/not-there", "/assets/app-1a2b3c4d.js"} {
		h := a.do(call{method: "GET", path: path}).Header
		policy := h.Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'self'") || !strings.Contains(policy, "frame-ancestors 'self'") || regexp.MustCompile(`https?:|unsafe|\*`).MatchString(policy) {
			t.Errorf("%s: policy %q", path, policy)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" || h.Get("X-Request-Id") == "" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
	refused(t, a.do(call{method: "GET", path: "/api/not-there"}), http.StatusNotFound, "not_found")
}

func TestClient(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	for path, want := range map[string]struct{ body, cache, kind string }{
		"/":                       {"<title>Audit</title>", "no-store", "text/html; charset=utf-8"},
		"/sites":                  {"<title>Audit</title>", "no-store", "text/html; charset=utf-8"},
		"/fixers":                 {"<title>Audit</title>", "no-store", "text/html; charset=utf-8"},
		"/fix":                    {"<title>Fix action</title>", "no-store", "text/html; charset=utf-8"},
		"/approve":                {"<title>Approve audit</title>", "no-store", "text/html; charset=utf-8"},
		"/approve/x":              {"<title>Approve audit</title>", "no-store", "text/html; charset=utf-8"},
		"/approvers":              {"<title>Audit</title>", "no-store", "text/html; charset=utf-8"},
		"/fix/x":                  {"<title>Fix action</title>", "no-store", "text/html; charset=utf-8"},
		"/assets/app-1a2b3c4d.js": {"console.log", "public, max-age=31536000, immutable", "text/javascript; charset=utf-8"},
		"/sw.js":                  {"fetch", "no-cache", "text/javascript; charset=utf-8"},
		"/manifest.webmanifest":   {"Audits", "no-cache", "application/manifest+json"},
	} {
		r := a.do(call{method: "GET", path: path})
		own, _, _ := strings.Cut(path[1:], "/")
		if policy := r.Header.Get("Referrer-Policy"); (policy == "no-referrer") != (own == "fix" || own == "approve") || policy != "no-referrer" && policy != "same-origin" {
			t.Errorf("%s tells other pages where the person was: %s", path, policy)
		}
		if text := body(t, r); r.StatusCode != http.StatusOK || !strings.Contains(text, want.body) || r.Header.Get("Cache-Control") != want.cache || r.Header.Get("Content-Type") != want.kind {
			t.Errorf("%s: %d %v %q", path, r.StatusCode, r.Header, text)
		}
	}
	// A file that is not there is not the page: a browser would keep it as if it were the file.
	for _, path := range []string{"/assets/app-00000000.js", "/assets/gone.css", "/icon.svg"} {
		if r := a.do(call{method: "GET", path: path}); r.StatusCode != http.StatusNotFound || strings.Contains(body(t, r), "<title>") {
			t.Errorf("%s is %d", path, r.StatusCode)
		}
	}
	for _, path := range []string{"/api", "/api/", "/api/not-there", "/api/audits/x/other.pdf"} {
		if r := a.do(call{method: "GET", path: path}); r.StatusCode == http.StatusOK || strings.Contains(body(t, r), "<title>") {
			t.Errorf("%s is %d", path, r.StatusCode)
		}
	}
	zipped := a.do(call{method: "GET", path: "/", header: map[string]string{"Accept-Encoding": "gzip"}})
	if zipped.Header.Get("Content-Encoding") != "gzip" || !strings.HasPrefix(body(t, zipped), "\x1f\x8b") {
		t.Error("the page is not compressed for a browser that takes gzip")
	}
}

func TestAnswersAreCompressed(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	photo := testkit.JPEG(t, 1200, 900)
	id := testkit.NewID()
	a.send(cookie, "PUT", "/api/files/"+id, fileOf(mine, model.FileKindPhoto, "photo.jpg", photo), &model.FileDetails{})
	a.do(content(cookie, id, photo))
	// Every row is wrong, so the file that comes back is a long one.
	rows := "Name;Address\n" + strings.Repeat(";1 Quay Lane\n", 100)

	get := func(path string) call { return call{method: "GET", path: path, cookie: cookie} }
	wrong := call{method: "POST", path: "/api/setup/sites/import/wrong", cookie: cookie, body: rows, header: map[string]string{"X-Content-Sha256": hash([]byte(rows))}}
	ask := func(c call, accepts string) *http.Response {
		c.header = maps.Clone(c.header)
		if c.header == nil {
			c.header = map[string]string{}
		}
		c.header["Accept-Encoding"] = accepts
		return a.do(c)
	}
	for name, c := range map[string]struct {
		call call
		zips bool
		vary string
	}{
		"start-up data": {get("/api/bootstrap"), true, "Cookie, Accept-Encoding"},
		"CSV":           {wrong, true, "Accept-Encoding"},
		"small answer":  {get("/api/me"), false, "Accept-Encoding"},
		"small refusal": {get("/api/nothing"), false, "Accept-Encoding"},
		"Excel":         {get("/api/setup/sites/template?type=xlsx"), false, ""},
		"photo":         {get("/api/files/" + id + "/full"), false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			plain, asked := ask(c.call, ""), ask(c.call, "gzip, deflate, br")
			want, got := body(t, plain), body(t, asked)
			if plain.Header.Get("Content-Encoding") != "" || plain.StatusCode != asked.StatusCode {
				t.Errorf("status %d and %d, plain %v", plain.StatusCode, asked.StatusCode, plain.Header)
			}
			if vary := strings.Join(asked.Header.Values("Vary"), ", "); vary != c.vary || strings.Join(plain.Header.Values("Vary"), ", ") != vary {
				t.Errorf("Vary is %q, want %q", vary, c.vary)
			}
			if !c.zips {
				if asked.Header.Get("Content-Encoding") != "" || got != want {
					t.Errorf("%d bytes instead of %d, %v", len(got), len(want), asked.Header)
				}
				return
			}
			unpacked, err := gzip.NewReader(strings.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			text, err := io.ReadAll(unpacked)
			if err != nil || string(text) != want {
				t.Errorf("%d bytes instead of %d, %v", len(text), len(want), err)
			}
			if h := asked.Header; h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") != "" || len(got) >= len(want) {
				t.Errorf("%d of %d bytes, %v", len(got), len(want), h)
			}
		})
	}

	// The tag of the compressed answer is good for both.
	tag := ask(get("/api/bootstrap"), "gzip").Header.Get("ETag")
	for _, accepts := range []string{"", "gzip"} {
		r := a.do(call{method: "GET", path: "/api/bootstrap", cookie: cookie, header: map[string]string{"If-None-Match": tag, "Accept-Encoding": accepts}})
		if vary := strings.Join(r.Header.Values("Vary"), ", "); !strings.HasPrefix(tag, `W/"`) || r.StatusCode != http.StatusNotModified || body(t, r) != "" || vary != "Cookie, Accept-Encoding" {
			t.Errorf("tag %q gives %d with Vary %q", tag, r.StatusCode, vary)
		}
	}
}

func TestProxyIsNoticed(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	seen := func() bool {
		var proxy model.Proxy
		a.send(cookie, "GET", "/api/connections/proxy", nil, &proxy)
		return proxy.Seen
	}
	const line = "Requests come through another server"
	if seen() || strings.Contains(a.log.String(), line) {
		t.Fatal("a proxy was seen that is not there")
	}
	for _, name := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
		a.do(call{method: "GET", path: "/api/health", header: map[string]string{name: "198.51.100.7"}})
	}
	if !seen() || strings.Count(a.log.String(), line) != 1 || strings.Contains(a.log.String(), "198.51.100.7") {
		t.Errorf("seen %t, log %s", seen(), a.log.String())
	}

	// Naming another address each time does not give more tries.
	for i := range 20 {
		try := fmt.Sprintf(`{"email":"nobody%d@northside.example","password":"wrong"}`, i)
		from := map[string]string{"X-Forwarded-For": fmt.Sprintf("198.51.100.%d", i)}
		refused(t, a.do(call{method: "POST", path: "/api/session", body: try, header: from}), http.StatusUnauthorized, "wrong_sign_in")
	}
	refused(t, a.signIn(seed.OwnerEmail, testkit.Password), http.StatusTooManyRequests, "too_many_tries")
}
