package messages_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/testkit"
)

// What somebody can choose from, and who gets a message then.
func TestWhoGetsIt(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	// Omar usually audits Ash, and Una did one there.
	k.Publish("Opening", "1", testkit.AskedQuestion{ID: "q", Text: "Clean", Section: "Kitchen"})
	for _, by := range []string{"Omar", "Omar", "Una"} {
		k.Do(testkit.DoneAudit{Version: "Opening 1", Site: "Ash", By: by, Date: "2027-01-08", Answers: "P"})
	}
	places := map[string]string{"all": model.MessageForAll, "none": model.MessageForNone, "North": k.north, "South": k.south, "elsewhere": k.other.Department, "": ""}
	for who, want := range map[string]string{"Amara": "All companies, North, South, Sites without a department", "Boss": "All companies, North, South, Sites without a department", "Ada": "North"} {
		got, err := k.told.Choices(t.Context(), k.Who(who))
		var list []string
		for _, p := range got.Places {
			list = append(list, p.Name)
		}
		if err != nil || strings.Join(list, ", ") != want {
			t.Errorf("%s: %v %v", who, list, err)
		}
	}
	for _, c := range []struct{ who, place, people, sites string }{
		{"Amara", "all", "Ada Amara Boss Joel Nia Omar Priya Sol Tom Una", "Alder Ash Birch Cedar Harbour Mill Station"},
		{"Amara", "North", "Ada Amara Boss Joel Nia Omar Priya Tom", "Alder Ash"},
		{"Boss", "South", "Amara Boss Joel Omar Priya Sol Tom Una", "Birch"},
		{"Ada", "North", "Ada Amara Boss Joel Nia Omar Priya Tom", "Alder Ash"},
	} {
		got, err := k.told.Place(t.Context(), k.Who(c.who), places[c.place])
		if err != nil || names(got.People) != c.people || names(got.Sites) != c.sites {
			t.Errorf("%s, %s: %s, %s, %v", c.who, c.place, names(got.People), names(got.Sites), err)
		}
	}
	for _, c := range []struct{ who, place string }{{"Ada", "all"}, {"Ada", "none"}, {"Ada", "South"}, {"Ada", "elsewhere"}, {"Amara", "elsewhere"}, {"Amara", ""}} {
		if _, err := k.told.Place(t.Context(), k.Who(c.who), places[c.place]); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s sees the people of %q: %v", c.who, c.place, err)
		}
		if _, err := k.told.GoesTo(t.Context(), k.Who(c.who), model.MessageAsk{Place: places[c.place], SendTo: model.MessageToPeople}); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s asks about %q: %v", c.who, c.place, err)
		}
	}
	for _, c := range []struct {
		name, who, place string
		to               model.MessageTo
		chosen           []string
		people, nobody   string
	}{
		{"by name", "Amara", "all", model.MessageToPeople, k.ids("Sol", "Tom"), "Sol Tom", ""},
		{"somebody whose access names the site", "Amara", "all", model.MessageToSites, k.ids("Alder"), "Nia", ""},
		{"the usual auditor, and not who was there once or has all sites", "Amara", "North", model.MessageToSites, k.ids("Ash"), "Omar", ""},
		{"two sites", "Ada", "North", model.MessageToSites, k.ids("Alder", "Ash"), "Nia Omar", ""},
		{"a whole department does not name a site", "Amara", "South", model.MessageToSites, k.ids("Birch"), "Una", ""},
		{"nobody runs it", "Amara", "none", model.MessageToSites, k.ids("Cedar"), "", "Cedar"},
		{"one of two that nobody runs", "Amara", "all", model.MessageToSites, k.ids("Cedar", "Birch"), "Una", "Cedar"},
		{"not of this place", "Ada", "North", model.MessageToPeople, k.ids("Una", "Nia"), "Nia", ""},
		{"of another company", "Amara", "all", model.MessageToPeople, []string{k.other.Person, k.People["Nia"]}, "Nia", ""},
		{"a site of another company", "Amara", "all", model.MessageToSites, []string{k.other.Site}, "", ""},
	} {
		got, err := k.told.GoesTo(t.Context(), k.Who(c.who), model.MessageAsk{Place: places[c.place], SendTo: c.to, Chosen: c.chosen})
		if err != nil || names(got.People) != c.people || names(got.Nobody) != c.nobody {
			t.Errorf("%s: got %s, nobody at %s, %v", c.name, names(got.People), names(got.Nobody), err)
		}
	}
}

