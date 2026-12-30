package testkit

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// Rounds does audits with checklists of its own in the sample company, through the services that a phone talks to.
type Rounds struct {
	*testing.T
	DB     *db.DB
	Audits *audits.Service
	// Now is what the clock says.
	Now     time.Time
	Company string
	// People, Sites, Checklists and Versions have their ids by name. A version is written as "Opening 1".
	People, Sites, Checklists, Versions map[string]string
	contents                            map[string]model.Content
}

// AskedQuestion is one with the answers Pass, Fail and N/A.
type AskedQuestion struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Section string `json:"section"`
	// Critical means that a Fail fails the audit, and After that it is only asked after a Fail of another question.
	Critical bool     `json:"critical"`
	After    string   `json:"after"`
	Tags     []string `json:"tags"`
}

// DoneAudit is one to do. Answers has a letter for each question of the version: P, F, N or - for no answer.
type DoneAudit struct {
	Version string `json:"version"`
	Site    string `json:"site"`
	By      string `json:"by"`
	Date    string `json:"date"`
	Answers string `json:"answers"`
	// Then is what happens to it after it is finished: "waits", "approved", "sent back", "answered PF", "finished",
	// "archived", "deleted", "done by Tom" and "done on 2027-01-04". One that waits is not finished before.
	Then []string `json:"then"`
}

