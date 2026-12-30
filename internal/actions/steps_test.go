package actions_test

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

const (
	open       = model.ActionStatusOpen
	inProgress = model.ActionStatusInProgress
	waiting    = model.ActionStatusWaiting
	closed     = model.ActionStatusClosed
)

// Every step from every status, by every kind of person.
func TestSteps(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	// Where each step leads from each status. A step that is not named is refused, "same" changes nothing.
	const same = model.ActionStatus("same")
	leads := map[model.ActionStep]map[model.ActionStatus]model.ActionStatus{
		model.ActionStepStart:      {open: inProgress, inProgress: same},
		model.ActionStepStop:       {inProgress: open, open: same},
		model.ActionStepComment:    {open: open, inProgress: inProgress, waiting: waiting},
		model.ActionStepFixed:      {open: closed, inProgress: closed, closed: same},
		model.ActionStepApprove:    {waiting: closed, closed: same},
		model.ActionStepSendBack:   {waiting: inProgress, inProgress: same},
		model.ActionStepOpenAgain:  {closed: inProgress, inProgress: same},
		model.ActionStepAskTime:    {open: open, inProgress: inProgress},
		model.ActionStepAnswerTime: {}, // only when somebody asked, which has a test of its own
		model.ActionStepChangeDate: {open: open, inProgress: inProgress},
		model.ActionStepFixer:      {open: open, inProgress: inProgress},
		model.ActionStepNewLink:    {open: open, inProgress: inProgress, waiting: waiting},
		model.ActionStepGiven:      {},
		"anything":                 {},
	}
	forFixers := []model.ActionStep{model.ActionStepStart, model.ActionStepStop, model.ActionStepComment, model.ActionStepFixed, model.ActionStepAskTime}
	stranger := k.stranger()
	for step, to := range leads {
		for _, from := range []model.ActionStatus{open, inProgress, waiting, closed} {
			for _, approval := range []bool{false, true} {
				for name, who := range map[string]actions.Who{"owner": k.amara, "fixer": k.tom, "giver": k.priya, "somebody else": k.joel, "link": k.byLink, "another company": stranger} {
					of := k.tomHas
					if name == "link" || step == model.ActionStepNewLink {
						of = k.outsideHas
						if name == "fixer" { // who is nobody to that action
							continue
						}
					}
					id := k.copyOf(of, from, approval)
					if who.ID == "" {
						who.ActionID = id
					}
					c := k.change(1, step, nil)
					want := to[from]
					if step == model.ActionStepFixed {
						if from == open || from == inProgress {
							if name == "owner" || name == "fixer" || name == "link" {
								c.Photos = []string{k.photo(who, id)}
							}
							if approval {
								want = waiting
							}
						} else if (from == waiting) == approval {
							want = same
						} else {
							want = ""
						}
					}
					if want == same {
						c.Text = "" // with a text it would be lost, so that is refused
					}
					got, err := k.actions.Change(t.Context(), who, id, testkit.NewID(), c)

					at := strings.Join([]string{string(step), "from", string(from), "by", name}, " ")
					known := step != model.ActionStepGiven && step != "anything"
					switch {
					case name == "somebody else" || name == "another company":
						if !errors.Is(err, audits.ErrNotFound) {
							t.Errorf("%s: %v, want not found", at, err)
						}
					case known && !(name == "owner" || slices.Contains(forFixers, step) && name != "giver"):
						if !errors.Is(err, actions.ErrNotAllowed) {
							t.Errorf("%s: %v, want not allowed", at, err)
						}
					case want == "":
						if field(t, err, "step") == "" {
							t.Errorf("%s: %v, want a sentence", at, err)
						}
					case err != nil:
						t.Errorf("%s: %v", at, err)
					case want == same:
						if got.Status != from || got.Rev != 1 || len(got.Events) != 1 {
							t.Errorf("%s: %s with %d events, want no change", at, got.Status, len(got.Events))
						}
					default:
						if got.Status != want || got.Rev != 2 || len(got.Events) != 2 || got.Events[1].What != step || !got.Events[1].Mine {
							t.Errorf("%s: %s with %+v, want %s", at, got.Status, got.Events, want)
						}
						continue
					}
					if n := k.events(id); n != 1 {
						t.Errorf("%s: %d events, want 1", at, n)
					}
				}
			}
		}
	}
}

