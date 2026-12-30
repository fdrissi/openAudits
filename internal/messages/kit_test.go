package messages_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/jobs"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/testkit"
)

// kit is the sample company on Monday 11 January 2027, 07:00 in London, with places and people of its own:
//
//	North has Alder and Ash, South has Birch, and Cedar has no department.
//	Ada is an admin of North. Boss is an admin of everything.
//	Nia is an auditor of Alder and Una of Birch, both by name. Omar is an auditor of every site, Sol of all of South.
type kit struct {
	*testkit.Rounds
	setup        *setup.Service
	told         *messages.Service
	north, south string
	other        testkit.Other
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{Rounds: testkit.NewRounds(t, testkit.Start)}
	k.other = testkit.Elsewhere(t, k.DB)
	clock := func() time.Time { return k.Now }
	k.setup, k.told = setup.New(k.DB, clock), messages.New(k.DB, clock)
	k.north, k.south = k.department("North"), k.department("South")
	for name, department := range map[string]string{"Alder": k.north, "Ash": k.north, "Birch": k.south, "Cedar": ""} {
		k.Site(name, "Europe/London")
		k.Exec(`UPDATE sites SET department_id = nullif(?, '') WHERE id = ?`, department, k.Sites[name])
	}
	admin, auditor := k.text(`SELECT id FROM roles WHERE company_id = ? AND type = 'admin'`, k.Company), k.text(`SELECT id FROM roles WHERE company_id = ? AND type = 'auditor'`, k.Company)
	k.person("Boss", admin)
	k.person("Ada", k.role("Admin of North", admin, k.north))
	k.person("Sol", k.role("Auditor of South", auditor, k.south))
	k.person("Nia", auditor, "Alder")
	k.person("Una", auditor, "Birch")
	k.person("Omar", auditor)
	return k
}

func (k *kit) text(query string, args ...any) (out string) {
	k.Helper()
	if err := k.DB.Read.QueryRowContext(k.Context(), query, args...).Scan(&out); err != nil {
		k.Fatal(query, err)
	}
	return out
}

func (k *kit) must(err error) {
	k.Helper()
	if err != nil {
		k.Fatal(err)
	}
}

func (k *kit) department(name string) string {
	k.Helper()
	id := testkit.NewID()
	_, err := k.setup.SaveDepartment(k.Context(), k.Who("Amara"), id, model.DepartmentDetails{Name: name, ExtraTimeBy: model.ExtraTimeByAdmin})
	k.must(err)
	return id
}

// role is a new one like another, for one department only.
func (k *kit) role(name, like, department string) string {
	k.Helper()
	rule, id := testkit.NewID(), testkit.NewID()
	_, err := k.setup.SaveRule(k.Context(), k.Who("Amara"), rule, model.SaveRule{Rev: 1, RuleDetails: model.RuleDetails{Name: name, AccessRule: model.AccessRule{
		Kind: model.RuleKindPlaces, Parts: []model.Part{}, Permissions: []model.May{}, DepartmentIDs: []string{department}, SiteIDs: []string{}, ChecklistIDs: []string{}}}})
	k.must(err)
	rules := strings.Split(k.text(`SELECT group_concat(rule_id) FROM role_access_rules WHERE role_id = ?`, like), ",")
	_, err = k.setup.SaveRole(k.Context(), k.Who("Amara"), id, model.SaveRole{Rev: 1, RoleDetails: model.RoleDetails{Name: name, Type: model.RoleTypeAdmin, RuleIDs: append(rules, rule)}})
	k.must(err)
	return id
}

// person adds somebody, or saves them again with other places.
func (k *kit) person(name, role string, sites ...string) {
	k.Helper()
	id, rev := k.People[name], 1
	password := ""
	if id == "" {
		id, password = testkit.NewID(), testkit.Password
		k.People[name] = id
	} else {
		k.must(k.DB.Read.QueryRowContext(k.Context(), `SELECT rev + 1 FROM users WHERE id = ?`, id).Scan(&rev))
	}
	ids := []string{}
	for _, site := range sites {
		ids = append(ids, k.Sites[site])
	}
	_, err := k.setup.SavePerson(k.Context(), k.Who("Amara"), id, model.SavePerson{Rev: rev, Password: password, PersonDetails: model.PersonDetails{
		FirstName: name, Email: strings.ToLower(name) + "@northside.example", RoleID: role, TimeZone: "Europe/London", Parts: []model.Part{model.PartApp, model.PartWeb, model.PartResults}, SiteIDs: ids, ChecklistIDs: []string{}}})
	k.must(err)
}