func TestForm(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	long := func(n int) string { return strings.Repeat("é", n) }
	k.disable("Una", true)
	for _, c := range []struct {
		name string
		who  string
		// draft and publish are what the form says of each field.
		draft, publish map[string]string
		set            func(*model.SaveMessage)
	}{
		{"nothing filled in", "Amara", map[string]string{"title": "Give the message a title."},
			map[string]string{"place": "Choose a company.", "title": "Give the message a title.", "text": "Write the message.", "startOn": "Pick a start date.", "endOn": "Pick an end date.", "startTime": "Pick a start time."},
			func(in *model.SaveMessage) {
				in.MessageDetails = model.MessageDetails{SendTo: model.MessageToPeople, Title: " \n ", Frequency: model.MessageOnce}
			}},
		{"nobody picked", "Amara", nil, map[string]string{"chosen": "Pick at least one person."}, func(in *model.SaveMessage) { in.Chosen = nil }},
		{"no site picked", "Amara", nil, map[string]string{"chosen": "Pick at least one site."}, func(in *model.SaveMessage) { in.SendTo, in.Chosen = model.MessageToSites, nil }},
		{"a site that nobody runs", "Amara", nil, map[string]string{"chosen": "Nobody runs Cedar yet. Pick another site, or pick people by name."}, func(in *model.SaveMessage) {
			*in = k.toSites(model.MessageForNone, "Cedar")
		}},
		{"sites that nobody runs", "Amara", nil, map[string]string{"chosen": "Nobody runs these sites yet. Pick another site, or pick people by name."}, func(in *model.SaveMessage) {
			*in = k.toSites(model.MessageForAll, "Cedar", "Ash")
		}},
		{"too long", "Amara", map[string]string{"title": "Use up to 80 characters.", "text": "Use up to 5000 characters."}, map[string]string{"title": "Use up to 80 characters.", "text": "Use up to 5000 characters."},
			func(in *model.SaveMessage) { in.Title, in.Text = long(81), long(5001) }},
		{"as long as it can be", "Amara", nil, nil, func(in *model.SaveMessage) { in.Title, in.Text = long(80), long(5000) }},
		{"yesterday", "Amara", nil, map[string]string{"startOn": "Pick today or a later date."}, func(in *model.SaveMessage) { in.StartOn = "2027-01-10" }},
		{"over before it starts", "Amara", nil, map[string]string{"endOn": "Pick a day on or after the start date."}, func(in *model.SaveMessage) { in.StartOn, in.EndOn = "2027-01-14", "2027-01-13" }},
		{"longer than a year", "Amara", nil, map[string]string{"endOn": "Pick a day within a year of the start date."}, func(in *model.SaveMessage) { in.EndOn = "2028-01-13" }},
		{"no dates and no time", "Amara", map[string]string{"startOn": "Pick a date.", "endOn": "Pick a date.", "startTime": "Type a time such as 07:30."}, map[string]string{"startOn": "Pick a date.", "endOn": "Pick a date.", "startTime": "Type a time such as 07:30."},
			func(in *model.SaveMessage) { in.StartOn, in.EndOn, in.StartTime = "2027-02-30", "soon", "7:30" }},
		{"not in the lists", "Amara", map[string]string{"sendTo": "Choose from the list.", "frequency": "Choose from the list.", "place": "Choose from the list."},
			map[string]string{"sendTo": "Choose from the list.", "frequency": "Choose from the list.", "place": "Choose from the list."}, func(in *model.SaveMessage) {
				in.SendTo, in.Frequency, in.Place = "all", "hourly", k.other.Department
			}},
		{"somebody disabled", "Amara", map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."}, map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."},
			func(in *model.SaveMessage) { in.Chosen = k.ids("Una", "Nia") }},
		{"somebody of another company", "Amara", map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."}, map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."},
			func(in *model.SaveMessage) { in.Chosen = []string{k.other.Person} }},
		{"everybody, by an admin of one department", "Ada", map[string]string{"place": "Choose from the list."}, map[string]string{"place": "Choose from the list."}, func(*model.SaveMessage) {}},
		{"somebody of the other department", "Ada", map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."}, map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."},
			func(in *model.SaveMessage) { in.Place, in.Chosen = k.north, k.ids("Sol") }},
		{"a site of the other department", "Ada", map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."}, map[string]string{"chosen": "Somebody or something you picked is not there any more. Choose from the list."},
			func(in *model.SaveMessage) { *in = k.toSites(k.north, "Birch") }},
		{"their own department", "Ada", nil, nil, func(in *model.SaveMessage) { *in = k.toSites(k.north, "Alder") }},
	} {
		for want, save := range map[*map[string]string]func(string, model.SaveMessage) error{
			&c.draft: func(id string, in model.SaveMessage) error {
				_, err := k.told.Save(t.Context(), k.Who(c.who), id, in)
				return err
			},
			&c.publish: func(id string, in model.SaveMessage) error {
				_, err := k.told.Publish(t.Context(), k.Who(c.who), id, in)
				return err
			},
		} {
			in, id := k.message("Nia", "Sol"), testkit.NewID()
			c.set(&in)
			err := save(id, in)
			kind := "draft"
			if want == &c.publish {
				kind = "published"
			}
			if *want == nil {
				if err != nil {
					t.Errorf("%s, %s: %v", c.name, kind, err)
				}
				continue
			}
			if got := fields(t, err); !maps.Equal(got, *want) {
				t.Errorf("%s, %s: %v", c.name, kind, got)
			}
			if n := k.text(`SELECT count(*) FROM messages WHERE id = ?`, id); n != "0" {
				t.Errorf("%s, %s: it was kept", c.name, kind)
			}
		}
	}
	in := k.message("Nia")
	in.Title, in.Text = "  Fridge\n doors\u0007 ", "One\r\n\r\ntwo\u0000 <b>three</b> \n"
	got := k.get(k.publish(in))
	if got.Title != "Fridge doors" || got.Details.Text != "One\n\ntwo <b>three</b>" {
		t.Errorf("%q %q", got.Title, got.Details.Text)
	}
}