func TestWhatAStepNeeds(t *testing.T) {
	k := newKit(t)
	for _, tt := range []struct {
		name  string
		from  model.ActionStatus
		step  model.ActionStep
		set   func(*model.ActionChange)
		field string
	}{
		{"a comment without a text", open, model.ActionStepComment, func(c *model.ActionChange) { c.Text = " \n" }, "text"},
		{"a fix without a text", open, model.ActionStepFixed, func(c *model.ActionChange) { c.Text = "" }, "text"},
		{"a fix without a date", open, model.ActionStepFixed, func(c *model.ActionChange) { c.Date = "" }, "date"},
		{"a fix on a day that does not exist", open, model.ActionStepFixed, func(c *model.ActionChange) { c.Date = "2027-02-30" }, "date"},
		{"a fix tomorrow", open, model.ActionStepFixed, func(c *model.ActionChange) { c.Date = "2027-01-12" }, "date"},
		{"a fix without a photo", open, model.ActionStepFixed, nil, "photos"},
		{"sent back without a text", waiting, model.ActionStepSendBack, func(c *model.ActionChange) { c.Text = "" }, "text"},
		{"open again without a text", closed, model.ActionStepOpenAgain, func(c *model.ActionChange) { c.Text = "" }, "text"},
		{"more time without a reason", open, model.ActionStepAskTime, func(c *model.ActionChange) { c.Text = "" }, "text"},
		{"more time until the due date", open, model.ActionStepAskTime, func(c *model.ActionChange) { c.Date = "2027-01-14" }, "date"},
		{"a text that is too long", open, model.ActionStepComment, func(c *model.ActionChange) { c.Text = strings.Repeat("a", 10_001) }, "text"},
		{"a time that is none", open, model.ActionStepComment, func(c *model.ActionChange) { c.At = "now" }, "at"},
		{"photos with a question", open, model.ActionStepAskTime, func(c *model.ActionChange) { c.Photos = []string{"x"} }, "photos"},
		{"no fixer", open, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerEmail = "" }, "fixer"},
		{"two fixers", open, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerUserID = k.joel.ID }, "fixer"},
		{"the same fixer", open, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerUserID, c.FixerEmail = k.tom.ID, "" }, "fixer"},
		{"a fixer of another company", open, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerUserID, c.FixerEmail = k.other.Person, "" }, "fixer"},
		{"a fixer with no address", open, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerEmail = "outside" }, "fixer"},
		{"a link for somebody who signs in", open, model.ActionStepNewLink, nil, "step"},
		{"no new date", open, model.ActionStepChangeDate, func(c *model.ActionChange) { c.Date = "" }, "date"},
		{"a new date that is over", open, model.ActionStepChangeDate, func(c *model.ActionChange) { c.Date = "2027-01-10" }, "date"},
		{"the date it has already", open, model.ActionStepChangeDate, func(c *model.ActionChange) { c.Date = "2027-01-14" }, "date"},
		{"an answer that nobody asked for", open, model.ActionStepAnswerTime, nil, "step"},
	} {
		id := k.copyOf(k.tomHas, tt.from, true)
		_, err := k.actions.Change(t.Context(), k.amara, id, testkit.NewID(), k.change(1, tt.step, tt.set))
		if field(t, err, tt.field) == "" {
			t.Errorf("%s: %v, want a sentence about %s", tt.name, err, tt.field)
		}
		if n := k.events(id); n != 1 {
			t.Errorf("%s: %d events, want 1", tt.name, n)
		}
	}
	// The day is the one at the site: in London it is still the 11th.
	k.now = time.Date(2027, 1, 11, 23, 30, 0, 0, time.UTC)
	k.exec(`UPDATE sites SET time_zone = 'Europe/Paris'`)
	id := k.copyOf(k.tomHas, open, true)
	if got := k.take(k.tom, id, model.ActionStepFixed, func(c *model.ActionChange) { c.Date = "2027-01-12" }); got.FixedOn != "2027-01-12" {
		t.Errorf("fixed on %s", got.FixedOn)
	}
}