func (k *kit) roleOf(name string) string {
	return k.text(`SELECT role_id FROM users WHERE id = ?`, k.People[name])
}

func (k *kit) disable(name string, disabled bool) {
	k.Helper()
	var rev int
	k.must(k.DB.Read.QueryRowContext(k.Context(), `SELECT rev + 1 FROM users WHERE id = ?`, k.People[name]).Scan(&rev))
	_, err := k.setup.DisablePerson(k.Context(), k.Who("Amara"), k.People[name], model.DisablePerson{Disabled: disabled, Rev: rev})
	k.must(err)
}

// ids are those of people or sites by name.
func (k *kit) ids(names ...string) []string {
	k.Helper()
	out := []string{}
	for _, name := range names {
		id := k.People[name]
		if id == "" {
			id = k.Sites[name]
		}
		if id == "" {
			k.Fatal("nobody and nothing is called " + name)
		}
		out = append(out, id)
	}
	return out
}

// message is one to people from 09:00 today, once, until Wednesday, that has to be confirmed.
func (k *kit) message(names ...string) model.SaveMessage {
	return model.SaveMessage{Rev: 1, MessageDetails: model.MessageDetails{
		Place: model.MessageForAll, SendTo: model.MessageToPeople, Chosen: k.ids(names...), Title: "Fridge doors", Text: "Please keep them shut.",
		Frequency: model.MessageOnce, StartOn: "2027-01-11", EndOn: "2027-01-13", StartTime: "09:00", MustConfirm: true,
	}}
}

// toSites makes it one to sites.
func (k *kit) toSites(place string, sites ...string) model.SaveMessage {
	in := k.message()
	in.Place, in.SendTo, in.Chosen = place, model.MessageToSites, k.ids(sites...)
	return in
}

func (k *kit) publish(in model.SaveMessage) string {
	k.Helper()
	id := testkit.NewID()
	_, err := k.told.Publish(k.Context(), k.Who("Amara"), id, in)
	k.must(err)
	return id
}

func (k *kit) get(id string) model.MessageDetail {
	k.Helper()
	out, err := k.told.Get(k.Context(), k.Who("Amara"), id, "")
	k.must(err)
	return out
}

func (k *kit) at(text string) {
	k.Helper()
	at, err := time.Parse(time.RFC3339, text)
	k.must(err)
	k.Now = at
}

// readers are the people who get a message, with a minus for those who do not any more.
func (k *kit) readers(id string) string {
	k.Helper()
	rows, err := k.DB.Read.QueryContext(k.Context(), `SELECT iif(p.left_at IS NULL, '', '-') || u.first_name FROM message_people p JOIN users u ON u.id = p.user_id WHERE p.message_id = ? ORDER BY u.first_name`, id)
	k.must(err)
	defer rows.Close()
	var all []string
	for rows.Next() {
		var name string
		k.must(rows.Scan(&name))
		all = append(all, name)
	}
	return strings.Join(all, " ")
}

// phone are the titles of the messages that the phone of somebody holds.
func (k *kit) phone(name string) string {
	k.Helper()
	list, err := messages.Mine(k.Context(), k.DB.Read, k.Who(name), k.Now)
	k.must(err)
	var titles []string
	for _, m := range list {
		titles = append(titles, m.Title)
	}
	return strings.Join(titles, ", ")
}

// job looks who runs the sites, as the app does every ten minutes.
func (k *kit) job() {
	k.Helper()
	var again jobs.Again
	if err := k.told.SettleAll(k.Context(), nil); !errors.As(err, &again) || !again.At.Equal(k.Now.Add(10*time.Minute)) {
		k.Fatal(err)
	}
}

func names(list []model.NameChoice) string {
	out := make([]string, len(list))
	for i, one := range list {
		out[i] = strings.Fields(one.Name)[0]
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// fields are what a refusal says of each field.
func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) {
		t.Fatal(err)
	}
	return refusal.Fields
}
