package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

// wholeAudit is every request of one audit in the order a phone sends them, and a name for each id that the phone
// made. The audit has a new site, changes of mind, an action, two photos of which one is taken away again, and a
// report to send.
func (a *app) wholeAudit(cookie string) ([]call, map[string]string) {
	a.t.Helper()
	var boot model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &boot)
	list, at := boot.Checklists[2], db.Time(a.clock())
	var questions model.Content
	if err := json.Unmarshal(list.Content, &questions); err != nil {
		a.t.Fatal(err)
	}
	mine := audit{id: testkit.NewID(), content: questions, details: model.AuditDetails{StartedAt: at}}
	site, action, kept, dropped := testkit.NewID(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	var calls []call
	put := func(path string, body any) {
		text, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		calls = append(calls, call{method: "PUT", path: path, body: string(text), cookie: cookie})
	}

	// With the id in its name, because every round adds a site and no two can have the same name.
	put("/api/sites/"+site, model.NewSite{Name: "New " + site, Code: "MR", Address: "4 Mill Road"})
	put("/api/audits/"+mine.id, model.AuditDetails{ChecklistVersionID: list.VersionID, SiteID: site, AuditorID: boot.People[0].ID, Date: "2027-01-11", StartedAt: at, Rev: 1})
	finish := model.Finish{
		Answers: map[string]int{}, Actions: map[string]int{action: 2}, Files: map[string]model.FileState{}, FinishedAt: at, Score: new(100), Result: model.ResultPassed,
		Signature: model.Signature{Name: "Amara Osei", SignedAt: at},
	}
	first := ""
	for _, section := range questions.Sections {
		for _, q := range section.Groups[0].Questions {
			if first == "" {
				first = q.ID
			}
			put("/api/audits/"+mine.id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[1].ID, Rev: 1})
			put("/api/audits/"+mine.id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[0].ID, Comment: "Looked again", Rev: 2})
			finish.Answers[q.ID] = 2
		}
	}
	for rev, text := range []string{"Fix it", "Fix the lock"} {
		put("/api/actions/"+action, model.ActionDetails{AuditID: mine.id, QuestionID: first, Text: text, FixerUserID: boot.People[0].ID, Priority: model.PriorityHigh, DueDate: "2027-01-12", Rev: rev + 1})
	}
	data := testkit.JPEG(a.t, 400, 300)
	for _, id := range []string{kept, dropped} {
		details := fileOf(mine, model.FileKindPhoto, "photo.jpg", data)
		details.Width, details.Height, details.Marks = 400, 300, []model.Mark{}
		put("/api/files/"+id, details)
		calls = append(calls, content(cookie, id, data))
	}
	marked := fileOf(mine, model.FileKindPhoto, "photo.jpg", data)
	marked.Width, marked.Height, marked.Rev = 400, 300, 2
	marked.Marks = []model.Mark{{Kind: model.MarkKindPen, Colour: model.MarkColourRed, Points: [][]float64{{1, 2}, {3, 4}}}}
	put("/api/files/"+kept, marked)
	calls = append(calls, call{method: "DELETE", path: "/api/files/" + dropped, cookie: cookie})
	finish.Files[kept] = model.FileState{Rev: 2, SHA256: hash(data)}
	put("/api/audits/"+mine.id+"/finish", finish)
	sent := testkit.NewID()
	put("/api/audits/"+mine.id+"/sends/"+sent, model.SaveSend{
		Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "tom@northside.example"}, {Kind: model.RecipientBcc, Email: "priya@northside.example"}},
		Subject:    "[checklist], [site]", Message: "Done.",
	})
	return calls, map[string]string{sent: "<send>", site: "<site>", mine.id: "<audit>", action: "<action>", kept: "<kept>", dropped: "<dropped>"}
}

// The folder of a file is made from its id, and its name ends in letters made up by the server.
var madeUp = regexp.MustCompile(`^files/\w\w/(.+)-\w{26}\.`)

