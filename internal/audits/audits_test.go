package audits_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// kit is a company with one short checklist that has every rule of finishing in it.
type kit struct {
	t                          *testing.T
	db                         *db.DB
	audits                     *audits.Service
	log                        bytes.Buffer
	company, version, site, by string
	other                      testkit.Other
	now                        time.Time
}

func answers(ids ...string) []model.Answer {
	list := []model.Answer{}
	for _, id := range ids {
		a := model.Answer{ID: id, Name: id, Score: new(100)}
		if strings.HasPrefix(id, "bad") {
			a.Score, a.CountsAsFailed = new(0), true
		}
		if strings.HasPrefix(id, "na") {
			a.Score = nil
		}
		list = append(list, a)
	}
	return list
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, db: testkit.Sample(t), now: testkit.Start.Add(8 * time.Hour)}
	k.other = testkit.Elsewhere(t, k.db)
	k.audits = audits.New(k.db, slog.New(slog.NewTextHandler(&k.log, nil)), func() time.Time { return k.now })
	k.get(`SELECT id FROM companies WHERE name = 'Northside'`, &k.company)
	k.get(`SELECT id FROM sites WHERE code = 'HS'`, &k.site)
	k.get(`SELECT id FROM users WHERE is_owner = 1`, &k.by)

	comment := answers("good", "bad comment")
	comment[1].CommentRequired = true
	photo := answers("good", "bad photo")
	photo[1].PhotoRequired = true
	critical := answers("good", "bad critical", "na")
	critical[1].FailsAudit = true
	questions := []model.Question{
		{ID: "plain", Text: "Doors closed", Type: model.QuestionTypeButtons, Required: true, Active: true, Weight: 1, Answers: answers("good", "bad", "na")},
		{ID: "comment", Text: "Floor dry", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: comment},
		{ID: "off", Text: "Not asked", Type: model.QuestionTypeButtons, Required: true, Weight: 1, Answers: answers("good")},
		{ID: "action", Text: "Lights on", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: answers("good", "bad"), Action: model.Action{On: true, Required: true, AnswerIDs: []string{"bad"}}},
		{ID: "photo", Text: "Sign up", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: photo},
		{ID: "critical", Text: "Gas off", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: critical},
		{ID: "number", Text: "How warm", Type: model.QuestionTypeNumber, Active: true, Weight: 1, Min: new(1.0), Max: new(5.0)},
	}
	content := model.Content{Sections: []model.Section{{ID: "s", Name: "Room", Groups: []model.Group{{ID: "g", Questions: questions}}}}}
	if err := checklists.Add(t.Context(), k.db.Write, k.company, "Rules", content, testkit.Start); err != nil {
		t.Fatal(err)
	}
	k.get(`SELECT current_version_id FROM checklists WHERE name = 'Rules'`, &k.version)
	return k
}

func (k *kit) get(query string, into any, args ...any) {
	k.t.Helper()
	if err := k.db.Read.QueryRowContext(k.t.Context(), query, args...).Scan(into); err != nil {
		k.t.Fatal(err)
	}
}

// me is the owner, as they ask for something.
func (k *kit) me() access.Person { return testkit.Who(k.t, k.db, k.by) }

func (k *kit) details(rev int) model.AuditDetails {
	return model.AuditDetails{ChecklistVersionID: k.version, SiteID: k.site, AuditorID: k.by, Date: "2027-01-11", StartedAt: db.Time(testkit.Start), Rev: rev}
}

func (k *kit) start() string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.audits.Save(k.t.Context(), k.me(), id, k.details(1)); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) answer(id, question string, value any, comment string, rev int) {
	k.t.Helper()
	if _, err := k.audits.SaveAnswer(k.t.Context(), k.me(), id, question, model.AnswerChange{Value: value, Comment: comment, Rev: rev}); err != nil {
		k.t.Fatalf("%s: %v", question, err)
	}
}

func (k *kit) action(audit, question string) model.ActionDetails {
	return model.ActionDetails{AuditID: audit, QuestionID: question, Text: "Fix it", FixerUserID: k.by, Priority: model.PriorityHigh, DueDate: "2027-01-14", Rev: 1}
}

func finish(answers, actions map[string]int) model.Finish {
	return model.Finish{
		Answers: answers, Actions: actions, FinishedAt: db.Time(testkit.Start.Add(time.Hour)), Result: model.ResultPassed, Score: new(100),
		Signature: model.Signature{Strokes: [][][]float64{{{1, 2}, {3, 4}}}, Name: "Amara Osei", SignedAt: db.Time(testkit.Start.Add(time.Hour))},
	}
}

