package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/httpapi"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (a *app) exec(query string, args ...any) {
	a.t.Helper()
	if _, err := a.db.Write.ExecContext(a.t.Context(), query, args...); err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) text(query string, args ...any) (out string) {
	a.t.Helper()
	if err := a.db.Read.QueryRowContext(a.t.Context(), query, args...).Scan(&out); err != nil {
		a.t.Fatal(err)
	}
	return out
}

// department makes one of these sites.
func (a *app) department(name string, sites ...string) string {
	a.t.Helper()
	id := testkit.NewID()
	a.send(a.cookie(), "PUT", "/api/setup/departments/"+id, model.DepartmentDetails{Name: name, ExtraTimeBy: model.ExtraTimeByAdmin}, &model.SetUp{})
	for _, site := range sites {
		a.exec(`UPDATE sites SET department_id = ? WHERE id = ?`, id, site)
	}
	return id
}

// where is what somebody has access to. All of it is empty for everything.
type where struct{ department, site, checklist string }

// person adds somebody with a role of a type, "" for none, and returns the id and a session. A department is in the
// role, and the rest is picked for the person.
func (a *app) person(name string, role model.RoleType, w where) (id, cookie string) {
	a.t.Helper()
	id = testkit.NewID()
	email := strings.ToLower(strings.ReplaceAll(name, " ", ".")) + "@northside.example"
	if err := a.db.Tx(a.t.Context(), func(tx *sql.Tx) error {
		company := a.text(`SELECT company_id FROM users WHERE is_owner = 1 AND company_id <> 'other'`)
		return auth.AddUser(a.t.Context(), tx, company, model.Me{ID: id, Email: email, FirstName: name, TimeZone: "Europe/London"}, a.text(`SELECT password_hash FROM users WHERE is_owner = 1 AND company_id <> 'other'`), a.clock())
	}); err != nil {
		a.t.Fatal(err)
	}
	a.exec(`UPDATE users SET role_id = (SELECT r.id FROM roles r WHERE r.company_id = users.company_id AND r.type = ? ORDER BY r.id LIMIT 1) WHERE id = ?`, role, id)
	if w.department != "" {
		roleID, rule, at := testkit.NewID(), testkit.NewID(), db.Time(a.clock())
		a.exec(`INSERT INTO roles (id, company_id, name, name_key, type, created_at, updated_at) SELECT ?, company_id, ?, ?, ?, ?, ? FROM users WHERE id = ?`, roleID, "Role of "+name, "role of "+name, role, at, at, id)
		a.exec(`INSERT INTO access_rules (id, company_id, name, name_key, kind, created_at, updated_at) SELECT ?, company_id, ?, ?, 'places', ?, ? FROM users WHERE id = ?`, rule, "Rule of "+name, "rule of "+name, at, at, id)
		a.exec(`INSERT INTO access_rule_places (rule_id, department_id) VALUES (?, ?)`, rule, w.department)
		a.exec(`INSERT INTO role_access_rules (role_id, rule_id) SELECT ?, rule_id FROM role_access_rules WHERE role_id = (SELECT role_id FROM users WHERE id = ?) UNION VALUES (?, ?)`, roleID, id, roleID, rule)
		a.exec(`UPDATE users SET role_id = ? WHERE id = ?`, roleID, id)
	}
	if w.site != "" {
		a.exec(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, id, w.site)
	}
	if w.checklist != "" {
		a.exec(`INSERT INTO user_places (user_id, checklist_id) VALUES (?, ?)`, id, w.checklist)
	}
	return id, sessionCookie(a.t, a.signIn(email, testkit.Password)).Value
}

// askers is who asks in the test of every address, in the order of the letters there.
var askers = []string{"nobody", "somebody without a role", "an auditor", "an auditor of one site", "an admin", "an admin of one department", "somebody disabled", "the owner of another company", "the owner"}

// answers is what a status is in that test: + done, - sign in first, F not allowed, O only the owner, N not there, C moved on,
// I not complete, L no link.
var answers = map[int]byte{200: '+', 202: '+', 204: '+', 304: '+', 401: '-', 403: 'F', 404: 'N', 409: 'C', 400: 'I', 422: 'I'}

// Every address there is, asked for by everybody. The things asked for are the owner's, at a site that the auditor of
// one site and the admin of one department have no access to.
func TestEveryAddress(t *testing.T) {
	t.Parallel()
	t.Run("first half", func(t *testing.T) { everyAddress(t, true) })
	t.Run("second half", func(t *testing.T) { everyAddress(t, false) })
}