// rowsOf is every row of the database that has one of these ids in it, with the names in their place. Of a time
// it only says whether there is one.
func (a *app) rowsOf(names map[string]string) []string {
	a.t.Helper()
	var found []string
	for _, table := range []string{"sites", "audits", "answers", "actions", "files", "file_copies", "removed_audits", "sends", "send_recipients", "jobs"} {
		rows, err := a.db.Read.QueryContext(a.t.Context(), "SELECT * FROM "+table)
		if err != nil {
			a.t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			a.t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			for i := range values {
				values[i] = new(any)
			}
			if err := rows.Scan(values...); err != nil {
				a.t.Fatal(err)
			}
			row, ours := table+":", false
			for i, column := range columns {
				value := *values[i].(*any)
				text := fmt.Sprint(value)
				if strings.HasSuffix(column, "_at") {
					text = fmt.Sprint(value != nil)
				} else if table == "jobs" && column == "id" {
					continue // made up by the server
				}
				for id, name := range names {
					ours = ours || strings.Contains(text, id)
					text = strings.ReplaceAll(text, id, name)
				}
				if table == "file_copies" && column == "key" {
					text = madeUp.ReplaceAllString(text, "files/$1.")
				}
				row += " " + column + "=" + text
			}
			if ours {
				found = append(found, row)
			}
		}
		if err := rows.Err(); err != nil {
			a.t.Fatal(err)
		}
		rows.Close()
	}
	slices.Sort(found)
	return found
}

// The connection can break at any moment, so everything may come twice, and late.
func TestAWholeAuditTwiceAndBackwards(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	// As the phone sees it: what is gone already needs no removing.
	done := func(c call) bool {
		status := a.do(c).StatusCode
		return status < 300 || c.method == "DELETE" && status == http.StatusNotFound
	}
	inOrder := func(calls []call) {
		for _, c := range calls {
			if !done(c) {
				t.Errorf("%s %s did not work", c.method, c.path)
			}
		}
	}

	ofDropped := func(row string) bool { return strings.Contains(row, "<dropped>") }

	calls, names := a.wholeAudit(cookie)
	inOrder(calls)
	want := a.rowsOf(names)
	if len(want) < 10 {
		t.Fatalf("only %d rows", len(want))
	}
	for way, send := range map[string]func([]call){
		"each request twice": func(calls []call) {
			var twice []call
			for _, c := range calls {
				twice = append(twice, c, c)
			}
			inOrder(twice)
		},
		// The second time some of it is refused, such as a file that was taken away since.
		"all of it twice": func(calls []call) {
			inOrder(calls)
			for _, c := range calls {
				if status := a.do(c).StatusCode; status >= 500 {
					t.Errorf("%s %s again is %d", c.method, c.path, status)
				}
			}
		},
		// The audit can be finished before the bytes of the photo that was taken away: nobody needs them then.
		"backwards, until all of it works": func(calls []call) {
			calls = slices.Clone(calls)
			slices.Reverse(calls)
			for left := len(calls) + 1; len(calls) < left; {
				left = len(calls)
				calls = slices.DeleteFunc(calls, done)
			}
			for _, c := range calls {
				if len(calls) > 1 || !strings.HasSuffix(c.path, "/content") {
					t.Errorf("%s %s never worked", c.method, c.path)
				}
			}
		},
	} {
		calls, names := a.wholeAudit(cookie)
		send(calls)
		got, want := a.rowsOf(names), want
		if way == "backwards, until all of it works" {
			got, want = slices.DeleteFunc(got, ofDropped), slices.DeleteFunc(slices.Clone(want), ofDropped)
			for id, name := range names {
				if name == "<dropped>" && a.do(call{method: "GET", path: "/api/files/" + id + "/full", cookie: cookie}).StatusCode != http.StatusNotFound {
					t.Error("the photo that was taken away is still there")
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %d rows, want %d", way, len(got), len(want))
			for i := range min(len(got), len(want)) {
				if got[i] != want[i] {
					t.Errorf("%s\nwant\n%s", got[i], want[i])
				}
			}
		}
	}
}
