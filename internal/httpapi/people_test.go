package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/httpapi"
	"audit/internal/model"
	"audit/internal/seed"
	"audit/internal/testkit"
)

const chosen = "nine quiet lamps in fog"

// newPerson is what the form for a new person sends when little is typed.
func (a *app) newPerson(first, role string) model.SavePerson {
	a.t.Helper()
	return model.SavePerson{Rev: 1, PersonDetails: model.PersonDetails{
		FirstName: first, Email: strings.ToLower(first) + "@northside.example", RoleID: a.role(role), TimeZone: "Europe/London", Parts: model.Parts, SiteIDs: []string{}, ChecklistIDs: []string{},
	}}
}

func (a *app) role(name string) string {
	a.t.Helper()
	return a.text(`SELECT id FROM roles WHERE name = ? AND company_id <> 'other'`, name)
}

// as is a person as their form knows them.
func (a *app) as(cookie, id string) model.SavePerson {
	a.t.Helper()
	for _, disabled := range []string{"", "?disabled=true"} {
		var list model.PeopleList
		a.send(cookie, "GET", "/api/people"+disabled, nil, &list)
		for _, p := range list.People {
			if p.ID == id && p.Details != nil {
				return model.SavePerson{PersonDetails: *p.Details, Rev: p.Rev + 1}
			}
		}
	}
	a.t.Fatalf("%s is not somebody to change", id)
	return model.SavePerson{}
}

func (a *app) setUpPeople(cookie string) (out model.PeopleSetUp) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/people/set-up", nil, &out)
	return out
}

var linkInMail = regexp.MustCompile(`/password#([\w-]{43})\b`)

// mailedLinks does the jobs that are due and returns the links that the emails so far have, in the order of the files.
func (a *app) mailedLinks() (tokens []string) {
	a.t.Helper()
	if err := a.queue.RunDue(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(a.mails, "*.eml"))
	if err != nil {
		a.t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			a.t.Fatal(err)
		}
		found := linkInMail.FindStringSubmatch(strings.NewReplacer("=\r\n", "", "=\n", "").Replace(string(data)))
		if found == nil {
			continue
		}
		if tokens = append(tokens, found[1]); strings.Contains(file, found[1]) {
			a.t.Errorf("the name of %s has the link", file)
		}
	}
	return tokens
}

// lastLink is the link that works, of all that were mailed.
func (a *app) lastLink() string {
	a.t.Helper()
	works := ""
	for _, token := range a.mailedLinks() {
		if a.send("", "POST", "/api/password/link", model.PasswordToken{Token: token}, nil).StatusCode == http.StatusOK {
			if works != "" {
				a.t.Error("two links work at the same time")
			}
			works = token
		}
	}
	return works
}

func (a *app) use(token, password string) *http.Response {
	return a.send("", "PUT", "/api/password", model.NewPassword{Token: token, Password: password}, nil)
}

