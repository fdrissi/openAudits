package results

import (
	"context"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/model"
)

// TrendsAsked is what the page of the trends is asked with.
type TrendsAsked struct {
	Asked
	// By is what the comparison is by.
	By model.ComparedBy
	// Tag is the code of a report tag. It leaves only the questions that have it, and changes no figure of an audit.
	Tag string
	// Search is for words in the questions and their sections, in the list of the questions.
	Search string
	// How many rows of each list to return.
	ComparedRows, QuestionRows, AuditorRows, AuditRows int
}

// Trends works out everything on the page of the trends.
func (s *Service) Trends(ctx context.Context, who access.Person, asks TrendsAsked, zone *time.Location) (model.Trends, error) {
	out := model.Trends{By: asks.By}
	var err error
	if out.Periods, err = s.periods(asks.Asked, zone); err != nil {
		return out, err
	}
	return out, s.look(ctx, who, asks.Filter, func(a at) error {
		field := ""
		switch asks.By {
		case model.ComparedBySite, model.ComparedBySection, model.ComparedByQuestion, model.ComparedByPerson:
		default:
			field = string(asks.By)
			if err := a.groups(field, asks.Filter.ChecklistID); err != nil {
				return err
			}
		}
		if out.Counted, err = a.counted(&out.Periods.This); err != nil {
			return err
		}
		this, before, err := a.both(out.Periods, field)
		if err != nil {
			return err
		}
		out.Summary = compared(this, before)

		all, err := a.questions(out.Periods)
		if err != nil {
			return err
		}
		words, err := a.words(all)
		if err != nil {
			return err
		}
		if asks.Tag != "" {
			all = slices.DeleteFunc(all, func(n tallied) bool {
				return !slices.ContainsFunc(words[n.checklistID].questions[n.questionID].tags, func(tag string) bool { return strings.EqualFold(tag, asks.Tag) })
			})
		}
		questions := answered(all, words)
		looked := slices.DeleteFunc(slices.Clone(questions), func(q model.QuestionRow) bool { return !found(asks.Search, q.Text, q.SectionName) })
		out.Questions, out.QuestionsAll = first(looked, asks.QuestionRows), len(looked)

		people := grouped(this, before, func(a audit) (string, string) { return a.auditorID, a.AuditorName })
		auditors := []model.AuditorRow{}
		for _, g := range people {
			if len(g.this) > 0 {
				auditors = append(auditors, model.AuditorRow{ID: g.id, Name: g.name, Compared: compared(g.this, g.before)})
			}
		}
		out.Auditors, out.AuditorsAll = first(auditors, asks.AuditorRows), len(auditors)
		out.Audits = first(resultRows(this), asks.AuditRows)

		var rows []model.ComparedRow
		switch asks.By {
		case model.ComparedBySite:
			rows = scores(grouped(this, before, bySite))
		case model.ComparedByPerson:
			rows = scores(people)
		case model.ComparedBySection, model.ComparedByQuestion:
			rows = byAnswers(all, words, asks.By)
		default:
			rows = scores(grouped(this, before, func(a audit) (string, string) { return a.group, a.group }))
		}
		out.Compared, out.ComparedAll = first(rows, asks.ComparedRows), len(rows)
		return nil
	})
}

// byAnswers compares the shares of the answers that passed. A question counts in the section that it was in then.
func byAnswers(all []tallied, words map[string]*words, by model.ComparedBy) []model.ComparedRow {
	parts := make([]part, 0, len(all))
	for _, n := range all {
		w := words[n.checklistID]
		row := model.ComparedRow{ID: n.sectionID, Name: w.sections[n.sectionID], ChecklistID: n.checklistID, ChecklistName: w.checklist}
		if by == model.ComparedByQuestion {
			row.ID, row.Name = n.questionID, w.questions[n.questionID].text
		}
		parts = append(parts, part{row, n.this, n.before})
	}
	return together(parts)
}

// found says whether all words that somebody looks for are in one of some texts.
func found(search string, texts ...string) bool {
	in := strings.ToLower(strings.Join(texts, "\n"))
	for _, word := range strings.Fields(strings.ToLower(search)) {
		if !strings.Contains(in, word) {
			return false
		}
	}
	return true
}

// groups says that audits can be compared by an extra field: a list that all of them can have.
func (a at) groups(fieldID, checklistID string) error {
	var fits bool
	err := a.QueryRowContext(a,
		`SELECT EXISTS (SELECT 1 FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id AND w.version = f.version
		 WHERE f.id = ? AND f.company_id = ? AND f.in_list = 1 AND w.type = 'list' AND (f.checklist_id IS NULL OR f.checklist_id = ?))`, fieldID, a.who.CompanyID, checklistID).Scan(&fits)
	if err == nil && !fits {
		return ErrNotFound
	}
	return err
}

// Choices is what the figures can be filtered by, of the audits that count.
func (s *Service) Choices(ctx context.Context, who access.Person, from *audits.Service) (model.ResultChoices, error) {
	out := model.ResultChoices{Tags: []model.TagChoice{}}
	var err error
	if out.AuditChoices, err = from.CountedChoices(ctx, who); err != nil {
		return out, err
	}
	covered, args := who.Covered(``, `t.checklist_id`)
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT coalesce(t.checklist_id, ''), t.code, t.description FROM report_tags t WHERE t.company_id = ? AND t.archived_at IS NULL AND (t.checklist_id IS NULL OR `+covered+`) ORDER BY t.code_key, t.id`,
		append([]any{who.CompanyID}, args...)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var t model.TagChoice
		if err := rows.Scan(&t.ChecklistID, &t.Code, &t.Description); err != nil {
			return out, err
		}
		out.Tags = append(out.Tags, t)
	}
	return out, rows.Err()
}
