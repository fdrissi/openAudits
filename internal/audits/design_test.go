package audits_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

var everything = model.ReportDesign{Sections: true, Failures: true, Answers: true, Photos: true, PhotoSize: model.PhotoSizeMedium, Actions: true, Signature: true, Tags: true}

// design saves one for the checklist of the kit.
func (k *kit) design(d model.ReportDesign) {
	k.t.Helper()
	body, err := json.Marshal(d)
	if err != nil {
		k.t.Fatal(err)
	}
	k.exec(`INSERT INTO report_designs (checklist_id, company_id, design, updated_at) SELECT id, company_id, ?, ? FROM checklists WHERE current_version_id = ?
		ON CONFLICT (checklist_id) DO UPDATE SET design = excluded.design`, string(body), db.Time(k.now), k.version)
}

func (k *kit) report(id string) model.AuditReport {
	k.t.Helper()
	r, err := k.audits.Report(k.t.Context(), k.me(), id)
	if err != nil {
		k.t.Fatal(err)
	}
	return r
}

func (k *kit) finished() string {
	k.t.Helper()
	id := k.start()
	k.answer(id, "plain", "good", "", 1)
	if _, err := k.audits.Finish(k.t.Context(), k.me(), id, finish(map[string]int{"plain": 1}, nil)); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func jsonOf(t *testing.T, of any) string {
	t.Helper()
	body, err := json.Marshal(of)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestAReportKeepsItsDesign(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	usual := k.finished()
	before := jsonOf(t, k.report(usual))
	for _, name := range []string{`"design"`, `"changes"`} {
		if strings.Contains(before, name) {
			t.Errorf("a report without a design has %s in it, so its PDF would be made again", name)
		}
	}
	first := everything
	first.Title = "The first"
	k.design(first)
	id := k.finished()
	second := first
	second.Title = "The second"
	k.design(second)
	if got := k.report(id); got.Design == nil || got.Design.Title != "The first" {
		t.Errorf("the design is %+v", got.Design)
	}
	if after := jsonOf(t, k.report(usual)); after != before {
		t.Errorf("the one from before changed: %s\nwant %s", after, before)
	}

	was := k.report(id)
	k.now = k.now.Add(time.Hour)
	for range 2 {
		got, err := k.audits.Rebuild(t.Context(), k.me(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Design == nil || got.Design.Title != "The second" || len(got.Changes) != 1 || got.Changes[0] != (model.AuditChange{Kind: model.ChangeKindDesign, ByName: "Amara Osei", At: db.Time(k.now)}) {
			t.Errorf("rebuilt: %+v, %+v", got.Design, got.Changes)
		}
		got.Design, got.Changes = was.Design, was.Changes
		if !reflect.DeepEqual(got, was) {
			t.Errorf("more than the design changed: %+v\nwant %+v", got, was)
		}
	}
	// The one from before takes over the newest too.
	if got, err := k.audits.Rebuild(t.Context(), k.me(), usual); err != nil || got.Design == nil || got.Design.Title != "The second" {
		t.Errorf("%+v, %v", got.Design, err)
	}
	var jobs int
	k.get(`SELECT count(*) FROM jobs WHERE kind = ? AND done_at IS NULL`, &jobs, audits.ReportJob)
	if jobs != 2 {
		t.Errorf("%d PDFs are asked for, want 2", jobs)
	}
}

func TestNothingToRebuild(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := k.finished()
	got, err := k.audits.Rebuild(t.Context(), k.me(), id)
	if err != nil || got.Design != nil || got.Changes != nil {
		t.Errorf("without a design: %+v, %+v, %v", got.Design, got.Changes, err)
	}
}

func TestWhoMayRebuild(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	open, waiting, back := k.by(k.joel, k.joel), k.waiting(k.joel), k.waiting(k.joel)
	if _, err := k.decide(k.tom, back, 1, model.Decide{Decision: model.DecisionSentBack, Comment: "Look again."}); err != nil {
		t.Fatal(err)
	}
	k.design(everything)
	for _, id := range []string{open, back} {
		if _, err := k.audits.Rebuild(t.Context(), k.me(), id); !errors.Is(err, audits.ErrOnPhone) {
			t.Errorf("one that its auditor still works on: %v", err)
		}
	}
	if _, err := k.audits.Rebuild(t.Context(), k.who(k.joel), waiting); !errors.Is(err, access.ErrNotAllowed) {
		t.Errorf("an auditor: %v", err)
	}
	k.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE code <> 'HS' AND company_id = ? LIMIT 1`, k.priya, k.company)
	if _, err := k.audits.Rebuild(t.Context(), k.who(k.priya), waiting); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("an admin of another site: %v", err)
	}
	if _, err := k.audits.Rebuild(t.Context(), k.me(), testkit.NewID()); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("no such audit: %v", err)
	}
	if got, err := k.audits.Rebuild(t.Context(), k.who(k.tom), waiting); err != nil || got.Status != model.AuditStatusWaiting || len(got.Changes) != 1 || got.Changes[0].ByName != "Tom Lindqvist" {
		t.Errorf("one that waits: %+v, %v", got, err)
	}
}

// Whoever was the auditor before somebody changed that does not decide about the audit.
func TestAnEarlierAuditorDoesNotApprove(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	id := k.waiting(k.joel)
	k.exec(`INSERT INTO audit_changes (audit_id, kind, label, before, after, before_id, by_id, by_name, at) VALUES (?, 'auditor', '', 'Tom Lindqvist', 'Joel Marsh', ?, ?, 'Amara Osei', ?)`, id, k.tom, k.kit.by, db.Time(k.now))
	k.askAgain()
	if name := k.asked(id); name == "Tom" || name == "" {
		t.Errorf("%q is asked", name)
	}
	k.refused(k.tom, id, 1)
}

// secrets of a report, each of which only some parts show.
func secretReport() model.AuditReport {
	question := func(id, text string) model.Question {
		return model.Question{ID: id, Text: text, Help: text + " note", Type: model.QuestionTypeButtons, Active: true, Weight: 1, Answers: answers("good", "bad"), Tags: []string{text + " tag"}, Links: []string{text + " link"}}
	}
	late := question("late", "Late question")
	late.ShowIf = &model.ShowIf{QuestionID: "right", Is: true, AnswerID: "bad"}
	file := func(id, question string, kind model.FileKind) model.AuditFile {
		return model.AuditFile{ID: id, FileDetails: model.FileDetails{QuestionID: question, Kind: kind, Name: id}}
	}
	return model.AuditReport{
		ID: "a", ChecklistName: "Checks",
		Content: model.Content{Sections: []model.Section{{ID: "s", Name: "Kitchen section", Groups: []model.Group{{ID: "g", Name: "Fridge group", Questions: []model.Question{question("wrong", "Wrong question"), question("right", "Right question"), late}}}}}},
		Answers: []model.AuditAnswer{
			{QuestionID: "wrong", AnswerChange: model.AnswerChange{Value: "bad", Comment: "wrong comment"}},
			{QuestionID: "right", AnswerChange: model.AnswerChange{Value: "good", Comment: "right comment"}},
		},
		Actions:   []model.AuditAction{{ID: "1", ActionDetails: model.ActionDetails{QuestionID: "wrong", Text: "wrong action"}}, {ID: "2", ActionDetails: model.ActionDetails{QuestionID: "right", Text: "right action"}}},
		Files:     []model.AuditFile{file("wrong photo", "wrong", model.FileKindPhoto), file("right photo", "right", model.FileKindPhoto), file("wrong paper", "wrong", model.FileKindAttachment), file("right paper", "right", model.FileKindAttachment)},
		Signature: &model.Signature{Name: "Signed name"},
		Outcome:   model.Outcome{Passed: 1, Failed: 1, Sections: []model.SectionTally{{ID: "tallied"}}},
		Approval:  &model.Approval{Signed: &model.Signature{Name: "Approved name"}},
	}
}

func TestShowingLeavesOut(t *testing.T) {
	t.Parallel()
	whole := secretReport()
	before := jsonOf(t, whole)
	untagged := secretReport()
	for i := range untagged.Content.Sections[0].Groups[0].Questions {
		untagged.Content.Sections[0].Groups[0].Questions[i].Tags = []string{}
	}
	if got := jsonOf(t, audits.Showing(whole)); got != jsonOf(t, untagged) {
		t.Error("a report without a design is there with more or less than all but its tags")
	}
	all := []string{
		"Kitchen section", "Fridge group", "tallied", "Wrong question", "Wrong question note", "Wrong question tag", "Wrong question link", "wrong comment", "wrong action", "wrong photo", "wrong paper",
		"Right question", "Right question note", "Right question tag", "Right question link", "right comment", "right action", "right photo", "right paper", "Late question", "Signed name", "Approved name",
	}
	not := func(gone ...string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(one string) bool { return slices.Contains(gone, one) })
	}
	onlyInAnswers := []string{"Fridge group", "Right question note", "Right question tag", "Right question link", "right comment", "right photo", "wrong paper", "right paper"}
	for _, test := range []struct {
		name   string
		change func(*model.ReportDesign)
		want   []string
	}{
		{"everything", func(*model.ReportDesign) {}, not("Late question")},
		{"no score of the sections", func(d *model.ReportDesign) { d.Sections = false }, not("Late question", "tallied")},
		{"failures not first", func(d *model.ReportDesign) { d.Failures = false }, not("Late question")},
		{"not every answer", func(d *model.ReportDesign) { d.Answers = false }, not(append(onlyInAnswers, "Late question")...)},
		{"no photos", func(d *model.ReportDesign) { d.Photos = false }, not("Late question", "wrong photo", "right photo")},
		{"no actions", func(d *model.ReportDesign) { d.Actions = false }, not("Late question", "wrong action", "right action")},
		{"no tags", func(d *model.ReportDesign) { d.Tags = false }, not("Late question", "Wrong question tag", "Right question tag")},
		{"no signature", func(d *model.ReportDesign) { d.Signature = false }, not("Late question", "Signed name", "Approved name")},
		{"no questions, but actions", func(d *model.ReportDesign) { d.Answers, d.Failures, d.Sections = false, false, false }, []string{"Wrong question", "Right question", "wrong action", "right action", "Signed name", "Approved name"}},
		{"nothing", func(d *model.ReportDesign) { *d = model.ReportDesign{PhotoSize: model.PhotoSizeMedium} }, nil},
	} {
		design := everything
		test.change(&design)
		report := secretReport()
		report.Design = &design
		shown := audits.Showing(report)
		got := jsonOf(t, shown)
		for _, one := range all {
			if there := strings.Contains(got, `"`+one+`"`); there != slices.Contains(test.want, one) {
				t.Errorf("%s: %q is there: %v", test.name, one, there)
			}
		}
		if n := len(shown.Content.Sections[0].Groups[0].Questions); n != 3 || shown.Outcome.Passed != 1 || shown.Outcome.Failed != 1 {
			t.Errorf("%s: %d questions, %+v", test.name, n, shown.Outcome)
		}
	}
	if after := jsonOf(t, whole); after != before {
		t.Error("the report itself changed")
	}
}