// The same change twice, and the same step by the same person twice, make one event and one email.
func TestTheSameStepTwice(t *testing.T) {
	k := newKit(t)
	id, change := k.copyOf(k.outsideHas, waiting, true), testkit.NewID()
	for range 2 {
		if got, err := k.actions.Change(t.Context(), k.amara, id, change, k.change(1, model.ActionStepApprove, nil)); err != nil || got.Status != closed || got.Rev != 2 {
			t.Fatalf("%s, rev %d, %v", got.Status, got.Rev, err)
		}
	}
	// A second tap has an id of its own and the old rev.
	if got, err := k.actions.Change(t.Context(), k.amara, id, testkit.NewID(), k.change(1, model.ActionStepApprove, nil)); err != nil || got.Rev != 2 {
		t.Errorf("rev %d, %v", got.Rev, err)
	}
	if n := k.events(id); n != 2 {
		t.Errorf("%d events, want 2", n)
	}
	if got, want := k.mails(id), "approve "+outside+", approve priya@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'action-mail' AND key LIKE '%` + change + `%'`); n != 2 {
		t.Errorf("%d jobs, want 2", n)
	}
	// The id of a change belongs to who made it, and to its action.
	for name, try := range map[string]struct {
		who actions.Who
		id  string
	}{"by somebody else": {actions.Who{Person: access.Person{CompanyID: k.company}, ActionID: id, Email: outside}, id}, "with another action": {k.amara, k.tomHas}} {
		if _, err := k.actions.Change(t.Context(), try.who, try.id, change, k.change(1, model.ActionStepComment, nil)); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
	}
}

// Of two people at once one wins. The other one learns what the action is like now.
func TestTwoAtOnce(t *testing.T) {
	k := newKit(t)
	for round := range 10 {
		id := k.copyOf(k.tomHas, waiting, true)
		var wait sync.WaitGroup
		errs := make([]error, 2)
		for i, step := range []model.ActionStep{model.ActionStepApprove, model.ActionStepSendBack} {
			c := k.change(1, step, nil)
			wait.Go(func() { _, errs[i] = k.actions.Change(t.Context(), k.amara, id, testkit.NewID(), c) })
		}
		wait.Wait()
		won, lost := errs[0], errs[1]
		if won != nil {
			won, lost = lost, won
		}
		var conflict *actions.ConflictError
		if won != nil || !errors.As(lost, &conflict) {
			t.Fatalf("round %d: %v and %v", round, errs[0], errs[1])
		}
		if conflict.Now.Rev != 2 || len(conflict.Now.Events) != 2 || conflict.Now.Status == waiting {
			t.Errorf("the other one got %+v", conflict.Now)
		}
		if n := k.events(id); n != 2 {
			t.Errorf("%d events, want 2", n)
		}
	}
}