// Each half has an app of its own, so that both go on side by side.
func everyAddress(t *testing.T, firstHalf bool) {
	t.Parallel()
	a := newAppWith(t, func(context.Context, string) ([]byte, bool, error) { return []byte("%PDF-1.7"), true, nil })
	owner := a.cookie()
	doneActions, donePhotos := a.withActions(owner)
	done := a.text(`SELECT audit_id FROM actions WHERE id = ?`, doneActions[0])
	open, thrown := a.started(owner), a.started(owner)
	a.approver("Rosa Reyes")
	_, waitingPhotos := a.withActions(owner)
	waiting := a.text(`SELECT id FROM audits WHERE status = 'waiting'`)
	a.exec(`UPDATE approval_rules SET archived_at = 'x'`)
	site, asked := open.details.SiteID, open.content.Sections[0].Groups[0].Questions[0]
	checklist := a.checklistOf(open.details.ChecklistVersionID)
	schedule, plan := a.planned(owner, nil)
	plan.Rev, plan.From = 2, "2027-02-01"
	occurrence := a.text(`SELECT id FROM occurrences WHERE day = '2027-01-12'`)
	mark := a.savedLogo(owner)
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	harbour := a.department("Harbour", site)
	bakery := a.department("Bakery", mill)
	list, _ := a.newChecklist(owner, "Every address")
	priya := a.text(`SELECT id FROM users WHERE first_name = 'Priya'`)
	data := testkit.JPEG(t, 40, 30)
	photo := testkit.NewID()
	details := fileOf(open, model.FileKindPhoto, "photo.jpg", data)
	details.QuestionID, details.Width, details.Height, details.Marks = asked.ID, 40, 30, []model.Mark{}
	a.send(owner, "PUT", "/api/files/"+photo, details, &model.FileDetails{})
	role, rule := a.text(`SELECT id FROM roles WHERE name = 'Auditor' AND company_id <> 'other'`), testkit.NewID()
	a.exec(`INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at) SELECT ?, id, 'Reads', 'reads', 'parts', '["results"]', '', '' FROM companies`, rule)
	approval, approves := testkit.NewID(), model.SaveApprovalRule{Rev: 1, ApprovalRule: model.ApprovalRule{Kind: model.ApprovalKindActions, ApproverID: a.text(`SELECT id FROM users WHERE is_owner = 1`)}}
	a.send(owner, "PUT", "/api/setup/approvals/"+approval, approves, &model.ApprovalRow{})
	person := model.SavePerson{PersonDetails: model.PersonDetails{FirstName: "New", Email: "new.NUMBER@northside.example", RoleID: role, TimeZone: "Europe/London", Parts: []model.Part{model.PartApp}}, Rev: 1, Welcome: true}
	fixer, priority, tags, department := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	field, code := testkit.NewID(), testkit.NewID()
	made := testkit.NewID()[:35] // an id without its last digit
	zipped := testkit.NewID()
	a.send(owner, "PUT", "/api/downloads/"+zipped, model.DownloadRequest{Kind: model.DownloadKindPDFs, IDs: []string{done}}, &model.Download{})
	a.queue.RunDue(t.Context())

	var cookies []string
	var news model.SaveMessage
	announced := testkit.NewID()
	{
		_, noRole := a.person("No Role", "", where{})
		reader, auditor := a.person("Auditor", model.RoleTypeAuditor, where{})
		_, oneSite := a.person("One Site", model.RoleTypeAuditor, where{site: mill})
		_, admin := a.person("Admin", model.RoleTypeAdmin, where{})
		_, oneDepartment := a.person("One Department", model.RoleTypeAdmin, where{department: bakery})
		gone, disabled := a.person("Gone", model.RoleTypeAdmin, where{})
		a.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(a.now), gone)
		stranger, other := a.person("Stranger", "", where{})
		testkit.Elsewhere(t, a.db)
		a.exec(`UPDATE users SET company_id = 'other', role_id = NULL, is_owner = 1 WHERE id = ?`, stranger)
		a.exec(`UPDATE storages SET active = 0 WHERE company_id = 'other'`)
		news = model.SaveMessage{Rev: 1, MessageDetails: model.MessageDetails{
			Place: model.MessageForAll, SendTo: model.MessageToPeople, Chosen: []string{reader, priya, a.text(`SELECT id FROM users WHERE is_owner = 1 AND company_id <> 'other'`)}, Title: "Fridge doors", Text: "Keep them shut.",
			Frequency: model.MessageOnce, StartOn: "2027-01-11", EndOn: "2027-01-12", StartTime: "00:00", MustConfirm: true,
		}}
		a.send(owner, "PUT", "/api/messages/"+announced+"/published", news, &model.MessageDetail{})
		cookies = []string{"", noRole, auditor, oneSite, admin, oneDepartment, disabled, other, owner}
	}

	sites := []byte("Name,Code\nQuay Side NUMBER,QSNUMBER\n")
	rounds := []byte("Title;Checklist;Site;People;How often;Start date;Finish by\nRound;Food safety;MR;tom@northside.example;daily;2090-01-31;15:00\n")
	questions := []byte("Section;Question\nDoors;Is the door shut?\n")
	answer := model.AnswerChange{Value: asked.Answers[0].ID, Rev: 1}
	action := model.ActionDetails{AuditID: open.id, QuestionID: asked.ID, Text: "Mend it", FixerEmail: outside, Priority: model.PriorityHigh, DueDate: "2027-01-12", Rev: 1}
	step := model.ActionChange{Rev: 1, Step: model.ActionStepComment, Text: "Seen", At: db.Time(a.now), Photos: []string{}}
	send := model.SaveSend{Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "tom@northside.example"}}, Subject: "The report", Message: "Hello"}
	bucket := model.SaveStorage{Provider: model.StorageProviderMinIO, Name: "Photos", KeyID: "test", Secret: "test-secret", StoragePlace: model.StoragePlace{Endpoint: "http://127.0.0.1:1", Region: "test", Bucket: "test", PathStyle: true}}
	table := []struct {
		pattern, want string
		path          string // what stands for the names in the pattern, and what comes behind it: "id/id?query"
		body          any    // sent as JSON, and bytes as a file. NUMBER in it, and in path, is different for everybody
	}{
		{pattern: "GET /api/health", want: "+++++++++"},
		{pattern: "POST /api/session", want: "---------", body: model.SignIn{Email: "NUMBER@northside.example", Password: "wrong"}},
		{pattern: "GET /api/me", want: "-+++++-++"},
		{pattern: "PUT /api/me", want: "-+++++-++", body: model.Settings{FirstName: "Same", TimeZone: "Europe/London", PhotoQuality: model.PhotoQualitySmall}},
		{pattern: "PUT /api/me/password", want: "-IIIII-II", body: model.ChangePassword{Old: "wrong", Password: "seven grey boats at dawn"}},
		{pattern: "GET /api/password", want: "+++++++++"},
		{pattern: "POST /api/password/ask", want: "+++++++++", body: model.AskPassword{Email: "NUMBER@northside.example"}},
		{pattern: "POST /api/password/link", want: "LLLLLLLLL", body: model.PasswordToken{Token: "no such link"}},
		{pattern: "PUT /api/password", want: "LLLLLLLLL", body: model.NewPassword{Token: "no such link", Password: "seven grey boats at dawn"}},
		{pattern: "GET /api/people", want: "-FFF++-++"},
		{pattern: "GET /api/people/set-up", want: "-FFF++-++"},
		{pattern: "PUT /api/people/{id}", want: "-FFF+I-I+", path: made + "NUMBER", body: person},
		{pattern: "GET /api/people/{id}/open", want: "-FFF+F-N+", path: priya},
		{pattern: "PUT /api/people/{id}/disabled", want: "-FFF+F-N+", path: priya, body: model.DisablePerson{Rev: 1}},
		{pattern: "PUT /api/people/{id}/link/{mailId}", want: "-FFF+F-N+", path: priya + "/" + made + "NUMBER"},
		{pattern: "PUT /api/roles/{id}", want: "-FFFIF-NI", path: role, body: model.SaveRole{Rev: 2}},
		{pattern: "PUT /api/roles/{id}/archived", want: "-FFF++-N+", path: role, body: model.ArchiveRev{Rev: 1}},
		{pattern: "PUT /api/access-rules/{id}", want: "-FFFII-NI", path: rule, body: model.SaveRule{Rev: 2}},
		{pattern: "PUT /api/access-rules/{id}/archived", want: "-FFF++-N+", path: rule, body: model.ArchiveRev{Rev: 1}},
		{pattern: "PUT /api/owner", want: "-OOOOO-II", body: model.HandOver{PersonID: priya, Password: "wrong"}},
		{pattern: "GET /api/bootstrap", want: "-+++++-++"},
		{pattern: "PUT /api/sites/{id}", want: "-N+N+N-N+", path: site, body: model.NewSite{Name: "Theirs", Code: "TH", Address: "1 Quay"}},
		{pattern: "PUT /api/sites/{id}", want: "-F+F+F-++", path: made + "NUMBER", body: model.NewSite{Name: "Quay NUMBER", Code: "QNUMBER", Address: "1 Quay"}},
		{pattern: "GET /api/audits", want: "-+++++-++"},
		{pattern: "GET /api/audits/ids", want: "-+++++-++"},
		{pattern: "GET /api/audits/choices", want: "-+++++-++"},
		{pattern: "POST /api/audits/emails", want: "-+++++-++", body: model.ReportIDs{IDs: []string{done}}},
		{pattern: "PUT /api/audits/emails", want: "-+++++-++", body: model.EmailAgain{Emails: []model.ReportEmail{{AuditID: done, SendID: made + "NUMBER"}}}},
		{pattern: "GET /api/audits/export", want: "-+++++-++", path: "?what=answers&type=csv"},
		{pattern: "GET /api/audits/export/size", want: "-+++++-++"},
		{pattern: "GET /api/results/choices", want: "-F++++-++"},
		{pattern: "GET /api/results/trends", want: "-F++++-++"},
		{pattern: "GET /api/results/trends/export", want: "-F++++-++"},
		{pattern: "GET /api/results/questions/{checklistId}/{questionId}", want: "-F+N+N-N+", path: checklist + "/" + asked.ID},
		{pattern: "GET /api/results/sites", want: "-F++++-++"},
		{pattern: "GET /api/results/repeats", want: "-F++++-++"},
		{pattern: "GET /api/results/overview/export", want: "-F++++-++"},
		{pattern: "GET /api/results/insights", want: "-F++++-++"},
		{pattern: "GET /api/schedule/next", want: "-+++++-++"},
		{pattern: "GET /api/photos", want: "-F++++-++"},
		{pattern: "GET /api/photos/ids", want: "-F++++-++"},
		{pattern: "GET /api/photos/choices", want: "-F++++-++"},
		{pattern: "GET /api/photos/{id}/file", want: "-F+N+N-N+", path: donePhotos[0]},
		{pattern: "GET /api/downloads", want: "-+++++-++"},
		{pattern: "PUT /api/downloads/{id}", want: "-+++++-++", path: made + "NUMBER", body: model.DownloadRequest{Kind: model.DownloadKindPDFs, IDs: []string{done}}},
		{pattern: "PUT /api/downloads/{id}", want: "-F++++-++", path: made + "NUMBER", body: model.DownloadRequest{Kind: model.DownloadKindPhotos, IDs: donePhotos}},
		{pattern: "GET /api/downloads/{id}/file", want: "-NNNNN-N+", path: zipped},
		{pattern: "DELETE /api/downloads/{id}", want: "-+++++-++", path: zipped},
		{pattern: "GET /api/audits/{id}", want: "-N+N+N-N+", path: done},
		{pattern: "PUT /api/audits/{id}", want: "-NNNNN-N+", path: open.id, body: open.details},
		{pattern: "PUT /api/audits/{id}/answers/{questionId}", want: "-NNNNN-N+", path: open.id + "/" + asked.ID, body: answer},
		{pattern: "GET /api/audits/{id}/report.pdf", want: "-N+N+N-N+", path: done},
		{pattern: "GET /api/audits/{id}/approval", want: "-N+N+N-N+", path: waiting},
		{pattern: "PUT /api/audits/{id}/approvals/{round}", want: "-NFN+N-NF", path: waiting + "/1", body: model.Decide{Decision: model.DecisionSentBack, Comment: "Look again."}},
		{pattern: "GET /api/audits/{id}/sent-back", want: "-NNNNN-N+", path: waiting},
		{pattern: "GET /api/audits/{id}/versions/{round}", want: "-NNN+N-NN", path: waiting + "/1"},
		{pattern: "GET /api/audits/{id}/versions/{round}/files/{fileId}/{copy}", want: "-NNN+N-NN", path: waiting + "/1/" + waitingPhotos[0] + "/thumb"},
		{pattern: "POST /api/approve", want: "LLLLLLLLL", body: model.FixLink{Token: "no such link"}},
		{pattern: "GET /api/approve/{id}", want: "LLLLLLLLL", path: waiting},
		{pattern: "PUT /api/approve/{id}/approvals/{round}", want: "LLLLLLLLL", path: waiting + "/1", body: model.Decide{Decision: model.DecisionApproved}},
		{pattern: "GET /api/approve/{id}/files/{fileId}/{copy}", want: "LLLLLLLLL", path: waiting + "/" + waitingPhotos[0] + "/thumb"},
		{pattern: "GET /api/approve/{id}/logos/{logoId}", want: "LLLLLLLLL", path: waiting + "/" + mark},
		{pattern: "GET /api/audits/{id}/sends", want: "-N+N+N-N+", path: done},
		{pattern: "PUT /api/audits/{id}/sends/{sendId}", want: "-N+N+N-N+", path: done + "/" + made + "NUMBER", body: send},
		{pattern: "PUT /api/checklists/{id}/delivery", want: "-FFF+F-N+", path: checklist, body: model.Delivery{ChecklistID: checklist, Subject: "Report", Message: "Hello", To: []string{}, Cc: []string{}, Bcc: []string{}}},
		{pattern: "PUT /api/checklists/{id}/design", want: "-FFF++-N+", path: checklist, body: model.ReportDesign{PhotoSize: model.PhotoSizeSmall}},
		{pattern: "PUT /api/audits/{id}/rebuilt", want: "-FFF+N-N+", path: done},
		{pattern: "GET /api/audits/{id}/details", want: "-FFF+N-N+", path: done},
		{pattern: "PUT /api/audits/{id}/details", want: "-FFF+N-N+", path: done, body: model.EditAudit{AuditorID: priya, Date: "2027-01-10"}},
		{pattern: "PUT /api/audits/archived", want: "-F++++-++", body: model.ArchiveAudits{IDs: []string{testkit.NewID()}, Archived: true}},
		{pattern: "GET /api/audits/{id}/deletion", want: "-OOOOO-NC", path: done},
		{pattern: "PUT /api/audits/{id}/deletion", want: "-OOOOO-NC", path: done, body: model.DeleteAudit{ChecklistName: "Food safety"}},
		{pattern: "GET /api/setup", want: "-FFF++-++"},
		{pattern: "GET /api/setup/start", want: "-FFF++-++"},
		{pattern: "PUT /api/setup/start", want: "-FFF++-++", body: model.PutAway{Away: true}},
		{pattern: "PUT /api/setup/departments/{id}", want: "-FFF+F-N+", path: department, body: model.DepartmentDetails{Name: "Night shift", ExtraTimeBy: model.ExtraTimeByAdmin}},
		{pattern: "PUT /api/setup/departments/{id}/archived", want: "-FFF+F-N+", path: department, body: model.Archive{Archived: true}},
		{pattern: "PUT /api/setup/fixers/{id}", want: "-FFF+I-N+", path: fixer, body: model.FixerDetails{Name: "Night crew", Email: "night@outside.example", Cc: []string{}}},
		{pattern: "PUT /api/setup/fixers/{id}/archived", want: "-FFF+I-N+", path: fixer, body: model.Archive{Archived: true}},
		{pattern: "PUT /api/setup/tags/{id}", want: "-FFF+F-N+", path: tags, body: model.TagCategoryDetails{Name: "Region", ShownOn: model.TagUseSites, Active: true, Tags: []model.Tag{}}},
		{pattern: "PUT /api/setup/priorities/{id}", want: "-FFF+F-N+", path: priority, body: model.PriorityDetails{Name: "Some day", DueInDays: 90, Colour: model.PriorityColourGrey}},
		{pattern: "PUT /api/setup/priorities/{id}/archived", want: "-FFF+F-N+", path: priority, body: model.Archive{Archived: true}},
		{pattern: "PUT /api/setup/fields/{id}", want: "-FFF+F-N+", path: field, body: model.ExtraFieldDetails{Name: "contract", Label: "Contract number", Type: model.FieldTypeText}},
		{pattern: "PUT /api/setup/fields/{id}/archived", want: "-FFF+F-N+", path: field, body: model.Archive{Archived: true}},
		{pattern: "PUT /api/setup/report-tags/{id}", want: "-FFF+F-N+", path: code, body: model.ReportTagDetails{Code: "TEMP", Description: "Temperature"}},
		{pattern: "PUT /api/setup/report-tags/{id}/archived", want: "-FFF+F-N+", path: code, body: model.Archive{Archived: true}},
		{pattern: "PUT /api/setup/weekly", want: "-FFF+F-++", body: model.WeeklySwitch{On: true}},
		{pattern: "GET /api/setup/approvals", want: "-FFF+F-++"},
		{pattern: "PUT /api/setup/approvals/{id}", want: "-FFF+F-N+", path: approval, body: approves},
		{pattern: "PUT /api/setup/approvals/{id}/archived", want: "-FFF+F-N+", path: approval, body: model.ArchiveRev{Rev: 1}},
		{pattern: "POST /api/setup/approvals/{id}/check", want: "-FFF+F-++", path: approval, body: approves.ApprovalRule},
		{pattern: "PUT /api/setup/branding", want: "-FFF+F-++", body: model.Branding{Name: "Northside", BrandColour: "#1F3A5F"}},
		{pattern: "PUT /api/setup/logos/{id}", want: "-FFF++-++", path: made + "NUMBER", body: logo(t, 60, 20)},
		{pattern: "GET /api/setup/sites", want: "-FFF++-++"},
		{pattern: "PUT /api/setup/sites/{id}", want: "-FFF+N-N+", path: site, body: model.SiteDetails{Name: "Riverside", Code: "RIV", Address: "1 River Lane", DepartmentID: harbour, TimeZone: "Europe/London", To: []string{}, Cc: []string{}, Bcc: []string{}, TagIDs: []string{}}},
		{pattern: "PUT /api/setup/sites/{id}/archived", want: "-FFF+N-N+", path: site, body: model.Archive{}},
		{pattern: "GET /api/setup/sites/template", want: "-FFF++-++", path: "?type=csv"},
		{pattern: "POST /api/setup/sites/import/check", want: "-FFF++-++", body: sites},
		{pattern: "POST /api/setup/sites/import/wrong", want: "-FFF++-++", body: sites},
		{pattern: "POST /api/setup/sites/import", want: "-FFFCC-CC", path: "?plan=x", body: sites},
		{pattern: "GET /api/setup/checklists", want: "-FFF++-++"},
		{pattern: "GET /api/setup/starters", want: "-FFF++-++"},
		{pattern: "GET /api/setup/checklists/template", want: "-FFF++-++", path: "?type=csv"},
		{pattern: "POST /api/setup/checklists/file", want: "-FFF++-++", body: questions},
		{pattern: "GET /api/setup/checklists/{id}/file", want: "-FFF++-N+", path: list + "?type=csv"},
		{pattern: "PUT /api/setup/checklists/{id}", want: "-FFF++-++", path: made + "NUMBER", body: model.NewChecklist{Name: "Made by NUMBER"}},
		{pattern: "PUT /api/setup/checklists/{id}/name", want: "-FFF++-N+", path: list, body: model.ChecklistName{Name: "Every address"}},
		{pattern: "PUT /api/setup/checklists/{id}/archived", want: "-FFF++-N+", path: list, body: model.ArchiveChecklist{}},
		{pattern: "GET /api/setup/checklists/{id}", want: "-FFF++-N+", path: list},
		{pattern: "PUT /api/setup/checklists/{id}/draft", want: "-FFF++-N+", path: list, body: model.SaveDraft{Content: contentOf(question("q", "Door shut"))}},
		{pattern: "POST /api/setup/checklists/{id}/publish", want: "-FFF++-N+", path: list, body: model.Publish{Rev: 1}},
		{pattern: "PUT /api/setup/pictures/{id}", want: "-FFF++-++", path: made + "NUMBER", body: data},
		{pattern: "GET /api/schedule/week", want: "-+++++-++", path: "?from=2027-01-11"},
		{pattern: "GET /api/occurrences/{id}", want: "-NNN+N-N+", path: occurrence},
		{pattern: "PUT /api/occurrences/{id}/person", want: "-NNN+N-N+", path: occurrence, body: model.OccurrencePerson{PersonID: priya, Rev: 1}},
		{pattern: "PUT /api/occurrences/{id}/skipped", want: "-NNN+N-N+", path: occurrence, body: model.OccurrenceSkip{Skipped: true, Reason: "Closed", Rev: 2}},
		{pattern: "GET /api/schedules", want: "-FFF++-++"},
		{pattern: "GET /api/schedules/choices", want: "-FFF++-++"},
		{pattern: "GET /api/schedules/template", want: "-FFF++-++", path: "?type=csv"},
		{pattern: "POST /api/schedules/import/check", want: "-FFF++-++", body: rounds},
		{pattern: "POST /api/schedules/import/wrong", want: "-FFF++-++", body: rounds},
		{pattern: "POST /api/schedules/import", want: "-FFFCC-CC", path: "?plan=x", body: rounds},
		{pattern: "GET /api/schedules/{id}", want: "-FFF+N-N+", path: schedule},
		{pattern: "PUT /api/schedules/{id}", want: "-FFF+N-N+", path: schedule, body: plan},
		{pattern: "PUT /api/schedules/{id}/stopped", want: "-FFF+N-N+", path: schedule, body: model.ScheduleStop{From: "2027-02-01", Rev: 3}},
		{pattern: "POST /api/schedules/{id}/look", want: "-FFF++-++", path: schedule, body: plan},
		{pattern: "GET /api/logos/{id}", want: "-+++++-N+", path: mark},
		{pattern: "GET /api/connections/proxy", want: "-OOOOO-++"},
		{pattern: "GET /api/connections/mail", want: "-OOOOO-++"},
		{pattern: "PUT /api/connections/mail", want: "-OOOOO-++", body: model.SaveMailServer{MailServer: model.MailServer{Server: "127.0.0.1", Port: 1, Security: model.MailSecurityNone, FromName: "Audits", FromAddress: "audits@northside.example"}}},
		{pattern: "DELETE /api/connections/mail", want: "-OOOOO-++"},
		{pattern: "POST /api/connections/mail/test", want: "-OOOOO-++", body: model.TestMail{Email: "tom@northside.example"}},
		{pattern: "GET /api/connections/storage", want: "-OOOOO-++"},
		{pattern: "PUT /api/connections/storage/{id}", want: "-OOOOO-II", path: priority, body: bucket},
		{pattern: "DELETE /api/connections/storage/{id}", want: "-OOOOO-NN", path: priority},
		{pattern: "POST /api/connections/storage/{id}/test", want: "-OOOOO-II", path: priority, body: bucket},
		{pattern: "POST /api/connections/storage/{id}/use", want: "-OOOOO-NN", path: priority},
		{pattern: "POST /api/connections/storage/move", want: "-OOOOO-NN", body: model.StartMove{FromID: "no storage"}},
		{pattern: "DELETE /api/connections/storage/move", want: "-OOOOO-++"},
		{pattern: "GET /api/actions", want: "-+++++-++", path: "?tab=all"},
		{pattern: "GET /api/actions/choices", want: "-+++++-++"},
		{pattern: "GET /api/actions/open-ones", want: "-FFF++-++", path: "?tab=all"},
		{pattern: "GET /api/actions/export", want: "-+++++-++", path: "?tab=all&type=csv"},
		{pattern: "POST /api/actions/reminder", want: "-FFF++-++", body: model.ReminderAsk{Actions: doneActions}},
		{pattern: "PUT /api/actions/reminders/{id}", want: "-FFF++-++", path: made + "NUMBER", body: model.ReminderSend{Actions: doneActions}},
		{pattern: "GET /api/actions/mine", want: "-+++++-++"},
		{pattern: "GET /api/actions/{id}", want: "-NNN+N-N+", path: doneActions[0]},
		{pattern: "PUT /api/actions/{id}", want: "-NNNNN-N+", path: made + "NUMBER", body: action},
		{pattern: "PUT /api/actions/{id}/changes/{changeId}", want: "-NNN+N-NC", path: doneActions[0] + "/" + made + "NUMBER", body: step},
		{pattern: "GET /api/messages", want: "-FFF++-++"},
		{pattern: "GET /api/messages/places", want: "-FFF++-++"},
		{pattern: "GET /api/messages/places/{place}", want: "-FFF+N-N+", path: harbour},
		{pattern: "POST /api/messages/recipients", want: "-FFF+N-N+", body: model.MessageAsk{Place: harbour, SendTo: model.MessageToSites, Chosen: []string{site}}},
		{pattern: "GET /api/messages/{id}", want: "-FFF+N-N+", path: announced},
		{pattern: "PUT /api/messages/{id}", want: "-FFF+I-I+", path: made + "NUMBER", body: news},
		{pattern: "PUT /api/messages/{id}", want: "-FFFCN-NC", path: announced, body: news},
		{pattern: "PUT /api/messages/{id}/published", want: "-FFF+I-I+", path: made[:34] + "aNUMBER", body: news},
		{pattern: "DELETE /api/messages/{id}", want: "-FFFCN-NC", path: announced},
		{pattern: "PUT /api/messages/{id}/days/{day}", want: "-N+NNN-N+", path: announced + "/2027-01-11", body: model.SaveSeen{ReadAt: db.Time(a.now), SentAt: db.Time(a.now)}},
		{pattern: "PUT /api/messages/{id}/reminders/{reminderId}", want: "-FFF+N-NI", path: announced + "/" + made + "NUMBER", body: model.RemindOf{People: []string{priya}}},
		{pattern: "PUT /api/messages/{id}/stopped", want: "-FFF+N-N+", path: announced},
		{pattern: "GET /api/emails/failed", want: "-FFF++-++"},
		{pattern: "PUT /api/emails/again", want: "-FFF++-++", body: model.EmailsAgain{Emails: []model.EmailKey{}}},
		{pattern: "POST /api/fix", want: "LLLLLLLLL", body: model.FixLink{Token: "no such link"}},
		{pattern: "GET /api/fix/{id}", want: "LLLLLLLLL", path: doneActions[0]},
		{pattern: "PUT /api/fix/{id}/changes/{changeId}", want: "LLLLLLLLL", path: doneActions[0] + "/" + made + "9", body: step},
		{pattern: "PUT /api/fix/{id}/files/{fileId}", want: "LLLLLLLLL", path: doneActions[0] + "/" + donePhotos[0], body: details},
		{pattern: "PUT /api/fix/{id}/files/{fileId}/content", want: "LLLLLLLLL", path: doneActions[0] + "/" + donePhotos[0], body: data},
		{pattern: "DELETE /api/fix/{id}/files/{fileId}", want: "LLLLLLLLL", path: doneActions[0] + "/" + donePhotos[0]},
		{pattern: "GET /api/fix/{id}/files/{fileId}/{copy}", want: "LLLLLLLLL", path: doneActions[0] + "/" + donePhotos[0] + "/thumb"},
		{pattern: "PUT /api/files/{id}", want: "-NNNNN-N+", path: photo, body: details},
		{pattern: "PUT /api/files/{id}/content", want: "-NNNNN-N+", path: photo, body: data},
		{pattern: "GET /api/files/{id}/{copy}", want: "-N+N+N-N+", path: donePhotos[0] + "/thumb"},
		{pattern: "DELETE /api/files/{id}", want: "-NNNNN-N+", path: photo},
		{pattern: "DELETE /api/audits/{id}", want: "-FNNNN-N+", path: thrown.id},
		{pattern: "PUT /api/audits/{id}/finish", want: "-CCCCC-C+", path: open.id, body: open.finish},
		{pattern: "GET /api/print/{id}", want: "NNNNNNNNN", path: "x"},
		{pattern: "GET /api/print/{id}/files/{fileId}/{copy}", want: "NNNNNNNNN", path: "x/y/full"},
		{pattern: "GET /api/print/{id}/logos/{logoId}", want: "NNNNNNNNN", path: "x/y"},
		{pattern: "DELETE /api/session", want: "+++++++++"},
	}

	tested := map[string]bool{}
	for n, c := range table {
		tested[c.pattern] = true
		if (n < len(table)/2) != firstHalf {
			continue
		}
		method, address, _ := strings.Cut(c.pattern, " ")
		filled, query, _ := strings.Cut(c.path, "?")
		for _, id := range strings.Split(filled, "/") {
			if from := strings.Index(address, "{"); from >= 0 {
				address = address[:from] + id + address[from+strings.Index(address[from:], "}")+1:]
			}
		}
		if query != "" {
			address += "?" + query
		}
		unknown := address
		if first, _, _ := strings.Cut(filled, "/"); first != "" {
			unknown = strings.Replace(address, first, testkit.NewID(), 1)
		}
		got := make([]byte, len(askers))
		for i, cookie := range cookies {
			number := func(text string) string { return strings.ReplaceAll(text, "NUMBER", strconv.Itoa(i)) }
			request := call{method: method, path: number(address), cookie: cookie}
			if c.pattern == "POST /api/approve" {
				request.address = "192.0.2.77" // its wrong links count with those of /api/fix
			}
			if data, isFile := c.body.([]byte); isFile {
				request.body = string(data)
				if !bytes.HasPrefix(data, []byte{0xff}) {
					request.body = number(request.body)
				}
				request.header = map[string]string{"X-Content-Sha256": hash([]byte(request.body)), "X-File-Name": "checks.csv"}
			} else if c.body != nil {
				request.body = number(toJSON(t, c.body))
			}
			r := a.do(request)
			text := body(t, r)
			if got[i] = answers[r.StatusCode]; got[i] == 0 {
				t.Errorf("%s: %s gets %d %s", c.pattern, askers[i], r.StatusCode, text)
				got[i] = '?'
			}
			if got[i] == 'I' {
				t.Logf("%s: %s gets %d %s", c.pattern, askers[i], r.StatusCode, text)
			}
			if strings.Contains(text, `"code":"no_link"`) {
				got[i] = 'L'
			}
			if strings.Contains(text, `"code":"owner_only"`) {
				got[i] = 'O'
			}
			if got[i] == 'N' && !strings.Contains(text, `"code":"not_found"`) {
				t.Errorf("%s: %s gets %s", c.pattern, askers[i], text)
			}
			if got[i] == 'N' && (method == "GET" || method == "DELETE") {
				if other := body(t, a.do(call{method: method, path: unknown, cookie: cookie})); other != text {
					t.Errorf("%s: %s gets %s, and %s for what does not exist", c.pattern, askers[i], text, other)
				}
			}
			if askers[i] == "the owner of another company" && (strings.Contains(text, "Mill Road") || strings.Contains(text, "Amara")) {
				t.Errorf("%s shows another company %s", c.pattern, text)
			}
		}
		if got[0] == '-' && c.pattern != "POST /api/session" {
			for _, cookie := range []string{"not base64!", strings.Repeat("A", 43)} {
				refused(t, a.do(call{method: method, path: address, cookie: cookie}), http.StatusUnauthorized, "not_signed_in")
			}
		}
		if string(got) != c.want {
			t.Errorf("%s is %s, want %s", c.pattern, got, c.want)
		}
	}
	for _, pattern := range httpapi.Patterns() {
		if !tested[pattern] {
			t.Errorf("nobody has said who may use %s", pattern)
		}
	}
}