// fields returns what was refused, or fails the test.
func fields(t *testing.T, err error) *audits.Refusal {
	t.Helper()
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal", err)
	}
	return refusal
}

func TestSaveAuditTwiceAndOutOfOrder(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := testkit.NewID()
	second := k.details(2)
	second.Date = "2027-01-10"
	for _, step := range []struct {
		send, want model.AuditDetails
	}{{k.details(1), k.details(1)}, {k.details(1), k.details(1)}, {second, second}, {k.details(1), second}, {second, second}} {
		got, err := k.audits.Save(t.Context(), k.me(), id, step.send)
		if err != nil || !reflect.DeepEqual(got, step.want) {
			t.Errorf("got %+v, %v, want %+v", got, err, step.want)
		}
	}
	change := k.details(3)
	k.get(`SELECT current_version_id FROM checklists WHERE name = 'Fire safety'`, &change.ChecklistVersionID)
	if _, err := k.audits.Save(t.Context(), k.me(), id, change); fields(t, err).Fields["checklistVersionId"] == "" {
		t.Error("the checklist of a started audit changed")
	}
}

func TestAuditDetails(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	for name, c := range map[string]struct {
		change func(*model.AuditDetails)
		field  string
	}{
		"site of another company":      {func(d *model.AuditDetails) { d.SiteID = k.other.Site }, "siteId"},
		"checklist of another company": {func(d *model.AuditDetails) { d.ChecklistVersionID = k.other.Version }, "checklistVersionId"},
		"person of another company":    {func(d *model.AuditDetails) { d.AuditorID = k.other.Person }, "auditorId"},
		"unknown site":                 {func(d *model.AuditDetails) { d.SiteID = "" }, "siteId"},
		"a day that is not there":      {func(d *model.AuditDetails) { d.Date = "2026-02-30" }, "date"},
		"a day to come":                {func(d *model.AuditDetails) { d.Date = "2027-01-13" }, "date"},
		"no start":                     {func(d *model.AuditDetails) { d.StartedAt = "" }, "startedAt"},
		"no number":                    {func(d *model.AuditDetails) { d.Rev = 0 }, "rev"},
	} {
		d := k.details(1)
		c.change(&d)
		_, err := k.audits.Save(t.Context(), k.me(), testkit.NewID(), d)
		if got := fields(t, err); len(got.Fields) != 1 || got.Fields[c.field] == "" || got.First != got.Fields[c.field] {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, id := range []string{"", "1", "00000000-0000-4000-8000-000000000000", strings.ToUpper(testkit.NewID())} {
		if _, err := k.audits.Save(t.Context(), k.me(), id, k.details(1)); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("id %q: %v", id, err)
		}
	}
}

// The clock of a phone can be wrong. That is written down, and nothing is refused for it.
func TestPhoneWithAWrongClock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name                         string
		ahead                        time.Duration
		date, started                string
		want                         int
		wantDate, wantStart, refused string
	}{
		{"10 minutes ahead", 10 * time.Minute, "2027-01-11", "2027-01-11T07:05:00.000Z", 0, "2027-01-11", "2027-01-11T07:05:00.000Z", ""},
		{"11 minutes behind", -11 * time.Minute, "2027-01-11", "2027-01-11T06:40:00.000Z", -11, "2027-01-11", "2027-01-11T06:40:00.000Z", ""},
		{"3 days ahead", 72 * time.Hour, "2027-01-14", "2027-01-14T06:00:00.000Z", 4320, "2027-01-11", "2027-01-11T06:00:00.000Z", ""},
		{"right, with a date in the future", 0, "2027-01-14", "2027-01-11T06:00:00.000Z", 0, "", "", "date"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t)
			d, id := k.details(1), testkit.NewID()
			d.Date, d.StartedAt, d.SentAt = c.date, c.started, db.Time(testkit.Start.Add(8*time.Hour+c.ahead))
			got, err := k.audits.Save(t.Context(), k.me(), id, d)
			if c.refused != "" {
				if fields(t, err).Fields[c.refused] == "" {
					t.Errorf("refused with %v", err)
				}
				return
			}
			if err != nil || got.Date != c.wantDate || got.StartedAt != c.wantStart || got.SentAt != "" {
				t.Errorf("%+v, %v", got, err)
			}
			var off int
			if k.get(`SELECT clock_off FROM audits WHERE id = ?`, &off, id); off != c.want {
				t.Errorf("%d minutes off, want %d", off, c.want)
			}
		})
	}
}