func TestMoreTime(t *testing.T) {
	for _, tt := range []struct {
		answer  model.TimeAnswer
		date    string
		due     string
		refused string
	}{
		{model.TimeAnswerYes, "", "2027-01-20", ""},
		{model.TimeAnswerOther, "2027-01-17", "2027-01-17", ""},
		{model.TimeAnswerOther, "2027-01-10", "", "date"},
		{model.TimeAnswerNo, "", "2027-01-14", ""},
		{"perhaps", "", "", "answer"},
	} {
		k := newKit(t)
		asked := k.take(k.byLink, k.outsideHas, model.ActionStepAskTime, nil)
		if asked.Request == nil || asked.Request.Date != "2027-01-20" || !asked.Request.Mine || asked.DueDate != "2027-01-14" || asked.AskedDate != "2027-01-20" {
			t.Fatalf("asked: %+v, due %s", asked.Request, asked.DueDate)
		}
		if _, err := k.actions.Change(t.Context(), k.byLink, k.outsideHas, testkit.NewID(), k.change(asked.Rev, model.ActionStepAskTime, nil)); field(t, err, "step") == "" {
			t.Errorf("asked twice: %v", err)
		}
		c := k.change(asked.Rev, model.ActionStepAnswerTime, func(c *model.ActionChange) { c.Answer, c.Date = tt.answer, tt.date })
		got, err := k.actions.Change(t.Context(), k.amara, k.outsideHas, testkit.NewID(), c)
		if tt.refused != "" {
			if field(t, err, tt.refused) == "" {
				t.Errorf("%s %s: %v", tt.answer, tt.date, err)
			}
			continue
		}
		if err != nil || got.DueDate != tt.due || got.Request != nil || got.Events[2].Answer != tt.answer || got.Events[2].Date != tt.due {
			t.Errorf("%s: due %s, %+v, %v", tt.answer, got.DueDate, got.Events, err)
		}
		if got, want := k.mails(k.outsideHas), "given "+outside+", answer_time "+outside; got != want {
			t.Errorf("%s: emails %s, want %s", tt.answer, got, want)
		}
		var state string
		k.scan(`SELECT state FROM action_requests`, &state)
		if state != string(tt.answer) {
			t.Errorf("the request is %s", state)
		}
	}
	// A new date is an answer too, and one that nobody asked for has none.
	k := newKit(t)
	k.take(k.byLink, k.outsideHas, model.ActionStepAskTime, nil)
	for _, want := range []struct {
		due    string
		answer model.TimeAnswer
	}{{"2027-01-11", model.TimeAnswerOther}, {"2027-01-28", ""}} {
		got := k.take(k.amara, k.outsideHas, model.ActionStepChangeDate, func(c *model.ActionChange) { c.Date, c.Text = want.due, "" })
		last := got.Events[len(got.Events)-1]
		if got.DueDate != want.due || got.Request != nil || got.AskedDate != "" || last.What != model.ActionStepChangeDate || last.Date != want.due || last.Answer != want.answer {
			t.Errorf("due %s, asked %q, %+v", got.DueDate, got.AskedDate, last)
		}
	}
	if got, want := k.mails(k.outsideHas), "given "+outside+", change_date "+outside+", change_date "+outside; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	if n := k.count(`SELECT count(*) FROM action_requests WHERE state = 'other'`); n != 1 {
		t.Errorf("%d requests were answered with another date", n)
	}
	// No is an answer that needs a text, and a fix closes the request.
	k = newKit(t)
	asked := k.take(k.tom, k.tomHas, model.ActionStepAskTime, nil)
	_, err := k.actions.Change(t.Context(), k.amara, k.tomHas, testkit.NewID(), k.change(asked.Rev, model.ActionStepAnswerTime, func(c *model.ActionChange) { c.Answer, c.Text = model.TimeAnswerNo, "" }))
	if field(t, err, "text") == "" {
		t.Errorf("no without a text: %v", err)
	}
	if got := k.take(k.tom, k.tomHas, model.ActionStepFixed, nil); got.Request != nil {
		t.Errorf("still asked: %+v", got.Request)
	}
	var state string
	if k.scan(`SELECT state FROM action_requests`, &state); state != "dropped" {
		t.Errorf("the request is %s", state)
	}
}

// From the finished audit to closed, with what the history says and who gets which email.
func TestHistory(t *testing.T) {
	k := newKit(t)
	id := k.outsideHas
	k.exec(`UPDATE actions SET approval_required = 1, copy_to = '["office@outside.example"]' WHERE id = ?`, id)
	given, err := k.actions.Get(t.Context(), k.amara, id)
	if err != nil {
		t.Fatal(err)
	}
	if given.Question != "Fire log up to date" || given.SiteName != "Harbour Street" || given.GivenOn != "2027-01-11" || given.PriorityName != "Medium" || given.PriorityColour != "amber" || !given.ByLink {
		t.Errorf("given: %+v", given)
	}
	first := k.photo(k.byLink, id)
	k.take(k.byLink, id, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = []string{first} })
	k.take(k.amara, id, model.ActionStepSendBack, func(c *model.ActionChange) { c.Text = "The back door too" })
	k.now = k.now.Add(3 * time.Hour)
	k.take(k.byLink, id, model.ActionStepFixed, func(c *model.ActionChange) {
		c.Photos, c.At = []string{k.photo(k.byLink, id)}, db.Time(k.now.Add(-2*time.Hour))
	})
	done := k.take(k.amara, id, model.ActionStepApprove, func(c *model.ActionChange) { c.At, c.Text = db.Time(k.now.Add(50*time.Second)), "" })
	var got []string
	for _, e := range done.Events {
		got = append(got, strings.Join([]string{string(e.What), string(e.Status), e.Who, e.Text, e.PhoneAt}, "|"))
	}
	want := []string{"given|open|Amara Osei||", "fixed|waiting|" + outside + "|A few words|", "send_back|in_progress|Amara Osei|The back door too|",
		"fixed|waiting|" + outside + "|A few words|2027-01-11T08:00:00.000Z", "approve|closed|Amara Osei||"}
	if !slices.Equal(got, want) {
		t.Errorf("history\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if done.ClosedOn != "2027-01-11" || done.FixedOn != "2027-01-11" || len(done.Fix) != 2 || done.Fix[0].EventID != done.Events[1].ID {
		t.Errorf("done: %+v", done)
	}
	if got, want := k.mails(id), "given contractor@outside.example, fixed owner@northside.example, send_back contractor@outside.example, send_back office@outside.example, fixed owner@northside.example, "+
		"approve contractor@outside.example, approve office@outside.example, approve priya@northside.example"; got != want {
		t.Errorf("emails\n%s\nwant\n%s", got, want)
	}
}

