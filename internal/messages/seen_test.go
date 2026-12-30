package messages_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/testkit"
)

// seen sends what a phone kept: read at a time, and confirmed at another one unless that is empty.
func (k *kit) seen(name, id, day, read, confirmed string) (model.MessageSeen, error) {
	k.Helper()
	in := model.SaveSeen{ReadAt: read, SentAt: db.Time(k.Now)}
	if confirmed != "" {
		in.ConfirmedAt = &confirmed
	}
	return k.told.Seen(k.Context(), k.Who(name), id, day, in)
}

// kept is what is written down about somebody and a day.
func (k *kit) kept(name, id, day string) string {
	k.Helper()
	return k.text(`SELECT coalesce((SELECT substr(read_at, 9, 8) || ' ' || coalesce(substr(confirmed_at, 9, 8), '-') FROM message_reads WHERE message_id = ? AND day = ? AND user_id = ?), 'nothing')`, id, day, k.People[name])
}

func late(t *testing.T, err error) string {
	t.Helper()
	var too *messages.TooLateError
	if !errors.As(err, &too) {
		t.Fatal(err)
	}
	return too.Message
}

// Read and confirmed, sent twice, late and from two phones: the first times count.
func TestSeen(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	const day = "2027-01-11"
	id := k.publish(k.message("Nia", "Sol"))
	if _, err := k.seen("Omar", id, day, "2027-01-11T09:00:00Z", ""); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("somebody who does not get it", err)
	}
	if _, err := k.told.Seen(t.Context(), access.App("other"), id, day, model.SaveSeen{ReadAt: day + "T09:00:00Z", SentAt: day + "T09:00:00Z"}); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("somebody of another company", err)
	}
	k.at("2027-01-11T12:00:00Z")
	for _, wrong := range []string{"2027-01-10", "2027-01-12", "tomorrow", ""} {
		if _, err := k.seen("Nia", id, wrong, "2027-01-11T09:00:00Z", ""); !errors.Is(err, audits.ErrNotFound) {
			t.Fatal("a day that it does not have", wrong, err)
		}
	}
	if got := fields(t, func() error { _, err := k.seen("Nia", id, day, "just now", ""); return err }()); got["readAt"] == "" {
		t.Fatal(got)
	}
	steps := []struct{ name, read, confirmed, want string }{
		{"read", "2027-01-11T10:00:00Z", "", "11T10:00 -"},
		{"the same again", "2027-01-11T10:00:00Z", "", "11T10:00 -"},
		{"confirmed", "2027-01-11T10:00:00Z", "2027-01-11T10:30:00Z", "11T10:00 11T10:30"},
		{"the same again", "2027-01-11T10:00:00Z", "2027-01-11T10:30:00Z", "11T10:00 11T10:30"},
		{"another phone, later", "2027-01-11T11:00:00Z", "2027-01-11T11:30:00Z", "11T10:00 11T10:30"},
		{"another phone that only read it", "2027-01-11T11:00:00Z", "", "11T10:00 11T10:30"},
		{"another phone that was offline and first", "2027-01-11T09:40:00Z", "2027-01-11T09:50:00Z", "11T09:40 11T09:50"},
	}
	for _, step := range steps {
		if _, err := k.seen("Nia", id, day, step.read, step.confirmed); err != nil || k.kept("Nia", id, day) != step.want {
			t.Fatalf("%s: %s, %v", step.name, k.kept("Nia", id, day), err)
		}
	}
	got := k.get(id)
	if got.People != 2 || got.Read != 1 || got.Confirmed != 1 || k.kept("Sol", id, day) != "nothing" {
		t.Fatalf("%+v", got)
	}
	// A phone whose clock is two hours ahead, and one that says that it was read before there was anything.
	in := model.SaveSeen{ReadAt: "2027-01-11T13:45:00Z", ConfirmedAt: new("2027-01-11T13:50:00Z"), SentAt: "2027-01-11T14:00:00Z"}
	if _, err := k.told.Seen(t.Context(), k.Who("Sol"), id, day, in); err != nil || k.kept("Sol", id, day) != "11T11:45 11T11:50" {
		t.Fatal(k.kept("Sol", id, day), err)
	}
	early := k.publish(k.message("Sol"))
	if _, err := k.seen("Sol", early, day, "2020-01-01T00:00:00Z", ""); err != nil || k.kept("Sol", early, day) != "11T12:00 -" {
		t.Fatal(k.kept("Sol", early, day), err)
	}
	// Where nothing has to be confirmed, nothing is.
	in2 := k.message("Nia")
	in2.MustConfirm = false
	only := k.publish(in2)
	if _, err := k.seen("Nia", only, day, "2027-01-11T12:00:00Z", "2027-01-11T12:00:00Z"); err != nil || k.kept("Nia", only, day) != "11T12:00 -" {
		t.Fatal(k.kept("Nia", only, day), err)
	}
}

