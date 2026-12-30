package results

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// asked is a question of a checklist. A copy of a checklist has the same ids.
type asked struct{ checklistID, questionID string }

// answers are how the answers to something counted.
type answers struct{ passed, failed, notApplicable int }

func (a *answers) add(b answers) {
	a.passed += b.passed
	a.failed += b.failed
	a.notApplicable += b.notApplicable
}

// passedShare is what is left of the share that failed, so that the two are 100 together.
func (a answers) passedShare() *int {
	failed := share(a.failed, a.passed+a.failed)
	if failed == nil {
		return nil
	}
	return new(100 - *failed)
}

// tallied is a question in one section. It can have been moved to another one since.
type tallied struct {
	asked
	sectionID    string
	this, before answers
}

// questions adds up the answers to each question that has a result, in both periods.
func (a at) questions(periods model.Periods) ([]tallied, error) {
	rows, err := a.QueryContext(a,
		`SELECT v.checklist_id, r.question_id, r.section_id, a.audit_date >= ?, sum(r.passed), sum(r.failed), sum(r.not_applicable)`+
			from+` JOIN answer_results r ON r.audit_id = a.id`+counts+a.fits+` AND (a.audit_date BETWEEN ? AND ? OR a.audit_date BETWEEN ? AND ?)
		 GROUP BY 1, 2, 3, 4 HAVING sum(r.passed + r.failed + r.not_applicable) > 0`,
		slices.Concat([]any{periods.This.From}, a.args, []any{periods.Before.From, periods.Before.To, periods.This.From, periods.This.To})...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type place struct {
		asked
		sectionID string
	}
	at, out := map[place]int{}, []tallied{}
	for rows.Next() {
		var p place
		var this bool
		var n answers
		if err := rows.Scan(&p.checklistID, &p.questionID, &p.sectionID, &this, &n.passed, &n.failed, &n.notApplicable); err != nil {
			return nil, err
		}
		i, known := at[p]
		if !known {
			i = len(out)
			at[p] = i
			out = append(out, tallied{asked: p.asked, sectionID: p.sectionID})
		}
		if this {
			out[i].this = n
		} else {
			out[i].before = n
		}
	}
	return out, rows.Err()
}

// words are the newest ones for the questions and the sections of a checklist.
type words struct {
	checklist string
	questions map[string]question
	sections  map[string]string
}

type question struct {
	text, section string
	tags          []string
}

func (w *words) add(content model.Content) {
	for _, section := range content.Sections {
		if _, known := w.sections[section.ID]; !known {
			w.sections[section.ID] = section.Name
		}
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if _, known := w.questions[q.ID]; !known {
					w.questions[q.ID] = question{q.Text, section.Name, q.Tags}
				}
			}
		}
	}
}

// words finds the newest words for some questions and their sections. An older version is only read for what is not in
// the ones after it.
func (a at) words(needed []tallied) (map[string]*words, error) {
	out, checklists := map[string]*words{}, []string{}
	for _, n := range needed {
		if out[n.checklistID] == nil {
			out[n.checklistID] = &words{questions: map[string]question{}, sections: map[string]string{}}
			checklists = append(checklists, n.checklistID)
		}
	}
	for back := 0; len(checklists) > 0; back++ {
		if err := a.olderWords(checklists, back, out); err != nil {
			return nil, err
		}
		checklists = nil
		for _, n := range needed {
			w := out[n.checklistID]
			_, question := w.questions[n.questionID]
			_, section := w.sections[n.sectionID]
			if (!question || !section) && !slices.Contains(checklists, n.checklistID) {
				checklists = append(checklists, n.checklistID)
			}
		}
	}
	return out, nil
}