// Nobody gets an email about what they did themselves.
func TestNoEmailToWhoDidIt(t *testing.T) {
	k := newKit(t)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, nil)
	if got, want := k.mails(k.tomHas), "given tom@northside.example, fixed priya@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	k.exec(`UPDATE actions SET given_by = ? WHERE id = ?`, k.tom.ID, k.tomHas)
	k.take(k.amara, k.tomHas, model.ActionStepOpenAgain, nil)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, nil)
	if got, want := k.mails(k.tomHas), "given tom@northside.example, fixed priya@northside.example, open_again tom@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
}

func TestPhotosOfAFix(t *testing.T) {
	k := newKit(t)
	ctx, id := t.Context(), k.outsideHas
	refusedMissing := func(name string, photos ...string) {
		t.Helper()
		_, err := k.actions.Change(ctx, k.byLink, id, testkit.NewID(), k.change(1, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = photos }))
		var missing *audits.MissingError
		if !errors.As(err, &missing) || len(missing.Files) != 1 {
			t.Errorf("%s: %v, want one that has not arrived", name, err)
		}
	}
	late := k.photo(k.byLink, id)
	k.exec(`UPDATE files SET stored_at = NULL WHERE id = ?`, late)
	refusedMissing("bytes that are not there", late)
	refusedMissing("sent by somebody else", k.photo(k.amara, id))
	refusedMissing("of another action", k.photo(k.tom, k.tomHas))
	refusedMissing("of no action", testkit.NewID())
	if n := k.count(`SELECT count(*) FROM files WHERE event_id IS NOT NULL`); n != 0 {
		t.Errorf("%d photos were kept by steps that were refused", n)
	}

	// Until a step brings it, only who sent it sees it.
	photo := k.photo(k.byLink, id)
	if err := k.actions.SeesPhoto(ctx, k.byLink, id, photo); err != nil {
		t.Error(err)
	}
	if err := k.actions.SeesPhoto(ctx, k.amara, id, photo); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a photo that is still on its way: %v", err)
	}
	k.take(k.byLink, id, model.ActionStepComment, func(c *model.ActionChange) { c.Photos = []string{photo} })
	if err := k.actions.SeesPhoto(ctx, k.amara, id, photo); err != nil {
		t.Error(err)
	}
	if err := k.actions.RemovePhoto(ctx, k.byLink, id, photo); field(t, err, "photos") == "" {
		t.Errorf("a photo of the history was taken away: %v", err)
	}
	if err := k.actions.RemovePhoto(ctx, k.byLink, id, late); err != nil {
		t.Error(err)
	}
	if err := k.actions.RemovePhoto(ctx, k.joel, id, photo); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("taken away by somebody else: %v", err)
	}

	var ten []string
	for range 10 {
		ten = append(ten, k.photo(k.byLink, id))
	}
	c := k.change(2, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = ten })
	if _, err := k.actions.Change(ctx, k.byLink, id, testkit.NewID(), c); field(t, err, "photos") == "" {
		t.Errorf("eleven photos: %v", err)
	}
	// The one photo there is enough for a fix, and what is left over goes when the action closes.
	done, err := k.actions.Change(ctx, k.byLink, id, testkit.NewID(), k.change(2, model.ActionStepFixed, nil))
	if err != nil || len(done.Fix) != 1 {
		t.Fatalf("%+v, %v", done.Fix, err)
	}
	if n := k.count(`SELECT count(*) FROM files WHERE action_id = '` + id + `' AND archived_at IS NULL`); n != 1 {
		t.Errorf("%d photos are left, want 1", n)
	}
	if _, err := k.actions.SavePhoto(ctx, k.byLink, testkit.NewID(), model.FileDetails{ActionID: id, Kind: model.FileKindPhoto}); field(t, err, "step") == "" {
		t.Errorf("a photo for a closed action: %v", err)
	}
}