// What a phone did without a signal counts when it was in time, also when it arrives after a message was stopped, was over
// or went to somebody else.
func TestSeenTooLate(t *testing.T) {
	t.Parallel()
	const day = "2027-01-11"
	for _, c := range []struct {
		name string
		end  func(k *kit, id string)
		why  string
	}{
		{"stopped", func(k *kit, id string) {
			_, err := k.told.Stop(k.Context(), k.Who("Amara"), id)
			k.must(err)
		}, `The message "Fridge doors" was stopped before you `},
		{"taken off somebody", func(k *kit, id string) { k.person("Sol", k.role("Auditor of North", k.roleOf("Nia"), k.north)) }, `The message "Fridge doors" is not for you any more`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t)
			in := k.message("Una", "Sol")
			in.Place = k.south
			id := k.publish(in)
			k.at("2027-01-11T11:00:00Z")
			c.end(k, id)
			k.at("2027-01-12T08:00:00Z")
			// Read before and confirmed after: what counts is kept, and the person is told about the rest.
			_, err := k.seen("Sol", id, day, "2027-01-11T10:00:00Z", "2027-01-11T11:30:00Z")
			if why := late(t, err); !strings.HasPrefix(why, c.why) || k.kept("Sol", id, day) != "11T10:00 -" {
				t.Fatal(why, k.kept("Sol", id, day))
			}
			// Confirmed in time on another phone.
			if _, err := k.seen("Sol", id, day, "2027-01-11T10:10:00Z", "2027-01-11T10:59:00Z"); err != nil || k.kept("Sol", id, day) != "11T10:00 11T10:59" {
				t.Fatal(k.kept("Sol", id, day), err)
			}
			if c.name == "stopped" {
				_, err := k.seen("Una", id, day, "2027-01-11T11:00:01Z", "")
				if why := late(t, err); why != c.why+"read it, so there is nothing left to do." || k.kept("Una", id, day) != "nothing" {
					t.Fatal(why, k.kept("Una", id, day))
				}
			}
		})
	}
	k := newKit(t)
	id := k.publish(k.message("Nia", "Sol"))
	// Nia was offline for a week. The last day is 13 January, which ends at noon of the 14th in the last time zone.
	k.at("2027-01-20T08:00:00Z")
	if _, err := k.seen("Nia", id, day, "2027-01-13T21:00:00Z", "2027-01-13T22:00:00Z"); err != nil || k.kept("Nia", id, day) != "13T21:00 13T22:00" {
		t.Fatal(k.kept("Nia", id, day), err)
	}
	_, err := k.seen("Sol", id, day, "2027-01-14T12:00:00Z", "")
	if why := late(t, err); !strings.HasPrefix(why, `The time for the message "Fridge doors" was over before you read it`) {
		t.Fatal(why)
	}
	// Somebody who was disabled can send nothing.
	who := k.Who("Nia")
	k.disable("Nia", true)
	if _, err := k.told.Seen(t.Context(), who, id, day, model.SaveSeen{ReadAt: day + "T09:00:00Z", SentAt: "2027-01-20T08:00:00Z"}); !errors.Is(err, access.ErrDisabled) {
		t.Fatal(err)
	}
}