// olderWords adds those of the version that is so many before the newest one.
func (a at) olderWords(checklists []string, back int, out map[string]*words) error {
	rows, err := a.QueryContext(a,
		`SELECT c.id, c.name, v.content FROM checklists c JOIN checklist_versions v ON v.checklist_id = c.id
		 WHERE c.id IN (SELECT value FROM json_each(?)) AND v.number = (SELECT number FROM checklist_versions WHERE checklist_id = c.id ORDER BY number DESC LIMIT 1 OFFSET ?)`, db.List(checklists), back)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var id, name, body string
		var content model.Content
		if err := rows.Scan(&id, &name, &body); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(body), &content); err != nil {
			return err
		}
		out[id].checklist = name
		out[id].add(content)
		found++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found < len(checklists) {
		return errors.New("an answer has a question that is in no version of its checklist")
	}
	return nil
}

// row is a question with these answers.
func (n *answers) row(w *words, q asked) model.QuestionRow {
	is := w.questions[q.questionID]
	return model.QuestionRow{
		ChecklistID: q.checklistID, ChecklistName: w.checklist, QuestionID: q.questionID, Text: is.text, SectionName: is.section,
		Passed: n.passed, Failed: n.failed, NotApplicable: n.notApplicable, ShareFailed: share(n.failed, n.passed+n.failed),
	}
}

// part is a row of a comparison, with answers that belong to it.
type part struct {
	row          model.ComparedRow
	this, before answers
}

// together adds up the parts of the same row. The lowest share that passed comes first.
func together(parts []part) []model.ComparedRow {
	found := map[[2]string]*part{}
	for _, p := range parts {
		id := [2]string{p.row.ChecklistID, p.row.ID}
		if found[id] == nil {
			found[id] = &part{row: p.row}
		}
		found[id].this.add(p.this)
		found[id].before.add(p.before)
	}
	out := make([]model.ComparedRow, 0, len(found))
	for _, b := range found {
		b.row.This, b.row.Before = b.this.passedShare(), b.before.passedShare()
		b.row.Change = change(b.row.This, b.row.Before)
		b.row.Of, b.row.OfBefore = b.this.passed+b.this.failed, b.before.passed+b.before.failed
		out = append(out, b.row)
	}
	slices.SortFunc(out, func(a, b model.ComparedRow) int {
		return cmp.Or(byName(a.Name, b.Name, a.ChecklistName, b.ChecklistName), cmp.Compare(a.ChecklistID, b.ChecklistID), cmp.Compare(a.ID, b.ID))
	})
	return lowestFirst(out)
}

// answered are the questions with an answer in this period, over all their sections. The ones that failed in the
// largest share come first.
func answered(of []tallied, words map[string]*words) []model.QuestionRow {
	found := map[asked]*answers{}
	for _, n := range of {
		if n.this != (answers{}) {
			if found[n.asked] == nil {
				found[n.asked] = &answers{}
			}
			found[n.asked].add(n.this)
		}
	}
	out := make([]model.QuestionRow, 0, len(found))
	for q, n := range found {
		out = append(out, n.row(words[q.checklistID], q))
	}
	slices.SortFunc(out, func(a, b model.QuestionRow) int {
		return cmp.Or(cmp.Compare(shareOf(b), shareOf(a)), cmp.Compare(b.Failed, a.Failed), byQuestion(a, b))
	})
	return out
}

// shareOf puts a question that was only not applicable after the ones that never failed.
func shareOf(q model.QuestionRow) int {
	if q.ShareFailed == nil {
		return -1
	}
	return *q.ShareFailed
}

func byQuestion(a, b model.QuestionRow) int {
	return cmp.Or(byName(a.Text, b.Text, a.ChecklistName, b.ChecklistName), cmp.Compare(a.ChecklistID, b.ChecklistID), cmp.Compare(a.QuestionID, b.QuestionID))
}