func NewRounds(t *testing.T, now time.Time) *Rounds {
	t.Helper()
	r := &Rounds{T: t, DB: Sample(t), Now: now, People: map[string]string{}, Sites: map[string]string{}, Checklists: map[string]string{}, Versions: map[string]string{}, contents: map[string]model.Content{}}
	r.Audits = audits.New(r.DB, slog.New(slog.DiscardHandler), func() time.Time { return r.Now })
	rows, err := r.DB.Read.QueryContext(t.Context(), `SELECT first_name, id, company_id FROM users`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id, &r.Company); err != nil {
			t.Fatal(err)
		}
		r.People[name] = id
	}
	// Tom can approve.
	r.Exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE company_id = users.company_id AND type = 'admin') WHERE id = ?`, r.People["Tom"])
	return r
}

func (r *Rounds) Exec(query string, args ...any) {
	r.Helper()
	if _, err := r.DB.Write.ExecContext(r.Context(), query, args...); err != nil {
		r.Fatal(err)
	}
}

func (r *Rounds) Who(name string) access.Person { return Who(r.T, r.DB, r.People[name]) }

func (r *Rounds) Site(name, zone string) {
	r.Helper()
	r.Sites[name] = NewID()
	r.Exec(`INSERT INTO sites (id, company_id, name, name_key, code, time_zone, created_at, updated_at) VALUES (?1, ?2, ?3, fold(?3), ?1, ?4, '', '')`, r.Sites[name], r.Company, name, zone)
}

// Publish adds the next version of a checklist. Its name is the one that Versions has.
func (r *Rounds) Publish(checklist string, number string, questions ...AskedQuestion) {
	r.Helper()
	id := r.Checklists[checklist]
	if id == "" {
		id = NewID()
		r.Checklists[checklist] = id
		r.Exec(`INSERT INTO checklists (id, company_id, name, name_key, created_at, updated_at) VALUES (?1, ?2, ?3, fold(?3), ?4, ?4)`, id, r.Company, checklist, db.Time(r.Now))
	}
	content := model.Content{}
	for _, asked := range questions {
		q := model.Question{ID: asked.ID, Text: asked.Text, Type: model.QuestionTypeButtons, Active: true, Weight: 1, Tags: asked.Tags, Answers: []model.Answer{
			{ID: "P", Name: "Pass", Score: new(100)}, {ID: "F", Name: "Fail", Score: new(0), CountsAsFailed: true, FailsAudit: asked.Critical}, {ID: "N", Name: "N/A"},
		}}
		if asked.After != "" {
			q.ShowIf = &model.ShowIf{QuestionID: asked.After, Is: true, AnswerID: "F"}
		}
		if n := len(content.Sections); n == 0 || content.Sections[n-1].Name != asked.Section {
			content.Sections = append(content.Sections, model.Section{ID: "s-" + asked.Section, Name: asked.Section, Groups: []model.Group{{ID: "g"}}})
		}
		group := &content.Sections[len(content.Sections)-1].Groups[0]
		group.Questions = append(group.Questions, q)
	}
	body, err := json.Marshal(content)
	if err != nil {
		r.Fatal(err)
	}
	version, name := NewID(), checklist+" "+number
	r.Exec(`INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES (?, ?, ?, ?, ?)`, version, id, number, string(body), db.Time(r.Now))
	r.Exec(`UPDATE checklists SET current_version_id = ? WHERE id = ?`, version, id)
	r.Versions[name], r.contents[name] = version, content
}

// Do does an audit, with everything that happens to it, and returns its id.
func (r *Rounds) Do(a DoneAudit) string {
	r.Helper()
	id, owner := NewID(), r.Who("Amara")
	revs, round := map[string]int{}, 0
	must := func(err error) {
		r.Helper()
		if err != nil {
			r.Fatalf("%+v: %v", a, err)
		}
	}
	answer := func(letters string) {
		r.Helper()
		n := 0
		for _, section := range r.contents[a.Version].Sections {
			for _, q := range section.Groups[0].Questions {
				if letter := letters[n : n+1]; letter != "-" {
					revs[q.ID]++
					_, err := r.Audits.SaveAnswer(r.Context(), owner, id, q.ID, model.AnswerChange{Value: letter, Rev: revs[q.ID]})
					must(err)
				}
				n++
			}
		}
	}
	finish := func() {
		r.Helper()
		at := db.Time(r.Now)
		_, err := r.Audits.Finish(r.Context(), owner, id, model.Finish{
			Answers: revs, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at, Result: model.ResultPassed, Round: round,
			Signature: model.Signature{Name: "Amara Osei", SignedAt: at},
		})
		must(err)
		round++
	}
	_, err := r.Audits.Save(r.Context(), owner, id, model.AuditDetails{
		ChecklistVersionID: r.Versions[a.Version], SiteID: r.Sites[a.Site], AuditorID: r.People[a.By], Date: a.Date, StartedAt: a.Date + "T08:00:00.000Z", Rev: 1,
	})
	must(err)
	answer(a.Answers)
	if len(a.Then) == 0 || a.Then[0] != "waits" {
		finish()
	}
	for _, step := range a.Then {
		what, value, _ := strings.Cut(step, " ")
		switch {
		case step == "waits":
			rule := NewID()
			r.Exec(`INSERT INTO approval_rules (id, company_id, kind, approver_id, created_at, updated_at) VALUES (?, ?, 'audits', ?, '', '')`, rule, r.Company, r.People["Tom"])
			finish()
			r.Exec(`UPDATE approval_rules SET archived_at = '' WHERE id = ?`, rule)
		case step == "approved", step == "sent back":
			decide := model.Decide{Decision: model.DecisionApproved}
			if step == "sent back" {
				decide = model.Decide{Decision: model.DecisionSentBack, Comment: "Look again"}
			}
			_, err := r.Audits.Decide(r.Context(), r.Who("Tom"), id, round, decide)
			must(err)
		case what == "answered":
			answer(value)
		case step == "finished":
			finish()
		case step == "archived":
			_, err := r.Audits.Archive(r.Context(), owner, model.ArchiveAudits{IDs: []string{id}, Archived: true})
			must(err)
		case step == "deleted":
			checklist, _, _ := strings.Cut(a.Version, " ")
			must(r.Audits.DeleteForGood(r.Context(), owner, id, model.DeleteAudit{ChecklistName: checklist}))
		case strings.HasPrefix(value, "by "), strings.HasPrefix(value, "on "):
			now, err := r.Audits.Editing(r.Context(), owner, id)
			must(err)
			edit := model.EditAudit{Rev: now.Rev, AuditorID: now.Auditor.ID, Date: now.Date}
			if name, by := strings.CutPrefix(value, "by "); by {
				edit.AuditorID = r.People[name]
			} else {
				edit.Date = value[len("on "):]
			}
			_, err = r.Audits.Edit(r.Context(), owner, id, edit)
			must(err)
		default:
			r.Fatalf("an audit cannot be %q", step)
		}
	}
	return id
}