// A link page that is opened anew forgets its photos, so there the oldest make room. A phone still has the ones it sent.
func TestTooManyPhotos(t *testing.T) {
	k := newKit(t)
	id := k.outsideHas
	left := func(photo string) bool {
		return k.count(`SELECT count(*) FROM files WHERE archived_at IS NULL AND id = '`+photo+`'`) == 1
	}
	used := k.photo(k.byLink, id)
	k.take(k.byLink, id, model.ActionStepComment, func(c *model.ActionChange) { c.Photos = []string{used} })
	var theirs, amaras []string
	for range 20 {
		theirs, amaras = append(theirs, k.photo(k.byLink, id)), append(amaras, k.photo(k.amara, id))
	}
	if !left(theirs[0]) || !left(amaras[0]) {
		t.Error("the photos of one sender count against another")
	}
	last := k.photo(k.byLink, id)
	if left(theirs[0]) || !left(theirs[1]) || !left(last) || !left(used) || !left(amaras[0]) {
		t.Error("not the oldest photo that no step used made room")
	}
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'drop-files' AND payload LIKE '%` + theirs[0] + `%'`); n != 1 {
		t.Errorf("%d jobs delete its copies, want 1", n)
	}
	k.take(k.byLink, id, model.ActionStepFixed, func(c *model.ActionChange) { c.Photos = []string{last} })

	other := k.copyOf(k.outsideHas, open, false)
	for range 20 {
		k.photo(k.amara, other)
	}
	_, err := k.actions.SavePhoto(t.Context(), k.amara, testkit.NewID(), model.FileDetails{
		ActionID: other, Kind: model.FileKindPhoto, Name: "fix.jpg", Size: 9, SHA256: strings.Repeat("ab", 32), TakenAt: db.Time(k.now), Rev: 1,
	})
	if field(t, err, "photos") == "" {
		t.Errorf("the 21st photo of a person who signed in: %v", err)
	}
	if n := k.count(`SELECT count(*) FROM files WHERE archived_at IS NULL AND action_id = '` + other + `'`); n != 20 {
		t.Errorf("%d photos, want 20", n)
	}
}

// Only what an audit that is finished says counts, and what it says is as it was then.
func TestFromTheFinishOfTheAudit(t *testing.T) {
	k := newKit(t)
	var question string
	k.scan(`SELECT question_id FROM actions WHERE id = '`+k.tomHas+`'`, &question)
	// The same audit, still going on, with an action that was sent already.
	audit, early := testkit.NewID(), testkit.NewID()
	k.exec(`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
		SELECT ?, company_id, checklist_version_id, site_id, auditor_id, audit_date, started_at, 1, 'none', 0, 0, 0, 0, '[]', '[]', created_at, updated_at FROM audits WHERE id = ?`, audit, k.audit)
	if _, err := k.audits.SaveAction(t.Context(), k.amara.Person, early, model.ActionDetails{
		AuditID: audit, QuestionID: question, Text: "Too early", FixerUserID: k.tom.ID, Priority: model.PriorityHigh, DueDate: "2027-01-12", Rev: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for name, who := range map[string]actions.Who{"owner": k.amara, "fixer": k.tom} {
		if _, err := k.actions.Get(t.Context(), who, early); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
		if _, err := k.actions.Change(t.Context(), who, early, testkit.NewID(), k.change(1, model.ActionStepStart, nil)); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
		if _, err := k.actions.SavePhoto(t.Context(), who, testkit.NewID(), model.FileDetails{ActionID: early}); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
		list, err := k.actions.List(t.Context(), who, actions.Filter{Tab: model.ActionTabOpen, Mine: true}, 0)
		if err != nil || slices.ContainsFunc(list.Actions, func(a model.ActionRow) bool { return a.ID == early }) {
			t.Errorf("%s: %+v, %v", name, list, err)
		}
	}
	if n := k.events(early); n != 0 {
		t.Errorf("%d events", n)
	}
	if got := k.mails(early); got != "" {
		t.Errorf("emails %s", got)
	}
	// Finished: the changes of an action no longer go through the audit.
	if _, err := k.audits.SaveAction(t.Context(), k.amara.Person, k.tomHas, model.ActionDetails{AuditID: k.audit, QuestionID: question, Text: "Other", Rev: 9}); !errors.Is(err, audits.ErrFinished) {
		t.Errorf("changed through its audit: %v", err)
	}
	var before, after string
	k.scan(`SELECT snapshot FROM audits WHERE id = '`+k.audit+`'`, &before)
	k.take(k.tom, k.tomHas, model.ActionStepFixed, nil)
	k.scan(`SELECT snapshot FROM audits WHERE id = '`+k.audit+`'`, &after)
	if before != after {
		t.Error("the report changed with the action")
	}
}

// Another name or colour of a priority later does not change actions that have it.
func TestPriorityStaysAsItWas(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE priorities SET name = 'Soon', name_key = 'soon', colour = 'grey', due_in_days = 30 WHERE standard = 'medium'`)
	got, err := k.actions.Get(t.Context(), k.amara, k.tomHas)
	if err != nil || got.PriorityName != "Medium" || got.PriorityColour != "amber" || got.DueDate != "2027-01-14" {
		t.Errorf("%s %s %s, %v", got.PriorityName, got.PriorityColour, got.DueDate, err)
	}
}