// Question is the page about one question. It is not there for somebody who sees no audit that it was asked in.
func (s *Service) Question(ctx context.Context, who access.Person, asks Asked, checklistID, questionID string, siteRows, failureRows int, zone *time.Location) (model.QuestionFigures, error) {
	out := model.QuestionFigures{Wordings: []model.Wording{}, Sites: []model.ComparedRow{}, Failures: []model.ResultRow{}}
	var err error
	if out.Periods, err = s.periods(asks, zone); err != nil {
		return out, err
	}
	asks.Filter.ChecklistID = checklistID
	return out, s.look(ctx, who, asks.Filter, func(a at) error {
		// Whether it is there has nothing to do with the rest of the filter.
		fits, args := scope(who, model.AuditFilter{ChecklistID: checklistID})
		var there bool
		if err := a.QueryRowContext(a, `SELECT EXISTS (SELECT 1`+from+` JOIN answer_results r ON r.audit_id = a.id AND r.question_id = ? AND r.passed + r.failed + r.not_applicable > 0`+counts+fits+`)`,
			append([]any{questionID}, args...)...).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		if out.Counted, err = a.counted(&out.Periods.This); err != nil {
			return err
		}
		q, w := asked{checklistID, questionID}, &words{questions: map[string]question{}}
		if out.Wordings, w.checklist, err = a.wordings(q); err != nil {
			return err
		}
		w.questions[questionID] = question{text: out.Wordings[0].Text, section: out.Wordings[0].SectionName}
		sites, err := a.answersAtSites(out.Periods, questionID)
		if err != nil {
			return err
		}
		var this, before answers
		for _, site := range sites {
			this.add(site.this)
			before.add(site.before)
		}
		out.This, out.Before = this.row(w, q), before.row(w, q)
		rows := together(sites)
		out.Sites, out.SitesAll = first(rows, siteRows), len(rows)
		failed, err := a.audits("", ` AND a.audit_date BETWEEN ? AND ? AND a.id IN (SELECT audit_id FROM answer_results WHERE question_id = ? AND failed = 1)`, out.Periods.This.From, out.Periods.This.To, questionID)
		out.Failures, out.FailuresAll = first(resultRows(failed), failureRows), len(failed)
		return err
	})
}

// answersAtSites adds up the answers to one question at each site.
func (a at) answersAtSites(periods model.Periods, questionID string) ([]part, error) {
	rows, err := a.QueryContext(a,
		`SELECT s.id, s.name, a.audit_date >= ?, r.passed, r.failed, r.not_applicable`+from+` JOIN answer_results r ON r.audit_id = a.id AND r.question_id = ? AND r.passed + r.failed + r.not_applicable > 0`+counts+a.fits+
			` AND (a.audit_date BETWEEN ? AND ? OR a.audit_date BETWEEN ? AND ?)`,
		slices.Concat([]any{periods.This.From, questionID}, a.args, []any{periods.Before.From, periods.Before.To, periods.This.From, periods.This.To})...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []part
	for rows.Next() {
		var p part
		var this bool
		var n answers
		if err := rows.Scan(&p.row.ID, &p.row.Name, &this, &n.passed, &n.failed, &n.notApplicable); err != nil {
			return nil, err
		}
		if this {
			p.this = n
		} else {
			p.before = n
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// wordings are the ways in which a question was asked, newest first, with the name of its checklist.
func (a at) wordings(q asked) ([]model.Wording, string, error) {
	rows, err := a.QueryContext(a, `SELECT c.name, v.number, v.published_at, v.content FROM checklist_versions v JOIN checklists c ON c.id = v.checklist_id WHERE c.id = ? ORDER BY v.number DESC`, q.checklistID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out, checklist := []model.Wording{}, ""
	for rows.Next() {
		var number int
		var at, body string
		var content model.Content
		if err := rows.Scan(&checklist, &number, &at, &body); err != nil {
			return nil, "", err
		}
		if err := json.Unmarshal([]byte(body), &content); err != nil {
			return nil, "", err
		}
		w := &words{questions: map[string]question{}, sections: map[string]string{}}
		w.add(content)
		is, asked := w.questions[q.questionID]
		if !asked {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Text == is.text && out[n-1].SectionName == is.section {
			out[n-1].FirstVersion, out[n-1].PublishedAt = number, at
			continue
		}
		out = append(out, model.Wording{Text: is.text, SectionName: is.section, FirstVersion: number, LastVersion: number, PublishedAt: at})
	}
	return out, checklist, rows.Err()
}