func TestSaveAnswerTwiceAndOutOfOrder(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.start()
	for _, step := range []struct {
		rev         int
		value, want any
		wantRev     int
	}{{1, "good", "good", 1}, {1, "bad", "good", 1}, {3, "bad", "bad", 3}, {2, "good", "bad", 3}, {4, nil, nil, 4}} {
		got, err := k.audits.SaveAnswer(t.Context(), k.me(), id, "plain", model.AnswerChange{Value: step.value, Rev: step.rev})
		if err != nil || got.Value != step.want || got.Rev != step.wantRev {
			t.Errorf("rev %d: got %+v, %v", step.rev, got, err)
		}
	}
	for name, c := range map[string]struct {
		question string
		change   model.AnswerChange
		field    string
	}{
		"no such question":      {"nothing", model.AnswerChange{Value: "good", Rev: 1}, "questionId"},
		"a question not in use": {"off", model.AnswerChange{Value: "good", Rev: 1}, "questionId"},
		"another choice":        {"plain", model.AnswerChange{Value: "great", Rev: 9}, "value"},
		"text for a number":     {"number", model.AnswerChange{Value: "4", Rev: 1}, "value"},
		"an object":             {"plain", model.AnswerChange{Value: map[string]any{"a": 1.0}, Rev: 9}, "value"},
		"a long comment":        {"plain", model.AnswerChange{Value: "good", Comment: strings.Repeat("é", 10_001), Rev: 9}, "comment"},
	} {
		_, err := k.audits.SaveAnswer(t.Context(), k.me(), id, c.question, c.change)
		if got := fields(t, err); got.Fields[c.field] == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	k.answer(id, "comment", "good", strings.Repeat("é", 10_000), 1)
}

func TestSaveActionTwiceAndOutOfOrder(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	audit, id := k.start(), testkit.NewID()
	first := k.action(audit, "action")
	second := first
	second.Rev, second.Text, second.FixerUserID, second.FixerEmail = 2, "Fix it soon", "", "help@outside.example"
	var high string
	k.get(`SELECT id FROM priorities WHERE company_id = ? AND standard = 'high'`, &high, k.company)
	for _, step := range []struct{ send, want model.ActionDetails }{{first, first}, {first, first}, {second, second}, {first, second}} {
		step.want.PriorityID = high
		if got, err := k.audits.SaveAction(t.Context(), k.me(), id, step.send); err != nil || got != step.want {
			t.Errorf("got %+v, %v, want %+v", got, err, step.want)
		}
	}
	moved := second
	moved.QuestionID, moved.Rev = "plain", 3
	if _, err := k.audits.SaveAction(t.Context(), k.me(), id, moved); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("an action moved to another question: %v", err)
	}
	for name, c := range map[string]struct {
		change func(*model.ActionDetails)
		field  string
	}{
		"no text":                   {func(d *model.ActionDetails) { d.Text = " \n" }, "text"},
		"nobody":                    {func(d *model.ActionDetails) { d.FixerUserID = "" }, "fixer"},
		"two people":                {func(d *model.ActionDetails) { d.FixerEmail = "a@b.example" }, "fixer"},
		"not an email":              {func(d *model.ActionDetails) { d.FixerUserID, d.FixerEmail = "", "someone" }, "fixer"},
		"person of another company": {func(d *model.ActionDetails) { d.FixerUserID = k.other.Person }, "fixer"},
		"no priority":               {func(d *model.ActionDetails) { d.Priority = "" }, "priority"},
		"due before the audit":      {func(d *model.ActionDetails) { d.DueDate = "2027-01-10" }, "dueDate"},
		"no due date":               {func(d *model.ActionDetails) { d.DueDate = "" }, "dueDate"},
		"no such question":          {func(d *model.ActionDetails) { d.QuestionID = "off" }, "questionId"},
	} {
		d := k.action(audit, "action")
		c.change(&d)
		_, err := k.audits.SaveAction(t.Context(), k.me(), testkit.NewID(), d)
		if got := fields(t, err); len(got.Fields) != 1 || got.Fields[c.field] == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Phones say the id of a priority. The ones from before say low, medium or high, and mean the same whatever that is
// called by now.
func TestPriorityOfAnAction(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	do := func(query string, args ...any) {
		t.Helper()
		if _, err := k.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, checklist, name string, archived bool) {
		t.Helper()
		do(`INSERT INTO priorities (id, company_id, checklist_id, name, name_key, due_in_days, colour, place, archived_at, created_at, updated_at)
			VALUES (?1, ?2, (SELECT id FROM checklists WHERE company_id = ?2 AND name = ?3), ?4, ?1, 5, 'green', 9, iif(?5, 'now', NULL), '', '')`, id, k.company, checklist, name, archived)
	}
	add("ours", "Rules", "Before opening", false)
	add("everywhere", "", "Next visit", false)
	add("archived", "", "Whenever", true)
	add("another list", "Fire safety", "Now", false)
	do(`UPDATE priorities SET name = 'At once', name_key = 'at once', archived_at = 'now' WHERE company_id = ? AND standard = 'high'`, k.company)
	var high, theirs string
	k.get(`SELECT id FROM priorities WHERE company_id = ? AND standard = 'high'`, &high, k.company)
	k.get(`SELECT id FROM priorities WHERE company_id = 'other' AND standard = 'high'`, &theirs)

	audit := k.start()
	id, rev := testkit.NewID(), 0
	for _, c := range []struct {
		send, id string
		standard model.Priority
		// name is empty when it is refused.
		name string
	}{
		{"", high, model.PriorityHigh, "At once"},
		{high, high, model.PriorityHigh, "At once"},
		{"ours", "ours", "", "Before opening"},
		{"everywhere", "everywhere", "", "Next visit"},
		{"archived", "archived", "", "Whenever"},
		{"another list", "", "", ""},
		{theirs, "", "", ""},
		{"nothing", "", "", ""},
	} {
		rev++
		d := k.action(audit, "action")
		// The id is what counts, also when the phone says a standard one with it.
		d.PriorityID, d.Rev = c.send, rev
		got, err := k.audits.SaveAction(t.Context(), k.me(), id, d)
		if c.name == "" {
			if r := fields(t, err); r.Fields["priority"] != "Choose a priority." || len(r.Fields) != 1 {
				t.Errorf("%q: %+v", c.send, r)
			}
			continue
		}
		if err != nil || got.PriorityID != c.id || got.Priority != c.standard {
			t.Errorf("%q: %+v, %v", c.send, got, err)
		}
		report, err := k.audits.Report(t.Context(), k.me(), audit)
		if err != nil || len(report.Actions) != 1 || report.Actions[0].PriorityName != c.name || report.Actions[0].PriorityID != c.id {
			t.Errorf("%q: the audit has %+v, %v", c.send, report.Actions, err)
		}
	}

	// The action keeps the name that it got, until it gets another priority.
	do(`UPDATE priorities SET name = 'Some day', colour = 'red' WHERE id = 'archived'`)
	for _, c := range []struct{ send, name, colour string }{{"archived", "Whenever", "green"}, {"ours", "Before opening", "green"}, {"archived", "Some day", "red"}} {
		rev++
		d := k.action(audit, "action")
		d.Priority, d.PriorityID, d.Rev = "", c.send, rev
		if _, err := k.audits.SaveAction(t.Context(), k.me(), id, d); err != nil {
			t.Fatal(err)
		}
		var name, colour string
		k.get(`SELECT priority_name FROM actions WHERE id = ?`, &name, id)
		k.get(`SELECT priority_colour FROM actions WHERE id = ?`, &colour, id)
		if name != c.name || colour != c.colour {
			t.Errorf("after %s it is %s, %s, want %s, %s", c.send, name, colour, c.name, c.colour)
		}
	}
}

func TestFinishRules(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	for name, c := range map[string]struct {
		answers map[string]string
		change  func(*model.Finish)
		field   string
		message string
	}{
		"a required answer":       {map[string]string{}, nil, "plain", "Question 1, Doors closed, needs an answer."},
		"a comment":               {map[string]string{"plain": "good", "comment": "bad comment"}, nil, "comment", "Question 2, Floor dry, needs a comment."},
		"an action":               {map[string]string{"plain": "good", "action": "bad"}, nil, "action", "Question 3, Lights on, needs an action."},
		"a photo":                 {map[string]string{"plain": "good", "photo": "bad photo"}, nil, "photo", "Question 4, Sign up, needs a photo."},
		"a signature":             {map[string]string{"plain": "good"}, func(f *model.Finish) { f.Signature.Name = "" }, "signature", "The audit needs a signature."},
		"a dot is no signature":   {map[string]string{"plain": "good"}, func(f *model.Finish) { f.Signature.Strokes = [][][]float64{{{1, 1}}} }, "signature", "The audit needs a signature."},
		"a summary that fits":     {map[string]string{"plain": "good"}, func(f *model.Finish) { f.Summary = strings.Repeat("a", 10_001) }, "summary", "The summary is too long. Use up to 10,000 characters."},
		"a time of the signature": {map[string]string{"plain": "good"}, func(f *model.Finish) { f.Signature.SignedAt = "" }, "signature", "The time of the signature cannot be read."},
		"a time of finishing":     {map[string]string{"plain": "good"}, func(f *model.Finish) { f.FinishedAt = "yesterday" }, "finishedAt", "The time of finishing cannot be read."},
	} {
		id, revs := k.start(), map[string]int{}
		for question, value := range c.answers {
			k.answer(id, question, value, "", 1)
			revs[question] = 1
		}
		f := finish(revs, nil)
		if c.change != nil {
			c.change(&f)
		}
		_, err := k.audits.Finish(t.Context(), k.me(), id, f)
		if got := fields(t, err); len(got.Fields) != 1 || got.Fields[c.field] != c.message || got.First != c.message {
			t.Errorf("%s: %+v, want %q", name, got, c.message)
		}
		var status string
		var queued int
		k.get(`SELECT status FROM audits WHERE id = ?`, &status, id)
		k.get(`SELECT count(*) FROM jobs`, &queued)
		if status != "in_progress" || queued != 0 {
			t.Errorf("%s: the audit is %s with %d jobs after a refusal", name, status, queued)
		}
	}

	// The stored answers are checked too, not only new ones: the checklist rules may be tighter than when one arrived.
	id := k.start()
	k.answer(id, "plain", "good", "", 1)
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE answers SET value = '"gone"' WHERE audit_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	_, err := k.audits.Finish(t.Context(), k.me(), id, finish(map[string]int{"plain": 1}, nil))
	if got := fields(t, err); got.First != "Question 1, Doors closed, has an answer that does not fit it." {
		t.Errorf("a stored answer that does not fit: %+v", got)
	}

	// The checklist and the site must be of this company also when they were not at the start.
	id = k.start()
	k.answer(id, "plain", "good", "", 1)
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE audits SET site_id = ? WHERE id = ?`, k.other.Site, id); err != nil {
		t.Fatal(err)
	}
	_, err = k.audits.Finish(t.Context(), k.me(), id, finish(map[string]int{"plain": 1}, nil))
	if got := fields(t, err); got.Fields["audit"] == "" {
		t.Errorf("a site of another company: %+v", got)
	}
}

func TestFinishAsksForWhatHasNotArrived(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id, action := testkit.NewID(), testkit.NewID()
	f := finish(map[string]int{"plain": 2, "action": 1}, map[string]int{action: 1})
	try := func() model.Missing {
		t.Helper()
		_, err := k.audits.Finish(t.Context(), k.me(), id, f)
		var missing *audits.MissingError
		if !errors.As(err, &missing) {
			t.Fatalf("got %v, want what is missing", err)
		}
		return missing.Missing
	}
	if got := try(); !got.Audit {
		t.Errorf("no audit yet: %+v", got)
	}
	if _, err := k.audits.Save(t.Context(), k.me(), id, k.details(1)); err != nil {
		t.Fatal(err)
	}
	k.answer(id, "plain", "bad", "", 1) // older than what the phone has
	if got, want := try(), (model.Missing{Answers: []string{"action", "plain"}, Actions: []string{action}, Files: []string{}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	k.answer(id, "plain", "good", "", 2)
	k.answer(id, "action", "bad", "", 1)
	if got := try(); len(got.Answers) != 0 || !slices.Equal(got.Actions, []string{action}) {
		t.Errorf("only the action is missing: %+v", got)
	}
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "action")); err != nil {
		t.Fatal(err)
	}
	report, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil || report.Status != model.AuditStatusFinished || *report.Outcome.Score != 50 || report.Actions[0].FixerName != "Amara Osei" {
		t.Errorf("after everything arrived: %+v, %v", report, err)
	}
}

func TestTheServerWorksOutTheResult(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.start()
	k.answer(id, "plain", "good", "", 1)
	k.answer(id, "critical", "bad critical", "", 1)
	k.answer(id, "photo", "bad photo", "", 1)
	picture := testkit.NewID()
	k.file(picture, photo(id, "photo", 1))
	k.arrive(picture)
	f := finish(map[string]int{"plain": 1, "critical": 1, "photo": 1}, nil)
	f.Files = map[string]model.FileState{picture: {Rev: 1, SHA256: someHash}}
	report, err := k.audits.Finish(t.Context(), k.me(), id, f)
	if err != nil {
		t.Fatal(err)
	}
	if o := report.Outcome; *o.Score != 33 || o.Result != model.ResultFailed || o.Passed != 1 || o.Failed != 2 || !slices.Equal(o.Critical, []string{"critical"}) || len(o.Sections) != 1 {
		t.Errorf("outcome %+v", o)
	}
	if log := k.log.String(); !strings.Contains(log, "another result") || !strings.Contains(log, "100% passed") || !strings.Contains(log, "33% failed") {
		t.Errorf("the difference is not in the log: %s", log)
	}
}

func TestFinishTwiceAtTheSameTime(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.start()
	k.answer(id, "plain", "good", "", 1)
	f := finish(map[string]int{"plain": 1}, nil)
	reports, errs := make([]model.AuditReport, 8), make([]error, 8)
	var all sync.WaitGroup
	for i := range reports {
		all.Go(func() {
			mine := f
			mine.Summary = strings.Repeat("x", i+1)
			reports[i], errs[i] = k.audits.Finish(context.WithoutCancel(t.Context()), k.me(), id, mine)
		})
	}
	all.Wait()
	for i := range reports {
		if errs[i] != nil || !reflect.DeepEqual(reports[i], reports[0]) {
			t.Errorf("answer %d differs from the first: %v", i, errs[i])
		}
	}
	var queued int
	k.get(`SELECT count(*) FROM jobs WHERE kind = 'report'`, &queued)
	if queued != 1 {
		t.Errorf("%d PDF jobs, want 1", queued)
	}
}

func TestNothingChangesAfterFinishing(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id, action := k.start(), testkit.NewID()
	k.answer(id, "plain", "good", "", 1)
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "plain")); err != nil {
		t.Fatal(err)
	}
	before, err := k.audits.Finish(t.Context(), k.me(), id, finish(map[string]int{"plain": 1}, map[string]int{action: 1}))
	if err != nil {
		t.Fatal(err)
	}
	later := k.action(id, "plain")
	later.Rev = 2
	_, saveErr := k.audits.Save(t.Context(), k.me(), id, k.details(2))
	_, answerErr := k.audits.SaveAnswer(t.Context(), k.me(), id, "plain", model.AnswerChange{Value: "bad", Rev: 2})
	_, newAnswerErr := k.audits.SaveAnswer(t.Context(), k.me(), id, "comment", model.AnswerChange{Value: "good", Rev: 1})
	_, actionErr := k.audits.SaveAction(t.Context(), k.me(), action, later)
	_, newActionErr := k.audits.SaveAction(t.Context(), k.me(), testkit.NewID(), k.action(id, "comment"))
	for name, err := range map[string]error{"audit": saveErr, "answer": answerErr, "new answer": newAnswerErr, "action": actionErr, "new action": newActionErr, "delete": k.audits.Delete(t.Context(), k.me(), id)} {
		if !errors.Is(err, audits.ErrFinished) {
			t.Errorf("%s: %v, want it refused as finished", name, err)
		}
	}
	// What was sent before and arrives once more is not a change.
	k.answer(id, "plain", "good", "", 1)
	after, err := k.audits.Report(t.Context(), k.me(), id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Errorf("the report changed: %v", err)
	}
}

func TestAnotherCompanyIsNotThere(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	mine := k.start()
	snapshot := func() map[string]string {
		out := map[string]string{}
		for table, query := range map[string]string{
			"audits":  `SELECT json_group_array(json_array(id, site_id, rev, status, updated_at)) FROM audits WHERE company_id = 'other'`,
			"answers": `SELECT json_group_array(json_array(question_id, value, rev)) FROM answers WHERE audit_id = '` + k.other.Audit + `'`,
			"files":   `SELECT json_group_array(json_array(id, audit_id, name, rev, archived_at)) FROM files WHERE company_id = 'other'`,
			"actions": `SELECT json_group_array(json_array(id, audit_id, text, rev)) FROM actions WHERE company_id = 'other'`,
		} {
			var row string
			k.get(query, &row)
			out[table] = row
		}
		return out
	}
	before := snapshot()
	high := k.details(99)
	theirs := k.action(k.other.Audit, "q")
	theirs.Rev = 99
	ours := k.action(mine, "plain")
	ours.Rev = 99
	_, saveErr := k.audits.Save(t.Context(), k.me(), k.other.Audit, high)
	_, lowErr := k.audits.Save(t.Context(), k.me(), k.other.Audit, k.details(1))
	_, answerErr := k.audits.SaveAnswer(t.Context(), k.me(), k.other.Audit, "q", model.AnswerChange{Value: "good", Rev: 99})
	_, actionErr := k.audits.SaveAction(t.Context(), k.me(), k.other.Action, ours)
	_, theirActionErr := k.audits.SaveAction(t.Context(), k.me(), testkit.NewID(), theirs)
	_, fileErr := k.audits.SaveFile(t.Context(), k.me(), k.other.File, photo(mine, "plain", 99))
	_, theirFileErr := k.audits.SaveFile(t.Context(), k.me(), testkit.NewID(), photo(k.other.Audit, "q", 1))
	_, reportErr := k.audits.Report(t.Context(), k.me(), k.other.Audit)
	for name, err := range map[string]error{"audit": saveErr, "audit with a low rev": lowErr, "answer": answerErr, "action": actionErr, "action on their audit": theirActionErr, "file": fileErr, "file on their audit": theirFileErr, "delete file": k.audits.RemoveFile(t.Context(), k.me(), k.other.File), "report": reportErr, "delete": k.audits.Delete(t.Context(), k.me(), k.other.Audit)} {
		if err != audits.ErrNotFound {
			t.Errorf("%s: %v, want the same answer as for an id that nobody has", name, err)
		}
	}
	// Finishing one that is not there and one that another company has must look the same too.
	var unknown, taken *audits.MissingError
	_, unknownErr := k.audits.Finish(t.Context(), k.me(), testkit.NewID(), finish(nil, nil))
	_, takenErr := k.audits.Finish(t.Context(), k.me(), k.other.Audit, finish(nil, nil))
	if !errors.As(unknownErr, &unknown) || !errors.As(takenErr, &taken) || !reflect.DeepEqual(unknown, taken) {
		t.Errorf("finish: %v and %v", unknownErr, takenErr)
	}
	if after := snapshot(); !maps.Equal(before, after) {
		t.Errorf("their data changed: %v", after)
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{}, "")
	if err != nil || list.All != 1 || list.Audits[0].ID != mine {
		t.Errorf("list %+v, %v", list, err)
	}
}

func TestDelete(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	count := func(want int) {
		t.Helper()
		var rows int
		k.get(`SELECT (SELECT count(*) FROM audits) * 100 + (SELECT count(*) FROM answers) * 10 + (SELECT count(*) FROM actions)`, &rows)
		if rows != want {
			t.Errorf("audits, answers and actions are %d, want %d", rows, want)
		}
	}
	id, action := k.start(), testkit.NewID()
	k.answer(id, "plain", "good", "", 1)
	k.answer(id, "comment", "bad comment", "Wet", 1)
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "plain")); err != nil {
		t.Fatal(err)
	}
	count(232)
	if err := k.audits.Delete(t.Context(), k.me(), id); err != nil {
		t.Fatal(err)
	}
	count(111) // what the other company has
	never := testkit.NewID()
	for name, gone := range map[string]string{"twice": id, "never sent": never, "not an id": "1"} {
		if err := k.audits.Delete(t.Context(), k.me(), gone); err != audits.ErrNotFound {
			t.Errorf("%s: %v, want it not found", name, err)
		}
	}

	// What was still on its way brings nothing back, also when the audit itself had not arrived yet.
	_, saveErr := k.audits.Save(t.Context(), k.me(), id, k.details(2))
	_, lateErr := k.audits.Save(t.Context(), k.me(), never, k.details(1))
	_, answerErr := k.audits.SaveAnswer(t.Context(), k.me(), id, "plain", model.AnswerChange{Value: "good", Rev: 2})
	_, actionErr := k.audits.SaveAction(t.Context(), k.me(), action, k.action(id, "plain"))
	for name, err := range map[string]error{"audit": saveErr, "audit that had not arrived": lateErr, "answer": answerErr, "action": actionErr} {
		if err != audits.ErrNotFound {
			t.Errorf("%s after deleting: %v", name, err)
		}
	}
	count(111)

	// Trying it on the audit of another company does not keep them from saving it.
	if err := k.audits.Delete(t.Context(), k.me(), k.other.Audit); err != audits.ErrNotFound {
		t.Errorf("their audit: %v", err)
	}
	theirs := model.AuditDetails{ChecklistVersionID: k.other.Version, SiteID: k.other.Site, AuditorID: k.other.Person, Date: "2027-01-10", StartedAt: db.Time(testkit.Start), Rev: 2}
	if got, err := k.audits.Save(t.Context(), testkit.Who(t, k.db, k.other.Person), k.other.Audit, theirs); err != nil || !reflect.DeepEqual(got, theirs) {
		t.Errorf("their own change: %+v, %v", got, err)
	}
}

func TestAFinishedReportIsFrozen(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	open, id := k.start(), k.start()
	k.answer(id, "plain", "bad", "", 1)
	k.answer(id, "comment", "good", "", 1)
	fixer := k.action(id, "plain")
	k.get(`SELECT id FROM users WHERE company_id = ? AND is_owner = 0 LIMIT 1`, &fixer.FixerUserID, k.company)
	action := testkit.NewID()
	if _, err := k.audits.SaveAction(t.Context(), k.me(), action, fixer); err != nil {
		t.Fatal(err)
	}
	outside := k.action(id, "comment")
	outside.FixerUserID, outside.FixerEmail = "", "locks@outside.example"
	second := testkit.NewID()
	if _, err := k.audits.SaveAction(t.Context(), k.me(), second, outside); err != nil {
		t.Fatal(err)
	}
	live, err := k.audits.Report(t.Context(), k.me(), id)
	if err != nil {
		t.Fatal(err)
	}
	before, err := k.audits.Finish(t.Context(), k.me(), id, finish(map[string]int{"plain": 1, "comment": 1}, map[string]int{action: 1, second: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Actions) != 2 || !reflect.DeepEqual(live.Actions, before.Actions) || live.Company != before.Company || live.ChecklistName != before.ChecklistName ||
		!reflect.DeepEqual(live.Site, before.Site) || live.Auditor != before.Auditor {
		t.Errorf("finishing changed the report: %+v, before %+v", before, live)
	}

	for _, change := range []string{
		`UPDATE companies SET name = 'Renamed', short_name = 'RN', brand_colour = '#112233'`,
		`UPDATE sites SET name = 'Renamed', code = 'RN', address = 'Renamed', postcode = 'RN', latitude = 1, longitude = 2, time_zone = 'Europe/Paris'`,
		`UPDATE users SET first_name = 'Renamed', last_name = 'Person', job_title = 'Renamed'`,
		`UPDATE checklists SET name = 'Renamed'`,
		`UPDATE actions SET text = 'Changed', fixer_user_id = NULL, fixer_email = 'changed@outside.example', priority = 'low', due_date = '2028-01-01', status = 'done', rev = 9`,
	} {
		if _, err := k.db.Write.ExecContext(t.Context(), change); err != nil {
			t.Fatal(err)
		}
	}
	after, err := k.audits.Report(t.Context(), k.me(), id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Errorf("the report changed: %+v, %v, want %+v", after, err, before)
	}
	again, err := k.audits.Finish(t.Context(), k.me(), id, finish(nil, nil))
	if err != nil || !reflect.DeepEqual(before, again) {
		t.Errorf("finishing again gives another report: %v", err)
	}
	// One in progress and the list keep up with the names.
	now, err := k.audits.Report(t.Context(), k.me(), open)
	if err != nil || now.Company.Name != "Renamed" || now.ChecklistName != "Renamed" || now.Site.Name != "Renamed" || now.Auditor.Name != "Renamed Person" {
		t.Errorf("in progress: %+v, %v", now, err)
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{Search: "renamed person", Status: model.AuditStatusFinished}, "")
	if err != nil || len(list.Audits) != 1 || list.Audits[0].SiteName != "Renamed" || list.Audits[0].ChecklistName != "Renamed" {
		t.Errorf("list %+v, %v", list, err)
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE sites SET name = 'Église Straße' WHERE code = 'HS'`); err != nil {
		t.Fatal(err)
	}
	err := k.db.Tx(t.Context(), func(tx *sql.Tx) error {
		for i := range 120 {
			status := "in_progress"
			if i%3 == 0 {
				status = "finished"
			}
			if _, err := tx.ExecContext(t.Context(),
				`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, audit_date, status, started_at, rev, result, passed, failed, not_applicable, unanswered, critical, sections, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 'none', 0, 0, 0, 0, '[]', '[]', '', '')`,
				testkit.NewID(), k.company, k.version, k.site, k.by, testkit.Start.AddDate(0, 0, -i/2).Format(time.DateOnly), status, db.Time(testkit.Start.Add(time.Duration(i)*time.Minute))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var seen []model.AuditRow
	after := ""
	for page, want := range []int{50, 50, 20} {
		list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{}, after)
		if err != nil || len(list.Audits) != want || list.All != 120 || list.Finished != 40 || list.InProgress != 80 || (list.Next == "") != (page == 2) {
			t.Fatalf("page %d: %d audits, %+v, %v", page, len(list.Audits), list, err)
		}
		seen, after = append(seen, list.Audits...), list.Next
	}
	ids := map[string]bool{}
	for i, row := range seen {
		ids[row.ID] = true
		if i > 0 && (row.Date > seen[i-1].Date || (row.Date == seen[i-1].Date && row.StartedAt > seen[i-1].StartedAt)) {
			t.Fatalf("row %d is newer than the one before it", i)
		}
	}
	if len(ids) != 120 {
		t.Errorf("%d different audits on the pages, want 120", len(ids))
	}
	for search, want := range map[string]int{"église": 120, "ÉGLISE rules": 120, "osei STRASSE": 0, "amara": 120, "100%": 0, "_": 0, "fire": 0} {
		if list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{Search: search}, ""); err != nil || list.All != want {
			t.Errorf("search %q: %d, %v, want %d", search, list.All, err, want)
		}
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{Status: model.AuditStatusFinished}, "")
	if err != nil || len(list.Audits) != 40 || list.All != 120 {
		t.Errorf("finished: %d of %d, %v", len(list.Audits), list.All, err)
	}
}