func TestAnotherFixer(t *testing.T) {
	k := newKit(t)
	k.exec(`INSERT INTO fixers (id, company_id, name, name_key, email, cc, approval_required, created_at, updated_at)
		VALUES ('new', ?1, 'New fixer', 'new fixer', 'somebody-else@outside.example', '["boss@outside.example"]', 1, ?2, ?2)`, k.company, db.Time(k.now))
	k.take(k.tom, k.tomHas, model.ActionStepAskTime, nil)
	got := k.take(k.amara, k.tomHas, model.ActionStepFixer, nil)
	if got.FixerName != "New fixer" || !got.NeedsApproval || !got.ByLink || got.Request != nil || got.Events[2].Text != "New fixer" {
		t.Errorf("%+v", got)
	}
	if _, err := k.actions.Get(t.Context(), k.tom, k.tomHas); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("the earlier fixer still sees it: %v", err)
	}
	if got, want := k.mails(k.tomHas), "given tom@northside.example, fixer boss@outside.example, fixer somebody-else@outside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
}

// The typed email of a person of the company means that person, at the end of an audit and later.
func TestEmailOfAColleague(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE users SET disabled_at = ? WHERE id = ?`, db.Time(k.now), k.joel.ID)
	k.exec(`INSERT INTO fixers (id, company_id, user_id, cc, approval_required, created_at, updated_at) VALUES ('tom', ?1, ?2, '["boss@outside.example"]', 1, ?3, ?3)`, k.company, k.tom.ID, db.Time(k.now))
	// She was a fixer from outside before she got a login.
	k.exec(`INSERT INTO fixers (id, company_id, name, name_key, email, cc, approval_required, created_at, updated_at)
		VALUES ('priya', ?1, 'Priya', 'priya', ?2, '["priyas-boss@outside.example"]', 1, ?3, ?3)`, k.company, k.priya.Email, db.Time(k.now))
	cases := []struct {
		name, email, userID, stays string
		approval                   bool
		mails                      string
	}{
		{"a colleague", " Tom@Northside.example", k.tom.ID, "", true, "boss@outside.example, tom@northside.example"},
		{"who was from outside", k.priya.Email, k.priya.ID, "", true, "priya@northside.example, priyas-boss@outside.example"},
		{"the one who gives it", k.amara.Email, k.amara.ID, "", false, ""},
		{"a disabled user", k.joel.Email, "", k.joel.Email, false, k.joel.Email},
		{"another company", "someone@elsewhere.example", "", "someone@elsewhere.example", false, "someone@elsewhere.example"},
		{"nobody of theirs", outside, "", outside, false, outside},
	}
	list := make([]model.ActionDetails, len(cases))
	for i, tt := range cases {
		list[i] = model.ActionDetails{QuestionID: "Fire log up to date", Text: "Fill in the log", FixerEmail: tt.email, Priority: model.PriorityMedium, DueDate: "2027-01-14"}
	}
	audit, ids := testkit.FinishedWith(t, k.db, k.audits, list, "Fire log up to date")
	check := func(name, id, step string, userID, email string, approval bool, mails string) {
		t.Helper()
		got, err := k.actions.Get(t.Context(), k.amara, id)
		if err != nil || got.FixerUserID != userID || got.FixerEmail != email || got.NeedsApproval != approval || got.ByLink != (email != "") {
			t.Errorf("%s, %s: %+v, %v", name, step, got, err)
		}
		var told string
		k.scan(`SELECT coalesce(group_concat(m.email, ', ' ORDER BY m.email), '') FROM action_mails m JOIN action_events e ON e.id = m.event_id WHERE e.what = '`+step+`' AND e.action_id = '`+id+`'`, &told)
		if told != mails {
			t.Errorf("%s, %s: emails to %q, want %q", name, step, told, mails)
		}
	}
	for i, tt := range cases {
		check(tt.name, ids[i], "given", tt.userID, tt.stays, tt.approval, tt.mails)
		later := k.copyOf(k.outsideHas, open, false)
		if tt.stays == outside {
			continue // who has that one already
		}
		k.take(k.amara, later, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerEmail = tt.email })
		check(tt.name, later, "fixer", tt.userID, tt.stays, tt.approval, tt.mails)
	}
	mine, err := k.actions.List(t.Context(), k.amara, actions.Filter{Tab: model.ActionTabOpen, Mine: true}, 0)
	if err != nil || len(mine.Actions) != 2 {
		t.Errorf("Amara has %d actions, want 2, %v", len(mine.Actions), err)
	}
	// Tom has it already, whichever way he is named.
	_, err = k.actions.Change(t.Context(), k.amara, k.tomHas, testkit.NewID(), k.change(1, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerEmail = k.tom.Email }))
	if field(t, err, "fixer") == "" {
		t.Errorf("the same fixer by email: %v", err)
	}
	// The report says what was signed.
	if n := k.count(`SELECT count(*) FROM audits WHERE snapshot LIKE '%"fixerEmail":"tom@northside.example"%' AND id = '` + audit + `'`); n != 1 {
		t.Error("the report changed")
	}
}

// Whoever gave the action hears that somebody needs more time, and the owner that a fix waits. Nobody else does.
func TestEmailsToTheGiver(t *testing.T) {
	k := newKit(t)
	k.exec(`UPDATE actions SET given_by = ?, approval_required = 1, copy_to = '["office@outside.example"]' WHERE audit_id = ?`, k.amara.ID, k.audit)
	k.take(k.byLink, k.outsideHas, model.ActionStepAskTime, nil)
	k.take(k.byLink, k.outsideHas, model.ActionStepStart, nil)
	k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil)
	if got, want := k.mails(k.outsideHas), "given "+outside+", ask_time owner@northside.example, fixed owner@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	// Not when they do it themselves, for whoever has it.
	k.take(k.amara, k.tomHas, model.ActionStepAskTime, nil)
	k.take(k.amara, k.tomHas, model.ActionStepFixed, nil)
	if got, want := k.mails(k.tomHas), "given tom@northside.example"; got != want {
		t.Errorf("emails %s, want %s", got, want)
	}
	// Somebody who cannot answer, or is not there any more, is not asked for time.
	for _, change := range []string{`UPDATE actions SET given_by = '` + k.priya.ID + `'`, `UPDATE users SET role_id = (SELECT id FROM roles WHERE type = 'admin' AND company_id = users.company_id), disabled_at = '2027-01-11T09:00:00.000Z' WHERE id = '` + k.priya.ID + `'`} {
		k.exec(change)
		id := k.copyOf(k.tomHas, open, true)
		k.take(k.tom, id, model.ActionStepAskTime, nil)
		k.take(k.tom, id, model.ActionStepFixed, nil)
		if got := k.mails(id); got != "fixed owner@northside.example" {
			t.Errorf("emails %s, want one to the owner", got)
		}
	}
	// The same change twice.
	k.exec(`UPDATE users SET disabled_at = NULL`)
	id, change := k.copyOf(k.tomHas, open, true), testkit.NewID()
	for range 2 {
		if _, err := k.actions.Change(t.Context(), k.tom, id, change, k.change(1, model.ActionStepAskTime, nil)); err != nil {
			t.Fatal(err)
		}
	}
	if got := k.mails(id); got != "ask_time priya@northside.example" {
		t.Errorf("emails %s", got)
	}
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'action-mail' AND key LIKE '%` + change + `%'`); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
}