// A daily message over a change of the clocks and over midnight, for people in two time zones.
func TestDaily(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.Exec(`UPDATE users SET time_zone = 'America/New_York' WHERE id = ?`, k.People["Sol"])
	k.at("2027-03-26T12:00:00Z")
	in := k.message("Nia", "Sol")
	in.Frequency, in.StartOn, in.EndOn, in.StartTime = model.MessageDaily, "2027-03-27", "2027-03-29", "08:00"
	id := k.publish(in)
	shows := func(name string) string {
		t.Helper()
		zone, err := time.LoadLocation(k.text(`SELECT time_zone FROM users WHERE id = ?`, k.People[name]))
		k.must(err)
		return messages.DayOf(in.MessageDetails, zone, k.Now)
	}
	// The clocks in London go forward in the night to the 28th, so 08:00 is 07:00 UTC from then on.
	for _, c := range []struct{ now, nia, sol string }{
		{"2027-03-27T07:59:59Z", "", ""},
		{"2027-03-27T08:00:00Z", "2027-03-27", ""},
		{"2027-03-27T12:00:00Z", "2027-03-27", "2027-03-27"},
		{"2027-03-28T06:59:59Z", "", ""},
		{"2027-03-28T03:59:59Z", "", "2027-03-27"},
		{"2027-03-28T07:00:00Z", "2027-03-28", ""},
		{"2027-03-28T22:59:59Z", "2027-03-28", "2027-03-28"},
		{"2027-03-28T23:00:00Z", "", "2027-03-28"},
		{"2027-03-29T22:59:59Z", "2027-03-29", "2027-03-29"},
		{"2027-03-30T03:59:59Z", "", "2027-03-29"},
		{"2027-03-30T04:00:00Z", "", ""},
	} {
		k.at(c.now)
		if shows("Nia") != c.nia || shows("Sol") != c.sol {
			t.Errorf("%s: Nia %q, Sol %q", c.now, shows("Nia"), shows("Sol"))
		}
	}
	for _, c := range []struct {
		now  string
		want model.MessageState
	}{{"2027-03-27T07:59:59Z", model.MessagePlanned}, {"2027-03-27T08:00:00Z", model.MessageRunning}, {"2027-03-30T03:59:59Z", model.MessageRunning}, {"2027-03-30T04:00:00Z", model.MessageEnded}} {
		k.at(c.now)
		if got := k.get(id); got.State != c.want {
			t.Errorf("%s: %s", c.now, got.State)
		}
	}

	// Each day counts by itself. On the second one Nia has not read it again.
	k.at("2027-03-27T13:00:00Z")
	for _, name := range []string{"Nia", "Sol"} {
		if _, err := k.seen(name, id, "2027-03-27", "2027-03-27T12:30:00Z", "2027-03-27T12:31:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	k.at("2027-03-28T13:00:00Z")
	if _, err := k.seen("Sol", id, "2027-03-28", "2027-03-28T12:30:00Z", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := k.seen("Sol", id, "2027-03-30", "2027-03-28T12:30:00Z", ""); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("a day after the end", err)
	}
	if _, err := k.seen("Sol", id, "2027-03-29", "2027-03-28T12:30:00Z", ""); !errors.Is(err, audits.ErrNotFound) {
		t.Fatal("tomorrow", err)
	}
	today := k.get(id)
	if today.Day != "2027-03-28" || today.LastDay != "2027-03-28" || today.Read != 1 || today.Confirmed != 0 || names(today.Reminder.People) != "Nia Sol" {
		t.Errorf("%+v", today)
	}
	before, err := k.told.Get(t.Context(), k.Who("Amara"), id, "2027-03-27")
	if err != nil || before.Day != "2027-03-27" || before.LastDay != "2027-03-28" || before.Read != 2 || before.Confirmed != 2 {
		t.Errorf("%+v %v", before, err)
	}
	if _, err := k.told.Get(t.Context(), k.Who("Amara"), id, "2027-03-26"); !errors.Is(err, audits.ErrNotFound) {
		t.Error(err)
	}
	list, err := k.told.List(t.Context(), k.Who("Amara"), messages.Filter{})
	if err != nil || list.Messages[0].Read != 1 || list.Messages[0].Confirmed != 0 || list.Messages[0].People != 2 {
		t.Errorf("%+v %v", list, err)
	}
	// The phone gets the words before the time, with what was done on the days that can still matter.
	mine, err := messages.Mine(t.Context(), k.DB.Read, k.Who("Sol"), k.Now)
	if err != nil || len(mine) != 1 || len(mine[0].Seen) != 2 || mine[0].Seen[1].ConfirmedAt != nil {
		t.Errorf("%+v %v", mine, err)
	}
	// What was read just before midnight arrives after it, and a missed day is over.
	k.at("2027-03-29T09:00:00Z")
	if _, err := k.seen("Nia", id, "2027-03-28", "2027-03-28T22:59:00Z", ""); err != nil {
		t.Error(err)
	}
	k.at("2027-03-30T09:00:00Z")
	if _, err := k.seen("Nia", id, "2027-03-28", "2027-03-30T08:00:00Z", ""); err != nil {
		t.Error("the first time stays", err)
	}
	if k.kept("Nia", id, "2027-03-28") != "28T22:59 -" {
		t.Error(k.kept("Nia", id, "2027-03-28"))
	}
}

// Who gets a running message changes with what people may do, with the sites and with who audits there.
func TestPeopleChange(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	all, alder := k.publish(k.message("Nia", "Omar", "Sol")), k.publish(k.toSites(model.MessageForAll, "Alder"))
	in := k.message("Nia", "Omar")
	in.Place = k.north
	north := k.publish(in)
	check := func(what string, want map[string]string) {
		t.Helper()
		for id, readers := range want {
			if got := k.readers(id); got != readers {
				t.Errorf("%s: %q, want %q", what, got, readers)
			}
		}
	}
	check("published", map[string]string{all: "Nia Omar Sol", north: "Nia Omar", alder: "Nia"})

	k.disable("Nia", true)
	check("disabled", map[string]string{all: "-Nia Omar Sol", north: "-Nia Omar", alder: "-Nia"})
	k.disable("Nia", false)
	check("back", map[string]string{all: "Nia Omar Sol", north: "Nia Omar", alder: "Nia"})

	// Nia goes from Alder to Birch, which is not in North.
	k.person("Nia", k.roleOf("Nia"), "Birch")
	check("other places", map[string]string{all: "Nia Omar Sol", north: "-Nia Omar", alder: "-Nia"})
	if k.phone("Nia") != "Fridge doors" {
		t.Error(k.phone("Nia"))
	}
	k.person("Nia", k.roleOf("Nia"), "Alder")

	// Somebody new who runs the site gets it from now on. By name nobody is added.
	k.at("2027-01-12T10:00:00Z")
	k.person("Zoe", k.roleOf("Nia"), "Alder")
	check("a new person", map[string]string{all: "Nia Omar Sol", north: "Nia Omar", alder: "Nia Zoe"})
	if _, err := k.seen("Zoe", alder, "2027-01-11", "2027-01-11T09:30:00Z", ""); err != nil || k.kept("Zoe", alder, "2027-01-11") != "12T10:00 -" {
		t.Error("read before they had it", k.kept("Zoe", alder, "2027-01-11"), err)
	}

	// Alder moves to South: its people have nothing to do with North any more, but still run the site.
	move := func(site, department string) {
		t.Helper()
		_, err := k.setup.SaveSite(t.Context(), k.Who("Amara"), k.Sites[site], model.SiteDetails{Name: site, TimeZone: "Europe/London", DepartmentID: department, TagIDs: []string{}, To: []string{}, Cc: []string{}, Bcc: []string{}})
		k.must(err)
	}
	move("Alder", k.south)
	check("moved away", map[string]string{north: "-Nia Omar", alder: "Nia Zoe"})
	move("Alder", k.north)
	check("moved back", map[string]string{north: "Nia Omar", alder: "Nia Zoe"})

	archive := func(archived bool) {
		t.Helper()
		_, err := k.setup.ArchiveSite(t.Context(), k.Who("Amara"), k.Sites["Alder"], archived)
		k.must(err)
	}
	archive(true)
	check("archived", map[string]string{all: "Nia Omar Sol", north: "-Nia Omar", alder: "-Nia -Zoe"})
	archive(false)
	check("in use again", map[string]string{north: "Nia Omar", alder: "Nia Zoe"})

	// Omar, who has every site, becomes the usual auditor of Alder. The job sees that.
	k.Publish("Opening", "1", testkit.AskedQuestion{ID: "q", Text: "Clean", Section: "Kitchen"})
	k.Do(testkit.DoneAudit{Version: "Opening 1", Site: "Alder", By: "Omar", Date: "2027-01-08", Answers: "P"})
	k.job()
	check("the usual auditor", map[string]string{alder: "Nia Omar Zoe"})

	// Afterwards nothing changes any more.
	k.at("2027-01-15T10:00:00Z")
	k.disable("Zoe", true)
	k.job()
	check("over", map[string]string{alder: "Nia Omar Zoe"})
	stopped := k.publish(func() model.SaveMessage {
		in := k.toSites(model.MessageForAll, "Birch")
		in.StartOn, in.EndOn = "2027-01-15", "2027-01-20"
		return in
	}())
	if _, err := k.told.Stop(t.Context(), k.Who("Amara"), stopped); err != nil {
		t.Fatal(err)
	}
	k.person("Yan", k.roleOf("Nia"), "Birch")
	k.job()
	check("stopped", map[string]string{stopped: "Una"})
}