// A message from its first draft until it is stopped.
func TestDraftUntilStopped(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	ctx, id := t.Context(), testkit.NewID()
	amara := k.Who("Amara")
	draft := model.SaveMessage{Rev: 1, MessageDetails: model.MessageDetails{SendTo: model.MessageToPeople, Title: "Fridge doors", Frequency: model.MessageOnce}}
	for range 2 {
		got, err := k.told.Save(ctx, amara, id, draft)
		if err != nil || got.State != model.MessageDraft || got.Rev != 1 || got.PublishedAt != nil || len(got.Readers) != 0 {
			t.Fatal(got, err)
		}
	}
	if _, err := k.told.Stop(ctx, amara, id); !errors.Is(err, messages.ErrDraft) {
		t.Fatal("stopped a draft", err)
	}
	if _, err := k.told.Remind(ctx, amara, id, testkit.NewID(), model.RemindOf{People: k.ids("Nia")}); !errors.Is(err, messages.ErrDraft) {
		t.Fatal("reminded of a draft", err)
	}
	other := draft
	other.Title = "Fridge"
	if _, err := k.told.Save(ctx, amara, id, other); !errors.Is(err, messages.ErrEdited) {
		t.Fatal("two people wrote the same draft", err)
	}
	whole := k.message("Nia", "Sol")
	whole.Rev = 3
	if _, err := k.told.Publish(ctx, amara, id, whole); !errors.Is(err, messages.ErrEdited) {
		t.Fatal(err)
	}
	if k.phone("Nia") != "" {
		t.Fatal("a draft is on a phone")
	}
	whole.Rev = 2
	for range 2 {
		got, err := k.told.Publish(ctx, amara, id, whole)
		if err != nil || got.State != model.MessagePlanned || got.People != 2 || got.PublishedAt == nil || names(got.To) != "" {
			t.Fatal(got, err)
		}
	}
	if k.readers(id) != "Nia Sol" || k.phone("Nia") != "Fridge doors" || k.phone("Omar")+k.phone("Amara") != "" {
		t.Fatal(k.readers(id), k.phone("Omar"), k.phone("Amara"))
	}
	changed := whole
	changed.Rev, changed.Text = 3, "Leave them open."
	for name, err := range map[string]error{
		"saved as a draft again": func() error { _, err := k.told.Save(ctx, amara, id, changed); return err }(),
		"the same as a draft":    func() error { _, err := k.told.Save(ctx, amara, id, whole); return err }(),
		"published again":        func() error { _, err := k.told.Publish(ctx, amara, id, changed); return err }(),
		"deleted":                k.told.Delete(ctx, amara, id),
	} {
		if !errors.Is(err, messages.ErrPublished) {
			t.Errorf("%s: %v", name, err)
		}
	}
	k.at("2027-01-11T09:00:00Z")
	if got := k.get(id); got.State != model.MessageRunning {
		t.Fatal(got.State)
	}
	k.at("2027-01-12T10:00:00Z")
	for range 2 {
		got, err := k.told.Stop(ctx, amara, id)
		if err != nil || got.State != model.MessageStopped || got.People != 2 || got.StoppedAt == nil || *got.StoppedAt != "2027-01-12T10:00:00.000Z" {
			t.Fatal(got, err)
		}
		k.Now = k.Now.Add(time.Hour)
	}
	if k.phone("Nia") != "" {
		t.Fatal("a stopped message is still on a phone")
	}
	if got := fields(t, func() error {
		_, err := k.told.Remind(ctx, amara, id, testkit.NewID(), model.RemindOf{People: k.ids("Nia")})
		return err
	}()); got["people"] == "" {
		t.Fatal(got)
	}

	// Another one runs to its end. Stopping it then changes nothing.
	in := k.message("Nia")
	in.StartOn, in.EndOn = "2027-01-12", "2027-01-12"
	over := k.publish(in)
	k.at("2027-01-13T00:00:00Z")
	if got := k.get(over); got.State != model.MessageEnded || k.phone("Nia") != "" {
		t.Fatal(got.State, k.phone("Nia"))
	}
	if got, err := k.told.Stop(ctx, amara, over); err != nil || got.State != model.MessageEnded || got.StoppedAt != nil {
		t.Fatal(got, err)
	}

	// A draft can be taken away.
	gone := testkit.NewID()
	if _, err := k.told.Save(ctx, amara, gone, draft); err != nil {
		t.Fatal(err)
	}
	if err := k.told.Delete(ctx, amara, gone); err != nil {
		t.Fatal(err)
	}
	if err := k.told.Delete(ctx, amara, gone); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal(err)
	}
}

