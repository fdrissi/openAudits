package httpapi_test

import (
	"net/http"
	"reflect"
	"testing"

	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/testkit"
)

func (a *app) start(cookie string) (out model.Start) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/setup/start", nil, &out)
	return out
}

func some(count int, names ...string) model.Some {
	return model.Some{Names: append([]string{}, names...), Count: count}
}

func TestStartFollowsTheData(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	testkit.Elsewhere(t, a.db)
	want := model.Start{
		Company: "Northside", Sites: some(3, "Harbour Street", "Mill Road", "Station Kiosk"),
		Checklists: some(3, "Fire safety", "Food safety", "Opening checks"), People: 4, Recipients: true, Fixers: some(0),
	}
	expect := func(after string) {
		t.Helper()
		if got := a.start(cookie); !reflect.DeepEqual(got, want) {
			t.Errorf("%s it is\n%+v, not\n%+v", after, got, want)
		}
	}
	for i, list := range a.listOf(cookie) {
		want.Checklists.Names[i] = list.Name
	}
	expect("with the sample company")

	tom, outside := testkit.NewID(), testkit.NewID()
	var person string
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT id FROM users WHERE first_name = 'Tom'`).Scan(&person); err != nil {
		t.Fatal(err)
	}
	a.send(cookie, "PUT", "/api/setup/fixers/"+tom, model.FixerDetails{UserID: person, Cc: []string{}}, &model.SetUp{})
	a.send(cookie, "PUT", "/api/setup/fixers/"+outside, model.FixerDetails{Name: "Brook Locks", Email: "locks@outside.example", Cc: []string{}}, &model.SetUp{})
	want.Fixers = some(2, "Brook Locks", "Tom Lindqvist")
	expect("with two fixers")

	smtp := testkit.NewMailServer(t, model.MailSecurityNone)
	a.send(cookie, "PUT", "/api/connections/mail", model.SaveMailServer{MailServer: smtp.Settings()}, &model.MailConnection{})
	want.MailServer = true
	expect("with a mail server")

	// Saved twice it is still one checklist.
	designed := "/api/checklists/" + a.listOf(cookie)[0].ID + "/design"
	for _, title := range []string{"For the client", "For the board"} {
		a.send(cookie, "PUT", designed, model.ReportDesign{Title: title, PhotoSize: model.PhotoSizeSmall}, &model.ChecklistDesign{})
	}
	want.Designs = 1
	expect("with a report design")
	a.send(cookie, "PUT", "/api/people/"+person+"/disabled", model.DisablePerson{Disabled: true, Rev: a.count(`SELECT rev FROM users WHERE id = ?`, person) + 1}, &model.PersonRow{})
	want.People = 3
	expect("with somebody disabled")

	draft, _ := a.newChecklist(cookie, "Doors")
	want.Drafts = 1
	expect("with a draft")

	name := func(to string) {
		t.Helper()
		if _, err := a.db.Write.ExecContext(t.Context(), `UPDATE companies SET name = ? WHERE id <> 'other'`, to); err != nil {
			t.Fatal(err)
		}
	}
	name(setup.Unnamed)
	want.Company = ""
	expect("before the company has a name of its own")
	name("Northside")
	want.Company = "Northside"

	// Everything is open again once it is archived or removed.
	archive := func(path string, archived bool) {
		t.Helper()
		if r := a.send(cookie, "PUT", path+"/archived", model.Archive{Archived: archived}, nil); r.StatusCode != http.StatusOK {
			t.Fatalf("%s: %s", path, body(t, r))
		}
	}
	archive("/api/setup/fixers/"+tom, true)
	archive("/api/setup/fixers/"+outside, true)
	want.Fixers = some(0)
	expect("without fixers")
	a.send(cookie, "DELETE", "/api/connections/mail", nil, &model.MailConnection{})
	want.MailServer = false
	expect("without the mail server")
	archive("/api/setup/checklists/"+draft, true)
	want.Drafts = 0
	var lists []string
	for _, row := range a.listOf(cookie) {
		if !row.Archived {
			lists = append(lists, "/api/setup/checklists/"+row.ID)
		}
	}
	for _, path := range lists {
		archive(path, true)
	}
	want.Checklists, want.Designs = some(0), 0
	expect("without checklists")

	var sites []string
	for _, site := range bootOf(a, cookie).Sites {
		sites = append(sites, "/api/setup/sites/"+site.ID)
	}
	for _, path := range sites {
		archive(path, true)
	}
	want.Sites, want.Recipients = some(0), false
	expect("without sites")
	archive(sites[0], false)
	want.Sites, want.Recipients = some(1, "Harbour Street"), true
	expect("with one site again")
	archive(lists[0], false)
	want.Checklists, want.Designs = some(1, a.start(cookie).Checklists.Names...), 1
	expect("with one checklist again")

	// The people of the site count only when the checklist mails to them.
	mails := model.Delivery{Subject: "Report", To: []string{}, Cc: []string{}, Bcc: []string{}}
	path := "/api" + lists[0][len("/api/setup"):] + "/delivery"
	a.send(cookie, "PUT", path, mails, &model.Delivery{})
	want.Recipients = false
	expect("with a checklist that mails to nobody")
	mails.Cc = []string{"office@northside.example"}
	a.send(cookie, "PUT", path, mails, &model.Delivery{})
	want.Recipients = true
	expect("with a checklist that has its own people")
}

func bootOf(a *app, cookie string) (boot model.Bootstrap) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	return boot
}

func TestPutTheStartAway(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	me := func() (out model.Me) {
		t.Helper()
		a.send(cookie, "GET", "/api/me", nil, &out)
		return out
	}
	before := me()
	if before.StartPutAway {
		t.Error("it is put away from the start")
	}
	for _, away := range []bool{true, true, false, false} {
		a.send(cookie, "PUT", "/api/setup/start", model.PutAway{Away: away}, &model.PutAway{})
		want := before
		want.StartPutAway = away
		if got := me(); !reflect.DeepEqual(got, want) {
			t.Errorf("after %v it is %+v", away, got)
		}
		others := 0
		if away {
			others = 1
		}
		if n := a.count(`SELECT count(*) FROM users WHERE start_put_away = 1`); n != others {
			t.Errorf("after %v it is away for %d people", away, n)
		}
	}
	// What a person sets for themselves leaves it alone.
	a.send(cookie, "PUT", "/api/setup/start", model.PutAway{Away: true}, &model.PutAway{})
	var saved model.Me
	a.send(cookie, "PUT", "/api/me", model.Settings{FirstName: "Amara", TimeZone: before.TimeZone, PhotoQuality: before.PhotoQuality}, &saved)
	if !saved.StartPutAway {
		t.Error("saving the settings brings it back")
	}
}