func TestAddPersonWithWelcome(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	id, in := testkit.NewID(), a.newPerson("Noor", "Auditor")
	in.LastName, in.SiteIDs, in.Welcome, in.Fixer = "de Wit", []string{mill}, true, true
	refusal := func(change func(*model.SavePerson), field string) {
		t.Helper()
		wrong := in
		change(&wrong)
		if e := refused(t, a.send(owner, "PUT", "/api/people/"+id, wrong, nil), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields[field] == "" || len(e.Fields) != 1 {
			t.Errorf("%s: %v", field, e.Fields)
		}
	}
	refusal(func(p *model.SavePerson) { p.FirstName = " " }, "firstName")
	refusal(func(p *model.SavePerson) { p.Email = "noor" }, "email")
	refusal(func(p *model.SavePerson) { p.Email = "TOM@Northside.example" }, "email")
	refusal(func(p *model.SavePerson) { p.RoleID = "" }, "roleId")
	refusal(func(p *model.SavePerson) { p.TimeZone = "Local" }, "timeZone")
	refusal(func(p *model.SavePerson) { p.Welcome = false }, "password")
	refusal(func(p *model.SavePerson) { p.Password = "noor de wit 1234" }, "password")
	refusal(func(p *model.SavePerson) { p.SiteIDs = []string{testkit.NewID()} }, "siteIds")

	var first, second model.PersonRow
	a.send(owner, "PUT", "/api/people/"+id, in, &first)
	a.send(owner, "PUT", "/api/people/"+id, in, &second)
	if first.Name != "Noor de Wit" || first.Role != "Auditor" || !first.Yours || first.Rev != 1 || first.Details.ShortName != "ND" || !first.Details.Fixer || first.Link.Status != model.LinkMailWaiting || toJSON(t, first) != toJSON(t, second) {
		t.Errorf("saved twice it is %s and then %s", toJSON(t, first), toJSON(t, second))
	}
	links := a.mailedLinks()
	if len(links) != 1 {
		t.Fatalf("%d emails with a link", len(links))
	}
	refused(t, a.signIn(in.Email, chosen), http.StatusUnauthorized, "wrong_sign_in")
	var of model.PasswordLink
	a.send("", "POST", "/api/password/link", model.PasswordToken{Token: links[0]}, &of)
	a.send("", "POST", "/api/password/link", model.PasswordToken{Token: links[0]}, &of) // looking does not use it up
	if of.Kind != model.LinkKindWelcome || of.Name != "Noor de Wit" || of.Email != in.Email || of.Company == "" {
		t.Errorf("the link is of %+v", of)
	}
	if e := refused(t, a.use(links[0], "noor de wit 1234"), http.StatusUnprocessableEntity, "invalid_fields"); e.Fields["password"] == "" {
		t.Errorf("a weak password: %v", e.Fields)
	}
	if r := a.use(links[0], chosen); r.StatusCode != http.StatusOK || len(r.Cookies()) != 0 {
		t.Fatalf("%d %s", r.StatusCode, body(t, r))
	}
	refused(t, a.use(links[0], chosen+" again"), http.StatusNotFound, "no_link")
	refused(t, a.send("", "POST", "/api/password/link", model.PasswordToken{Token: links[0]}, nil), http.StatusNotFound, "no_link")

	cookie := sessionCookie(t, a.signIn(in.Email, chosen)).Value
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	if len(boot.Sites) != 1 || boot.Sites[0].ID != mill {
		t.Errorf("they see %+v", boot.Sites)
	}
	if again := a.as(owner, id); again.Rev != 2 {
		t.Errorf("the form has rev %d", again.Rev)
	}
	old := a.as(owner, id)
	next := old
	next.JobTitle = "Night manager"
	a.send(owner, "PUT", "/api/people/"+id, next, &first)
	old.JobTitle = "Day manager"
	refused(t, a.send(owner, "PUT", "/api/people/"+id, old, nil), http.StatusConflict, "changed")
	if a.me(cookie) != http.StatusOK {
		t.Error("a change that is not about the password ended the session")
	}
}

// state is everything that says what people may do and how they sign in.
func (a *app) state() string {
	a.t.Helper()
	var out strings.Builder
	for _, table := range []string{"users", "roles", "access_rules", "access_rule_places", "role_access_rules", "user_places", "password_links", "person_mails", "access_before", "sites"} {
		columns := a.text(`SELECT group_concat('quote("' || name || '")', ' || ') FROM pragma_table_info(?)`, table)
		fmt.Fprintln(&out, table, a.text(`SELECT coalesce(group_concat(line, char(10)), '') FROM (SELECT `+columns+` AS line FROM `+table+` ORDER BY line)`))
	}
	return out.String()
}

func TestNobodyGetsMoreThanTheyHave(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	mill, high := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`), a.text(`SELECT id FROM sites WHERE name = 'Harbour Street'`)
	bakery, harbour := a.department("Bakery", mill), a.department("Harbour", high)
	small, cookie := a.person("Small", model.RoleTypeAdmin, where{department: bakery})
	big, _ := a.person("Big", model.RoleTypeAdmin, where{})
	gone, _ := a.person("Gone", model.RoleTypeAdmin, where{})
	a.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(a.now), gone)
	below, _ := a.person("Below", model.RoleTypeAuditor, where{department: bakery})
	ownerID := a.text(`SELECT id FROM users WHERE is_owner = 1`)
	everything, own := a.text(`SELECT id FROM access_rules WHERE name = 'Everything'`), a.text(`SELECT id FROM access_rules WHERE name = 'Rule of Small'`)
	ownRole := a.role("Role of Small")
	testkit.Elsewhere(t, a.db)
	elsewhereRole := a.text(`SELECT id FROM roles WHERE company_id = 'other' AND name = 'Admin'`)
	elsewhereRule := a.text(`SELECT id FROM access_rules WHERE company_id = 'other' AND name = 'Everything'`)
	elsewhereSite, stranger := a.text(`SELECT id FROM sites WHERE company_id = 'other' LIMIT 1`), a.text(`SELECT id FROM users WHERE company_id = 'other' LIMIT 1`)
	archived := testkit.NewID()
	a.exec(`INSERT INTO roles (id, company_id, name, name_key, type, archived_at, created_at, updated_at) SELECT ?, company_id, 'Old', 'old', 'auditor', '2027-01-01', '', '' FROM users WHERE is_owner = 1 AND company_id <> 'other'`, archived)
	a.exec(`INSERT INTO role_access_rules (role_id, rule_id) VALUES (?, ?)`, archived, own)

	places := func(ids ...string) model.AccessRule {
		return model.AccessRule{Kind: model.RuleKindPlaces, DepartmentIDs: []string{}, SiteIDs: ids, ChecklistIDs: []string{}, Parts: []model.Part{}, Permissions: []model.May{}}
	}
	person := func(change func(*model.SavePerson)) model.SavePerson {
		p := a.newPerson("Fresh", "Role of Small")
		p.Password = chosen
		change(&p)
		return p
	}
	known := func(id string, change func(*model.SavePerson)) model.SavePerson {
		p := a.as(owner, id)
		change(&p)
		return p
	}
	role := func(rev int, rules ...string) model.SaveRole {
		return model.SaveRole{Rev: rev, RoleDetails: model.RoleDetails{Name: "A role", Type: model.RoleTypeAdmin, RuleIDs: rules}}
	}
	rule := func(rev int, r model.AccessRule) model.SaveRule {
		return model.SaveRule{Rev: rev, RuleDetails: model.RuleDetails{Name: "A rule", AccessRule: r}}
	}
	mails := func(p *model.SavePerson) { p.Email = "small.too@northside.example" }
	new := testkit.NewID()
	site := model.SiteDetails{Name: "Harbour Street", Code: "HS", TimeZone: "Europe/London", DepartmentID: bakery, To: []string{}, Cc: []string{}, Bcc: []string{}, TagIDs: []string{}}
	for _, c := range []struct {
		what, path string
		body       any
		status     int
	}{
		{"takes another role", "people/" + small, known(small, func(p *model.SavePerson) { p.RoleID = a.role("Admin") }), 403},
		{"changes their own email", "people/" + small, known(small, mails), 403},
		{"sends themself a link", "people/" + small + "/link/" + new, nil, 403},
		{"disables themself", "people/" + small + "/disabled", model.DisablePerson{Disabled: true, Rev: 2}, 403},
		{"changes the rules of their own role", "roles/" + ownRole, role(2, everything), 403},
		{"changes a rule of their own role", "access-rules/" + own, rule(2, places(mill, high)), 403},
		{"archives a rule of their own role", "access-rules/" + own + "/archived", model.ArchiveRev{Archived: true, Rev: 2}, 403},
		{"changes the rule of admins", "access-rules/" + everything, rule(2, places(mill)), 403},
		{"changes the role of admins", "roles/" + a.role("Admin"), role(2, own), 403},
		{"changes a role that nobody has and that gives more", "roles/" + a.role("Auditor"), role(2, own), 403},
		{"changes the email of the owner", "people/" + ownerID, known(ownerID, mails), 403},
		{"gives the owner a password", "people/" + ownerID, known(ownerID, func(p *model.SavePerson) { p.Password = chosen }), 403},
		{"sends the owner a link", "people/" + ownerID + "/link/" + new, nil, 403},
		{"disables the owner", "people/" + ownerID + "/disabled", model.DisablePerson{Disabled: true, Rev: 2}, 403},
		{"changes the email of an admin", "people/" + big, known(big, mails), 403},
		{"gives an admin a password", "people/" + big, known(big, func(p *model.SavePerson) { p.Password = chosen }), 403},
		{"makes an admin smaller", "people/" + big, known(big, func(p *model.SavePerson) { p.RoleID = ownRole }), 403},
		{"sends an admin a link", "people/" + big + "/link/" + new, nil, 403},
		{"changes the email of an admin who is disabled", "people/" + gone, known(gone, mails), 403},
		{"enables an admin", "people/" + gone + "/disabled", model.DisablePerson{Rev: 2}, 403},
		{"looks at what an admin has", "people/" + big + "/open", nil, 403},
		{"gives somebody the role of admins", "people/" + below, known(below, func(p *model.SavePerson) { p.RoleID = a.role("Admin") }), 422},
		{"adds an admin", "people/" + new, person(func(p *model.SavePerson) { p.RoleID = a.role("Admin") }), 422},
		{"adds an auditor of everything", "people/" + new, person(func(p *model.SavePerson) { p.RoleID = a.role("Auditor") }), 422},
		{"adds somebody at another site", "people/" + new, person(func(p *model.SavePerson) { p.RoleID, p.SiteIDs = a.role("Auditor"), []string{high} }), 422},
		{"gives a role that is archived", "people/" + new, person(func(p *model.SavePerson) { p.RoleID = archived }), 422},
		{"gives a role of another company", "people/" + new, person(func(p *model.SavePerson) { p.RoleID = elsewhereRole }), 422},
		{"adds a role without places", "roles/" + new, role(1, everything), 422},
		{"adds a role with a rule of another company", "roles/" + new, role(1, elsewhereRule, own), 422},
		{"adds a rule about another site", "access-rules/" + new, rule(1, places(mill, high)), 422},
		{"adds a rule about another department", "access-rules/" + new, rule(1, model.AccessRule{Kind: model.RuleKindPlaces, DepartmentIDs: []string{harbour}}), 422},
		{"adds a rule about a site of another company", "access-rules/" + new, rule(1, places(elsewhereSite)), 422},
		{"changes a person of another company", "people/" + stranger, person(func(p *model.SavePerson) {}), 404},
		{"changes a role of another company", "roles/" + elsewhereRole, role(2, own), 404},
		{"changes a rule of another company", "access-rules/" + elsewhereRule, rule(2, places(mill)), 404},
		{"brings a site into their department", "setup/sites/" + high, site, 404},
		{"takes over the app", "owner", model.HandOver{PersonID: small, Password: testkit.Password}, 403},
	} {
		before, method := a.state(), "PUT"
		if strings.HasSuffix(c.path, "/open") {
			method = "GET"
		}
		r := a.send(cookie, method, "/api/"+c.path, c.body, nil)
		if text := body(t, r); r.StatusCode != c.status {
			t.Errorf("somebody with one department %s: %d %s, want %d", c.what, r.StatusCode, text, c.status)
		}
		if a.state() != before {
			t.Errorf("somebody with one department %s, and something changed", c.what)
		}
	}

	// What they have they can give, step by step, and none of the steps leads out of it.
	before := a.state()
	a.send(cookie, "PUT", "/api/access-rules/"+new, rule(1, places(mill)), &model.RuleRow{})
	if a.state() == before {
		t.Error("the state does not show a new rule")
	}
	second := testkit.NewID()
	a.send(cookie, "PUT", "/api/roles/"+second, role(1, everything, new), &model.RoleRow{})
	kind := rule(2, model.AccessRule{Kind: model.RuleKindParts, Parts: []model.Part{model.PartResults}})
	if e := refused(t, a.send(cookie, "PUT", "/api/access-rules/"+new, kind, nil), 422, "invalid_fields"); e.Fields["parts"] == "" {
		t.Errorf("a rule that kept a role small: %v", e.Fields)
	}
	fresh := testkit.NewID()
	a.send(cookie, "PUT", "/api/people/"+fresh, person(func(p *model.SavePerson) { p.RoleID = second }), &model.PersonRow{})
	if e := refused(t, a.send(cookie, "PUT", "/api/roles/"+second, role(2, everything), nil), 422, "invalid_fields"); e.Fields["ruleIds"] == "" {
		t.Errorf("a role without its places: %v", e.Fields)
	}
	// Once the owner has given them more, it is not theirs any more.
	a.send(owner, "PUT", "/api/roles/"+second, role(2, everything), &model.RoleRow{})
	refused(t, a.send(cookie, "PUT", "/api/people/"+fresh, known(fresh, mails), nil), 403, "not_allowed")
	refused(t, a.send(cookie, "PUT", "/api/people/"+fresh+"/link/"+testkit.NewID(), nil, nil), 403, "not_allowed")

	// The list shows nobody's email whom they may not change, and searching for one finds nothing.
	var list model.PeopleList
	a.send(cookie, "GET", "/api/people", nil, &list)
	for _, p := range list.People {
		if p.Yours != (p.Details != nil) || p.Yours != (p.ID == below) {
			t.Errorf("%s is %+v", p.Name, p)
		}
	}
	a.send(cookie, "GET", "/api/people?search="+seed.OwnerEmail, nil, &list)
	if list.Total != 0 {
		t.Error("the email of the owner finds somebody")
	}
	up := toJSON(t, a.setUpPeople(cookie))
	for _, secret := range []string{"Harbour Street", "Harbour"} {
		if strings.Contains(up, secret) {
			t.Errorf("the choices name %s", secret)
		}
	}
}

func TestRolesAndRules(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	rule, role := testkit.NewID(), testkit.NewID()
	in := model.SaveRule{Rev: 1, RuleDetails: model.RuleDetails{Name: " Mill  Road ", AccessRule: model.AccessRule{Kind: model.RuleKindPlaces, SiteIDs: []string{mill, mill}, Parts: []model.Part{model.PartApp}}}}
	var ruled, again model.RuleRow
	a.send(owner, "PUT", "/api/access-rules/"+rule, in, &ruled)
	a.send(owner, "PUT", "/api/access-rules/"+rule, in, &again)
	if ruled.Name != "Mill Road" || len(ruled.SiteIDs) != 1 || len(ruled.Parts) != 0 || ruled.Rev != 1 || !ruled.Yours || toJSON(t, ruled) != toJSON(t, again) {
		t.Errorf("%s and then %s", toJSON(t, ruled), toJSON(t, again))
	}
	field := func(path string, in any, field string) {
		t.Helper()
		if e := refused(t, a.send(owner, "PUT", "/api/"+path, in, nil), 422, "invalid_fields"); e.Fields[field] == "" || len(e.Fields) != 1 {
			t.Errorf("%s: %v, want %s", path, e.Fields, field)
		}
	}
	changed := func(change func(*model.SaveRule)) model.SaveRule { next := in; change(&next); return next }
	field("access-rules/"+testkit.NewID(), in, "name")
	field("access-rules/"+testkit.NewID(), changed(func(r *model.SaveRule) { r.Name, r.SiteIDs = "Empty", nil }), "siteIds")
	field("access-rules/"+testkit.NewID(), changed(func(r *model.SaveRule) { r.Name, r.Kind, r.Parts = "Empty", model.RuleKindParts, nil }), "parts")
	field("access-rules/"+testkit.NewID(), changed(func(r *model.SaveRule) {
		r.Name, r.Kind, r.Permissions = "Owner", model.RuleKindPermissions, []model.May{model.MayEverywhere}
	}), "permissions")
	field("access-rules/"+testkit.NewID(), changed(func(r *model.SaveRule) { r.Name, r.Kind = "Empty", "all" }), "kind")

	reads := a.text(`SELECT id FROM access_rules WHERE name = 'Audits and reports'`)
	details := model.SaveRole{Rev: 1, RoleDetails: model.RoleDetails{Name: "Mill auditor", Type: model.RoleTypeAuditor, Description: "One site", RuleIDs: []string{reads, rule}}}
	var saved model.RoleRow
	a.send(owner, "PUT", "/api/roles/"+role, details, &saved)
	a.send(owner, "PUT", "/api/roles/"+role, details, &saved)
	if saved.Rev != 1 || saved.People != 0 || !saved.Yours || len(saved.RuleIDs) != 2 {
		t.Errorf("%+v", saved)
	}
	field("roles/"+testkit.NewID(), details, "name")
	field("roles/"+testkit.NewID(), model.SaveRole{Rev: 1, RoleDetails: model.RoleDetails{Name: "None", Type: model.RoleTypeAuditor}}, "ruleIds")
	field("access-rules/"+rule+"/archived", model.ArchiveRev{Archived: true, Rev: 2}, "archived")

	id := testkit.NewID()
	p := a.newPerson("Noor", "Mill auditor")
	p.Password = chosen
	a.send(owner, "PUT", "/api/people/"+id, p, &model.PersonRow{})
	if e := refused(t, a.send(owner, "PUT", "/api/roles/"+role+"/archived", model.ArchiveRev{Archived: true, Rev: 2}, nil), 422, "invalid_fields"); !strings.Contains(e.Message, "Noor") {
		t.Errorf("it says %q", e.Message)
	}
	a.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(a.now), id)
	if e := refused(t, a.send(owner, "PUT", "/api/roles/"+role+"/archived", model.ArchiveRev{Archived: true, Rev: 2}, nil), 422, "invalid_fields"); !strings.Contains(e.Message, "Noor (disabled)") {
		t.Errorf("it says %q", e.Message)
	}
	a.exec(`UPDATE users SET disabled_at = NULL, new_password = 0 WHERE id = ?`, id)
	noor := sessionCookie(t, a.signIn(p.Email, chosen)).Value
	sites := func() (names []string) {
		var boot model.Bootstrap
		a.send(noor, "GET", "/api/bootstrap", nil, &boot)
		for _, s := range boot.Sites {
			names = append(names, s.Name)
		}
		return names
	}
	if got := sites(); len(got) != 1 {
		t.Errorf("they see %v", got)
	}
	// A change of a rule counts from the next request, and the session goes on.
	in.Rev, in.SiteIDs = 2, []string{mill, a.text(`SELECT id FROM sites WHERE name = 'Harbour Street'`)}
	a.send(owner, "PUT", "/api/access-rules/"+rule, in, &ruled)
	if got := sites(); len(got) != 2 || ruled.People != 1 {
		t.Errorf("they see %v, and it changed %d people", got, ruled.People)
	}
	details.Rev, details.RuleIDs = 2, []string{reads}
	a.send(owner, "PUT", "/api/roles/"+role, details, &saved)
	if got := sites(); len(got) != 3 {
		t.Errorf("without the rule they see %v", got)
	}
	a.send(owner, "PUT", "/api/access-rules/"+rule+"/archived", model.ArchiveRev{Archived: true, Rev: 3}, &ruled)
	a.send(owner, "PUT", "/api/access-rules/"+rule+"/archived", model.ArchiveRev{Archived: true, Rev: 3}, &ruled)
	if !ruled.Archived || ruled.Rev != 3 {
		t.Errorf("%+v", ruled)
	}
	details.Rev, details.RuleIDs = 3, []string{reads, rule}
	field("roles/"+role, details, "ruleIds")
}

func TestDisableAndEnable(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	id, cookie := a.person("Noor", model.RoleTypeAuditor, where{})
	a.planned(owner, func(c *model.ScheduleChange) { c.PeopleIDs = []string{id} })
	a.planned(owner, func(c *model.ScheduleChange) { c.PeopleIDs = append(c.PeopleIDs, id); c.FinishBy = "16:00" })
	shared := a.text(`SELECT o.id FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id WHERE v.finish_by = '16:00' AND o.day = '2027-01-13'`)
	a.send(owner, "PUT", "/api/occurrences/"+shared+"/person", model.OccurrencePerson{PersonID: id, Rev: 1}, &model.OccurrenceView{})
	fixer := a.as(owner, id)
	fixer.Fixer = true
	a.send(owner, "PUT", "/api/people/"+id, fixer, &model.PersonRow{})
	high := a.text(`SELECT id FROM sites WHERE name = 'Harbour Street'`)
	a.exec(`UPDATE sites SET usual_fixer_id = (SELECT id FROM fixers WHERE user_id = ?) WHERE id = ?`, id, high)
	actions, _ := a.withActions(owner)
	a.exec(`UPDATE actions SET fixer_user_id = ?, fixer_email = NULL WHERE id = ?`, id, actions[0])
	a.send(owner, "PUT", "/api/people/"+id+"/link/"+testkit.NewID(), nil, &model.PersonRow{})
	link := a.lastLink()

	var open model.OpenWork
	a.send(owner, "GET", "/api/people/"+id+"/open", nil, &open)
	alone := a.text(`SELECT count(*) FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id WHERE v.finish_by = '15:00' AND o.state = 'planned' AND o.due_at > ?`, db.Time(a.now))
	if fmt.Sprint(open.Audits) != alone || open.Audits == 0 || open.Actions != 1 || open.Sites.Count != 1 || open.Sites.Names[0] != "Harbour Street" {
		t.Errorf("they have %+v, and %s planned audits alone", open, alone)
	}
	off := model.DisablePerson{Disabled: true, Rev: 3}
	var row model.PersonRow
	a.send(owner, "PUT", "/api/people/"+id+"/disabled", off, &row)
	a.send(owner, "PUT", "/api/people/"+id+"/disabled", off, &row)
	if !row.Disabled || row.Rev != 3 {
		t.Errorf("%+v", row)
	}
	if a.me(cookie) != http.StatusUnauthorized {
		t.Error("the session goes on")
	}
	refused(t, a.use(link, chosen), http.StatusNotFound, "no_link")
	refused(t, a.signIn("noor@northside.example", testkit.Password), http.StatusForbidden, "access_ended")
	refused(t, a.signIn("noor@northside.example", "wrong password"), http.StatusUnauthorized, "wrong_sign_in")
	if to := a.text(`SELECT coalesce(assigned_to, '') || state FROM occurrences WHERE id = ?`, shared); to != "planned" {
		t.Errorf("the audit handed to them is %q", to)
	}
	if to := a.text(`SELECT fixer_user_id FROM actions WHERE id = ?`, actions[0]); to != id {
		t.Error("their action went to somebody else")
	}
	refused(t, a.send(owner, "PUT", "/api/people/"+id+"/link/"+testkit.NewID(), nil, nil), 422, "invalid_fields")
	a.send("", "POST", "/api/password/ask", model.AskPassword{Email: "noor@northside.example"}, &struct{}{})
	if a.lastLink() != "" {
		t.Error("somebody disabled got a link")
	}
	var list model.PeopleList
	a.send(owner, "GET", "/api/people", nil, &list)
	if slices.ContainsFunc(list.People, func(p model.PersonRow) bool { return p.ID == id }) {
		t.Error("they are still among those who can sign in")
	}
	a.send(owner, "GET", "/api/people?disabled=true", nil, &list)
	if list.Total != 1 || list.People[0].ID != id {
		t.Errorf("the disabled ones are %+v", list)
	}
	a.send(owner, "PUT", "/api/people/"+id+"/disabled", model.DisablePerson{Rev: 4}, &row)
	if a.me(cookie) != http.StatusUnauthorized || a.signIn("noor@northside.example", testkit.Password).StatusCode != http.StatusOK {
		t.Error("enabling gives back the login, and not the old session")
	}
}

func TestHandOverTheApp(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	ownerID := a.text(`SELECT id FROM users WHERE is_owner = 1`)
	next, cookie := a.person("Next", model.RoleTypeAuditor, where{site: a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)})
	third, _ := a.person("Third", model.RoleTypeAuditor, where{})
	hand := func(cookie, to, password string) *http.Response {
		return a.send(cookie, "PUT", "/api/owner", model.HandOver{PersonID: to, Password: password}, nil)
	}
	if e := refused(t, hand(owner, next, "wrong"), 422, "invalid_fields"); e.Fields["password"] == "" {
		t.Errorf("%v", e.Fields)
	}
	refused(t, hand(owner, testkit.NewID(), testkit.Password), 404, "not_found")
	refused(t, hand(owner, ownerID, testkit.Password), 422, "invalid_fields")
	a.exec(`UPDATE users SET new_password = 1 WHERE id = ?`, next)
	refused(t, hand(owner, next, testkit.Password), 422, "invalid_fields")
	a.exec(`UPDATE users SET new_password = 0 WHERE id = ?`, next)

	// Handed over twice at the same moment, to two people: one of them has it, and nobody else.
	statuses := together(func() int { return hand(owner, next, testkit.Password).StatusCode }, func() int { return hand(owner, third, testkit.Password).StatusCode })
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 403}) {
		t.Fatalf("they get %v", statuses)
	}
	if a.text(`SELECT count(*) FROM users WHERE is_owner = 1`) != "1" || a.text(`SELECT r.name FROM users u JOIN roles r ON r.id = u.role_id WHERE u.id = ?`, ownerID) != "Admin" {
		t.Error("there is not one owner, with an admin from before")
	}
	if a.text(`SELECT id FROM users WHERE is_owner = 1`) == next {
		var me model.Me
		a.send(cookie, "GET", "/api/me", nil, &me)
		if !me.IsOwner || !slices.Contains(me.May, model.MayEverywhere) {
			t.Errorf("the new owner is %+v", me)
		}
	}
	refused(t, hand(owner, ownerID, testkit.Password), 403, "owner_only")
}

// The password is checked before the change begins. What happens to the owner in between ends their session for this too.
func TestHandOverWhileTheOwnerChanges(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"another password": `UPDATE users SET password_hash = 'the hash of another one' WHERE is_owner = 1`,
		"disabled":         `UPDATE users SET disabled_at = '2027-01-12T09:00:00.000Z' WHERE is_owner = 1`,
		"signed out":       `DELETE FROM sessions`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			owner, ownerID := a.cookie(), a.text(`SELECT id FROM users WHERE is_owner = 1`)
			next, _ := a.person("Next", model.RoleTypeAuditor, where{})
			// The right password clears the count of wrong tries, which is the last thing before the change begins.
			a.exec(`CREATE TRIGGER meanwhile AFTER DELETE ON sign_in_attempts BEGIN ` + change + `; END`)
			refused(t, a.send(owner, "PUT", "/api/owner", model.HandOver{PersonID: next, Password: testkit.Password}, nil), 401, "not_signed_in")
			if a.text(`SELECT id FROM users WHERE is_owner = 1`) != ownerID {
				t.Error("the company has another owner")
			}
		})
	}
}

// together does two things at the same moment.
func together(work ...func() int) []int {
	out := make([]int, len(work))
	var all sync.WaitGroup
	for i, one := range work {
		all.Go(func() { out[i] = one() })
	}
	all.Wait()
	return out
}

func TestTwoChangesAtOnce(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	_, admin := a.person("Admin", model.RoleTypeAdmin, where{})
	id, cookie := a.person("Noor", model.RoleTypeAuditor, where{})
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	rule := testkit.NewID()
	a.send(owner, "PUT", "/api/access-rules/"+rule, model.SaveRule{Rev: 1, RuleDetails: model.RuleDetails{Name: "Mill", AccessRule: model.AccessRule{Kind: model.RuleKindPlaces, SiteIDs: []string{mill}}}}, &model.RuleRow{})
	auditor, reads := a.role("Auditor"), a.text(`SELECT id FROM access_rules WHERE name = 'Audits and reports'`)
	for round := range 5 {
		one, two := a.as(owner, id), a.as(owner, id)
		one.JobTitle, two.JobTitle = fmt.Sprint("one ", round), fmt.Sprint("two ", round)
		statuses := together(func() int { return a.send(owner, "PUT", "/api/people/"+id, one, nil).StatusCode }, func() int { return a.send(admin, "PUT", "/api/people/"+id, two, nil).StatusCode })
		slices.Sort(statuses)
		if !slices.Equal(statuses, []int{200, 409}) {
			t.Fatalf("two on one person get %v", statuses)
		}

		// The role gets smaller while somebody is given it.
		rules := []string{reads}
		if round%2 == 0 {
			rules = append(rules, rule)
		}
		person := a.as(owner, id)
		person.JobTitle = fmt.Sprint("three ", round)
		role := model.SaveRole{Rev: round + 2, RoleDetails: model.RoleDetails{Name: "Auditor", Type: model.RoleTypeAuditor, RuleIDs: rules}}
		if statuses := together(func() int { return a.send(owner, "PUT", "/api/roles/"+auditor, role, nil).StatusCode }, func() int { return a.send(admin, "PUT", "/api/people/"+id, person, nil).StatusCode }); !slices.Equal(statuses, []int{200, 200}) {
			t.Fatalf("a role and a person with it get %v", statuses)
		}
		var boot model.Bootstrap
		a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
		if want := map[bool]int{true: 1, false: 3}[round%2 == 0]; len(boot.Sites) != want {
			t.Errorf("they see %d sites, want %d", len(boot.Sites), want)
		}
	}

	// An audit is finished while its auditor is disabled: it is finished whole, or not at all.
	role := model.SaveRole{Rev: 7, RoleDetails: model.RoleDetails{Name: "Auditor", Type: model.RoleTypeAuditor, RuleIDs: []string{reads}}}
	a.send(owner, "PUT", "/api/roles/"+auditor, role, &model.RoleRow{})
	for round := range 5 {
		noor := sessionCookie(t, a.signIn("noor@northside.example", testkit.Password)).Value
		mine := a.started(noor)
		rev := a.as(owner, id).Rev
		statuses := together(func() int { return a.send(noor, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, nil).StatusCode }, func() int {
			return a.send(owner, "PUT", "/api/people/"+id+"/disabled", model.DisablePerson{Disabled: true, Rev: rev}, nil).StatusCode
		})
		finished := a.text(`SELECT finished_at IS NOT NULL FROM audits WHERE id = ?`, mine.id) == "1"
		if statuses[1] != 200 || statuses[0] != map[bool]int{true: 200, false: 401}[finished] {
			t.Errorf("round %d: %v, and finished is %t", round, statuses, finished)
		}
		a.send(owner, "PUT", "/api/people/"+id+"/disabled", model.DisablePerson{Rev: rev + 1}, &model.PersonRow{})
	}
}

func TestForgottenPassword(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	_, cookie := a.person("Noor", model.RoleTypeAuditor, where{})
	ask := func(email, address string) *http.Response {
		return a.do(call{method: "POST", path: "/api/password/ask", body: `{"email":"` + email + `"}`, address: address})
	}
	answer := func(email, address string) string {
		r := ask(email, address)
		r.Header.Del("X-Request-Id")
		return fmt.Sprint(r.StatusCode, r.Header, body(t, r))
	}
	waiting := func() string { return a.text(`SELECT count(*) FROM jobs WHERE kind = 'person-mail'`) }
	// Nobody can tell from outside whether anybody has an email, and nothing but the job knows.
	known := answer("NOOR@northside.example ", "192.0.2.10")
	if waiting() != "1" {
		t.Errorf("%s jobs", waiting())
	}
	if unknown := answer("nobody@northside.example", "192.0.2.10"); unknown != known || waiting() != "2" {
		t.Errorf("a known email gets %s, an unknown one %s", known, unknown)
	}
	if jobs := a.text(`SELECT group_concat(payload || key) FROM jobs`); strings.Contains(jobs, "northside.example") {
		t.Errorf("a job names somebody: %s", jobs)
	}
	refused(t, ask("noor", ""), 422, "invalid_fields")
	first := a.lastLink()
	if first == "" || len(a.mailedLinks()) != 1 {
		t.Fatal("not one email")
	}
	for range 4 {
		if again := answer("noor@northside.example", "192.0.2.11"); again != known {
			t.Errorf("asked again it says %s", again)
		}
		a.wait(time.Minute)
	}
	second := a.lastLink()
	if sent := len(a.mailedLinks()); second == "" || second == first || sent != 2 {
		t.Errorf("%d emails, though the two of the same moment are one and the others are too many", sent)
	}
	refused(t, a.use(first, chosen), 404, "no_link")

	// A link that is used twice at the same moment gives one password.
	statuses := together(func() int { return a.use(second, chosen).StatusCode }, func() int { return a.use(second, chosen+" too").StatusCode })
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 404}) {
		t.Errorf("a link used twice gets %v", statuses)
	}
	if a.me(cookie) != 401 || a.signIn("noor@northside.example", testkit.Password).StatusCode != 401 {
		t.Error("the old session or the old password still works")
	}

	a.wait(time.Hour)
	ask("noor@northside.example", "192.0.2.11")
	late := a.lastLink()
	a.wait(time.Hour)
	refused(t, a.send("", "POST", "/api/password/link", model.PasswordToken{Token: late}, nil), 404, "no_link")
	refused(t, a.use(late, chosen), 404, "no_link")

	for i := range 20 {
		if r := ask(fmt.Sprintf("somebody%d@northside.example", i), "192.0.2.12"); r.StatusCode != 200 {
			t.Fatalf("%d is %d", i, r.StatusCode)
		}
	}
	r := ask("noor@northside.example", "192.0.2.12")
	if r.Header.Get("Retry-After") == "" {
		t.Error("it does not say how long to wait")
	}
	refused(t, r, 429, "too_many_tries")
	if r := ask("noor@northside.example", "192.0.2.13"); r.StatusCode != 200 {
		t.Errorf("from elsewhere it is %d", r.StatusCode)
	}
	a.lastLink()
	log, dump := a.log.String(), a.text(`SELECT coalesce(group_concat(payload || coalesce(last_error, '')), '') FROM jobs`)+a.text(`SELECT group_concat(id || kind || status || coalesce(last_error, '')) FROM person_mails`)
	for _, secret := range append(a.mailedLinks(), chosen, testkit.Password, "somebody1@", "noor@") {
		if strings.Contains(log, secret) || strings.Contains(dump, secret) {
			t.Errorf("a log or a job has %q", secret[:5])
		}
	}
	if a.text(`SELECT count(*) FROM person_mails WHERE user_id IS NULL`) == "0" {
		t.Error("nothing to clean up")
	}
	a.wait(2 * time.Hour)
	ask("noor@northside.example", "192.0.2.13")
	if n := a.text(`SELECT count(*) FROM person_mails WHERE user_id IS NULL`); n != "1" {
		t.Errorf("%s emails of nobody are kept", n)
	}
}

func TestAPasswordFromSomebodyElse(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	id, given := testkit.NewID(), "seven grey boats at dawn"
	in := a.newPerson("Noor", "Auditor")
	in.Password = given
	a.send(owner, "PUT", "/api/people/"+id, in, &model.PersonRow{})
	cookie, other := sessionCookie(t, a.signIn(in.Email, given)).Value, sessionCookie(t, a.signIn(in.Email, given)).Value
	var me model.Me
	a.send(cookie, "GET", "/api/me", nil, &me)
	if !me.NewPassword {
		t.Errorf("%+v", me)
	}
	open := []string{"GET /api/me", "PUT /api/me/password", "DELETE /api/session"}
	names := regexp.MustCompile(`\{\w+\}`)
	for _, pattern := range httpapi.Patterns() {
		method, path, _ := strings.Cut(pattern, " ")
		r := a.do(call{method: method, path: names.ReplaceAllString(path, testkit.NewID()), cookie: cookie, body: "{}"})
		var answer model.ErrorResponse
		_ = json.Unmarshal([]byte(body(t, r)), &answer)
		noSession := []string{"/api/health", "/api/session", "/api/password", "/api/fix", "/api/approve", "/api/print"}
		if slices.Contains(open, pattern) || slices.ContainsFunc(noSession, func(start string) bool { return strings.HasPrefix(path, start) }) {
			if answer.Error.Code == "new_password" {
				t.Errorf("%s asks for a new password first", pattern)
			}
			if pattern == "DELETE /api/session" {
				cookie = sessionCookie(t, a.signIn(in.Email, given)).Value
			}
		} else if r.StatusCode != 403 || answer.Error.Code != "new_password" {
			t.Errorf("%s is %d %s", pattern, r.StatusCode, answer.Error.Code)
		}
	}
	change := func(cookie, old, password string) *http.Response {
		return a.send(cookie, "PUT", "/api/me/password", model.ChangePassword{Old: old, Password: password}, nil)
	}
	if e := refused(t, change(cookie, "", given), 422, "invalid_fields"); e.Fields["password"] == "" {
		t.Errorf("the same password: %v", e.Fields)
	}
	if r := change(cookie, "", chosen); r.StatusCode != 200 {
		t.Fatal(body(t, r))
	}
	if a.me(cookie) != 200 || a.me(other) != 401 {
		t.Error("the other session goes on, or this one does not")
	}
	if e := refused(t, change(cookie, "wrong", given), 422, "invalid_fields"); e.Fields["old"] == "" {
		t.Errorf("a wrong old password: %v", e.Fields)
	}
	if r := change(cookie, chosen, given); r.StatusCode != 200 {
		t.Fatal(body(t, r))
	}
	for range 5 {
		change(cookie, "wrong", chosen)
	}
	refused(t, change(cookie, given, chosen), 429, "too_many_tries")
	if text := a.log.String(); strings.Contains(text, chosen) || strings.Contains(text, given) {
		t.Error("the log has a password")
	}
}

func TestPersonWhoFixes(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	actions, _ := a.withActions(owner)
	contact := testkit.NewID()
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	a.send(owner, "PUT", "/api/setup/fixers/"+contact, model.FixerDetails{Name: "Contractor", Email: outside, Cc: []string{}}, nil)
	if a.text(`SELECT count(*) FROM fixers WHERE id = ?`, contact) != "1" {
		t.Fatal("there is no outside contact")
	}
	_, small := a.person("Small", model.RoleTypeAdmin, where{department: a.department("Bakery", mill)})
	id := testkit.NewID()
	in := a.newPerson("Contractor", "Role of Small")
	in.Email, in.Password = outside, chosen
	if e := refused(t, a.send(owner, "PUT", "/api/people/"+id, in, nil), 422, "invalid_fields"); e.Fields["fixer"] == "" {
		t.Errorf("a contact has the email: %v", e.Fields)
	}
	in.Fixer = true
	// With the password that they give, somebody could read actions that they have no access to.
	if e := refused(t, a.send(small, "PUT", "/api/people/"+id, in, nil), 422, "invalid_fields"); e.Fields["email"] == "" {
		t.Errorf("a contact with other actions: %v", e.Fields)
	}
	a.send(owner, "PUT", "/api/people/"+id, in, &model.PersonRow{})
	if got := a.text(`SELECT group_concat(user_id || name || email) FROM fixers WHERE id = ?`, contact); got != id {
		t.Errorf("the contact is %q", got)
	}
	if n := a.text(`SELECT count(*) FROM actions WHERE fixer_user_id = ? AND fixer_email IS NULL`, id); n != fmt.Sprint(len(actions)) {
		t.Errorf("%s actions came along", n)
	}
	next := a.as(owner, id)
	next.Fixer = false
	a.send(owner, "PUT", "/api/people/"+id, next, &model.PersonRow{})
	next.Fixer, next.Rev = true, next.Rev+1
	a.send(owner, "PUT", "/api/people/"+id, next, &model.PersonRow{})
	if n := a.text(`SELECT count(*) FROM fixers WHERE user_id = ? AND archived_at IS NULL`, id); n != "1" {
		t.Errorf("they are a fixer %s times", n)
	}
}

func TestTagsOfAPerson(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	id, _ := a.person("Noor", model.RoleTypeAuditor, where{})
	category, first, food, place := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	skills := model.TagCategoryDetails{Name: "Skills", ShownOn: model.TagUsePeople, Active: true, Tags: []model.Tag{{ID: first, Name: "First aider"}, {ID: food, Name: "Food trained"}}}
	a.send(owner, "PUT", "/api/setup/tags/"+category, skills, nil)
	a.send(owner, "PUT", "/api/setup/tags/"+testkit.NewID(), model.TagCategoryDetails{Name: "Region", ShownOn: model.TagUseSites, Active: true, Tags: []model.Tag{{ID: place, Name: "North"}}}, nil)
	if got := a.setUpPeople(owner).TagCategories; len(got) != 1 || got[0].ID != category || len(got[0].Tags) != 2 {
		t.Errorf("the form offers %+v", got)
	}
	in := a.as(owner, id)
	in.TagIDs = []string{food, first}
	var row model.PersonRow
	for range 2 {
		a.send(owner, "PUT", "/api/people/"+id, in, &row)
		if slices.Sort(row.Details.TagIDs); !slices.Equal(row.Details.TagIDs, slices.Sorted(slices.Values(in.TagIDs))) || row.Rev != in.Rev {
			t.Errorf("they have %+v, change %d", row.Details.TagIDs, row.Rev)
		}
	}
	tagged := func() (out []model.ScheduleTag) {
		var choices model.ScheduleChoices
		a.send(owner, "GET", "/api/schedules/choices", nil, &choices)
		return choices.PeopleTags
	}
	if got := tagged(); len(got) != 2 || got[0].Name != "First aider" || !slices.Equal(got[0].IDs, []string{id}) {
		t.Errorf("a schedule finds %+v", got)
	}

	other := testkit.Elsewhere(t, a.db)
	for _, wrong := range []string{place, other.Tag, "none"} {
		bad := a.as(owner, id)
		bad.TagIDs = []string{wrong}
		if e := refused(t, a.send(owner, "PUT", "/api/people/"+id, bad, nil), 422, "invalid_fields"); e.Fields["tagIds"] == "" {
			t.Errorf("a wrong tag: %v", e.Fields)
		}
	}

	// An archived one stays on the person, and is offered to nobody.
	skills.Tags[0].Archived = true
	a.send(owner, "PUT", "/api/setup/tags/"+category, skills, nil)
	next := a.as(owner, id)
	next.TagIDs = []string{}
	a.send(owner, "PUT", "/api/people/"+id, next, &row)
	if !slices.Equal(row.Details.TagIDs, []string{first}) || len(tagged()) != 0 {
		t.Errorf("they have %+v, and a schedule finds %+v", row.Details.TagIDs, tagged())
	}
	skills.Tags[0].Archived = false
	a.send(owner, "PUT", "/api/setup/tags/"+category, skills, nil)
	a.send(owner, "PUT", "/api/people/"+id+"/disabled", model.DisablePerson{Disabled: true, Rev: row.Rev + 1}, &row)
	if got := tagged(); len(got) != 0 {
		t.Errorf("a schedule finds somebody disabled: %+v", got)
	}
}