// Who sees which messages on the page, and nobody else gets anything out of it.
func TestWhoSeesThem(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	ctx := t.Context()
	write := func(who, title string, in model.SaveMessage) string {
		t.Helper()
		id := testkit.NewID()
		in.Title = title
		if _, err := k.told.Publish(ctx, k.Who(who), id, in); err != nil {
			t.Fatal(title, err)
		}
		return id
	}
	ids := map[string]string{
		"To all":   write("Amara", "To all", k.message("Nia")),
		"To North": write("Boss", "To North", k.toSites(k.north, "Alder")),
		"To South": write("Boss", "To South", k.toSites(k.south, "Birch")),
		"By Ada":   write("Ada", "By Ada", k.toSites(k.north, "Alder")),
	}
	draft := testkit.NewID()
	if _, err := k.told.Save(ctx, k.Who("Boss"), draft, model.SaveMessage{Rev: 1, MessageDetails: model.MessageDetails{Title: "Draft for nobody yet", SendTo: model.MessageToPeople, Frequency: model.MessageDaily}}); err != nil {
		t.Fatal(err)
	}
	ids["Draft for nobody yet"], ids["Of another company"] = draft, k.other.Message
	sees := map[string]string{"Amara": "By Ada, Draft for nobody yet, To North, To South, To all", "Boss": "By Ada, Draft for nobody yet, To North, To South, To all", "Ada": "By Ada, To North"}
	for who, want := range sees {
		list, err := k.told.List(ctx, k.Who(who), messages.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, m := range list.Messages {
			titles = append(titles, m.Title)
		}
		slices.Sort(titles)
		if strings.Join(titles, ", ") != want || list.Total != len(titles) {
			t.Errorf("%s: %v of %d", who, titles, list.Total)
		}
		for title, id := range ids {
			_, err := k.told.Get(ctx, k.Who(who), id, "")
			if found := err == nil; found != strings.Contains(want, title) || !found && !errors.Is(err, audits.ErrNotFound) {
				t.Errorf("%s opens %q: %v", who, title, err)
			}
		}
	}
	// By address, for somebody who does not see it, somebody of another company and somebody who may not write any.
	stranger := access.App("other")
	for name, who := range map[string]access.Person{"Ada": k.Who("Ada"), "a stranger": stranger} {
		id := ids["To South"]
		in := k.message("Nia")
		in.Rev = 2
		_, saved := k.told.Save(ctx, who, id, in)
		_, published := k.told.Publish(ctx, who, id, in)
		_, stopped := k.told.Stop(ctx, who, id)
		_, reminded := k.told.Remind(ctx, who, id, testkit.NewID(), model.RemindOf{People: k.ids("Una")})
		for what, err := range map[string]error{"save": saved, "publish": published, "stop": stopped, "remind": reminded, "delete": k.told.Delete(ctx, who, id)} {
			if !errors.Is(err, audits.ErrNotFound) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
	if _, err := k.told.Publish(ctx, k.Who("Nia"), testkit.NewID(), k.message("Nia")); !errors.Is(err, access.ErrNotAllowed) {
		t.Error("an auditor published a message", err)
	}
	// Ada loses her department. Her own message goes with it.
	k.person("Ada", k.role("Admin of South", k.roleOf("Boss"), k.south))
	list, err := k.told.List(ctx, k.Who("Ada"), messages.Filter{})
	if err != nil || list.Total != 1 || list.Messages[0].Title != "To South" {
		t.Error(list, err)
	}

	for search, want := range map[string]int{"": 5, "to": 3, "TO sou": 1, "ada": 1, "boss to": 2, "%": 0} {
		if list, err := k.told.List(ctx, k.Who("Amara"), messages.Filter{Search: search}); err != nil || list.Total != want {
			t.Errorf("search %q: %d %v", search, list.Total, err)
		}
	}
	for state, want := range map[string]int{"published": 4, "drafts": 1} {
		if list, err := k.told.List(ctx, k.Who("Amara"), messages.Filter{State: state}); err != nil || list.Total != want {
			t.Errorf("%s: %d %v", state, list.Total, err)
		}
	}
}
