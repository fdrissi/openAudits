package checklists

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

const (
	maxQuestions = 1000
	maxAnswers   = 50
	maxID        = 36
)

// ErrChanged is a draft that somebody saved since the page read it.
var ErrChanged = errors.New("the checklist was changed in the meantime")

// ErrArchived is a checklist that has to be brought back before it can be changed.
var ErrArchived = errors.New("the checklist is archived")

// NotReadyError lists what keeps a checklist from being published.
type NotReadyError struct{ Faults []model.Fault }

func (e *NotReadyError) Error() string { return "the checklist is not ready to publish" }

// Service changes checklists. Only people who set up the company get to it.
type Service struct {
	db  *db.DB
	now func() time.Time
	// reading lets one file in at a time, since each can fill much memory.
	reading chan struct{}
}

func New(database *db.DB, now func() time.Time) *Service {
	return &Service{db: database, now: now, reading: make(chan struct{}, 1)}
}

func (s *Service) Draft(ctx context.Context, who access.Person, id string) (model.Draft, error) {
	stored, err := open(ctx, s.db.Read, who, id)
	return stored.Draft, err
}

// SaveDraft keeps the content when the page started from what is stored. The same content again changes nothing, so
// that a page whose answer was lost can send it once more.
func (s *Service) SaveDraft(ctx context.Context, who access.Person, id string, in model.SaveDraft) (model.SavedDraft, error) {
	var out model.SavedDraft
	if err := check(in.Content); err != nil {
		return out, err
	}
	tidy(&in.Content)
	body, err := json.Marshal(in.Content)
	if err != nil {
		return out, err
	}
	err = access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		before, err := open(ctx, tx, who, id)
		if err != nil {
			return err
		}
		out.Rev = before.Rev
		if string(body) == before.body {
			return nil
		}
		if in.Rev != before.Rev {
			return ErrChanged
		}
		out.Rev++
		if err := write(ctx, tx, who.ID, id, string(body), out.Rev, s.now()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE checklists SET questions = ?, updated_by = ?, updated_at = ? WHERE id = ?`, active(in.Content), who.ID, db.Time(s.now()), id)
		return err
	})
	return out, err
}

func write(ctx context.Context, tx *sql.Tx, userID, id, body string, rev int, now time.Time) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO checklist_drafts (checklist_id, content, rev, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT DO UPDATE SET content = excluded.content, rev = excluded.rev, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		id, body, rev, userID, db.Time(now))
	return err
}

// Publish makes the next version of the state that the page shows. A second time, or without a change, it answers
// with the version that is there. Audits that are under way keep the version they were started with.
func (s *Service) Publish(ctx context.Context, who access.Person, id string, rev int) (model.Published, error) {
	var out model.Published
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		draft, err := open(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if draft.Published != nil && draft.Published.Rev == rev {
			out.PublishedVersion = *draft.Published
			return nil
		}
		if draft.Rev != rev {
			return ErrChanged
		}
		faults := validation.Faults(draft.Content)
		others, err := strangers(ctx, tx, who.CompanyID, draft.Content)
		if err != nil {
			return err
		}
		if faults = append(faults, others...); len(faults) > 0 {
			return &NotReadyError{faults}
		}
		now := db.Time(s.now())
		if draft.Published != nil && draft.body == draft.current {
			out.PublishedVersion = *draft.Published
		} else {
			out.New = true
			out.PublishedVersion = model.PublishedVersion{Number: 1, PublishedAt: now}
			if draft.Published != nil {
				out.Number = draft.Published.Number + 1
			}
			versionID := newID()
			if _, err := tx.ExecContext(ctx, `INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES (?, ?, ?, ?, ?)`,
				versionID, id, out.Number, draft.body, now); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE checklists SET current_version_id = ? WHERE id = ?`, versionID, id); err != nil {
				return err
			}
		}
		out.Rev = rev
		_, err = tx.ExecContext(ctx, `UPDATE checklist_drafts SET published_rev = ? WHERE checklist_id = ?`, rev, id)
		return err
	})
	return out, err
}

// stored is a draft with its content as it is written down, and that of the current version, to compare them.
type stored struct {
	model.Draft
	body, current string
	archived      bool
}

// open returns a checklist that can be changed.
func open(ctx context.Context, q db.Queryer, who access.Person, id string) (stored, error) {
	s, err := find(ctx, q, who, id)
	if err == nil && s.archived {
		err = ErrArchived
	}
	return s, err
}

func find(ctx context.Context, q db.Queryer, who access.Person, id string) (stored, error) {
	if !who.Covers(access.Thing{Checklist: id}) {
		return stored{}, audits.ErrNotFound
	}
	var s stored
	var draft, current, publishedAt sql.NullString
	var number, publishedRev sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT c.id, c.name, d.content, coalesce(d.rev, 0), coalesce(trim(u.first_name || ' ' || u.last_name), ''), coalesce(d.updated_at, ''),
		   v.content, v.number, v.published_at, d.published_rev, c.archived_at IS NOT NULL
		 FROM checklists c
		 LEFT JOIN checklist_drafts d ON d.checklist_id = c.id
		 LEFT JOIN users u ON u.id = d.updated_by
		 LEFT JOIN checklist_versions v ON v.id = c.current_version_id
		 WHERE c.id = ? AND c.company_id = ?`, id, who.CompanyID).
		Scan(&s.ID, &s.Name, &draft, &s.Rev, &s.ChangedBy, &s.ChangedAt, &current, &number, &publishedAt, &publishedRev, &s.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return s, audits.ErrNotFound
	}
	if err != nil {
		return s, err
	}
	if current.Valid {
		s.Published = &model.PublishedVersion{Number: int(number.Int64), PublishedAt: publishedAt.String, Rev: int(publishedRev.Int64)}
		// A version from before a field existed is written the way it would be written today.
		if s.current, err = rewritten(current.String, &s.Content); err != nil {
			return s, err
		}
	}
	s.body = s.current
	if draft.Valid {
		s.Content = model.Content{}
		if s.body, err = rewritten(draft.String, &s.Content); err != nil {
			return s, err
		}
	}
	if s.Content.Sections == nil {
		s.Content.Sections = []model.Section{}
	}
	return s, nil
}

func rewritten(body string, into *model.Content) (string, error) {
	if err := json.Unmarshal([]byte(body), into); err != nil {
		return "", err
	}
	tidy(into)
	again, err := json.Marshal(into)
	return string(again), err
}

func refuse(field, message string) error {
	return &audits.Refusal{First: message, Fields: map[string]string{field: message}}
}

// tidy writes no list as null, and works out what follows from the rest.
func tidy(content *model.Content) {
	content.Sections = list(content.Sections)
	for i := range content.Sections {
		content.Sections[i].Groups = list(content.Sections[i].Groups)
		for j := range content.Sections[i].Groups {
			group := &content.Sections[i].Groups[j]
			group.Questions = list(group.Questions)
			for k := range group.Questions {
				q := &group.Questions[k]
				q.Answers, q.Action.AnswerIDs, q.Tags, q.Links = list(q.Answers), list(q.Action.AnswerIDs), list(q.Tags), list(q.Links)
			}
		}
	}
	markCritical(*content)
}

// check refuses what no page sends. A draft may be unfinished, so what is missing is only looked at when it is published.
func check(content model.Content) error {
	ids, questions := map[string]bool{}, 0
	taken := func(id string) bool {
		wrong := id == "" || len(id) > maxID || ids[id]
		ids[id] = true
		return wrong
	}
	again := refuse("content", "Two parts of this checklist have the same id. Reload and try again.")
	for _, section := range content.Sections {
		if taken(section.ID) {
			return again
		}
		for _, group := range section.Groups {
			if taken(group.ID) {
				return again
			}
			for _, q := range group.Questions {
				questions++
				if taken(q.ID) || slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return taken(a.ID) }) {
					return again
				}
				if len(q.Answers) > maxAnswers {
					return refuse("content", "A question can have up to 50 answers.")
				}
				if !slices.Contains(types, q.Type) {
					return refuse("content", "A question has a type that does not exist. Reload and try again.")
				}
				if !colour.MatchString(q.Colour) || slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return !colour.MatchString(a.Colour) }) {
					return refuse("content", "A question has a colour that does not exist. Reload and try again.")
				}
			}
		}
	}
	if questions > maxQuestions {
		return refuse("content", "A checklist can have up to 1,000 questions.")
	}
	return nil
}

var colour = regexp.MustCompile(`^(#[0-9A-Fa-f]{6})?$`)

var types = []model.QuestionType{
	model.QuestionTypeButtons, model.QuestionTypeText, model.QuestionTypeNumber, model.QuestionTypeDate, model.QuestionTypeDatetime, model.QuestionTypeList,
	model.QuestionTypeRadio, model.QuestionTypeTemperature, model.QuestionTypeCheckbox, model.QuestionTypePhoto, model.QuestionTypeSignature,
}

func list[T any](of []T) []T {
	if of == nil {
		return []T{}
	}
	return of
}

// strangers lists the people and pictures in the questions that this company does not have, or no longer uses.
func strangers(ctx context.Context, q db.Queryer, companyID string, content model.Content) ([]model.Fault, error) {
	var faults []model.Fault
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, question := range group.Questions {
				for _, check := range []struct{ value, query, field, message string }{
					{question.Picture, `SELECT 1 FROM files WHERE company_id = ? AND id = ? AND kind = 'picture' AND stored_at IS NOT NULL`,
						"picture", "This picture is not there. Add it again."},
					{fixerOf(question), `SELECT 1 FROM users WHERE company_id = ?1 AND id = ?2 AND disabled_at IS NULL
						UNION ALL SELECT 1 FROM fixers WHERE company_id = ?1 AND email = ?2 AND user_id IS NULL AND archived_at IS NULL`,
						"fixer", "This fixer is not in use any more. Pick another one."},
					{emailedOf(question), `SELECT 1 FROM users WHERE company_id = ? AND id = ? AND disabled_at IS NULL`,
						"email", "This person is not in use any more. Pick another one."},
				} {
					if check.value == "" {
						continue
					}
					var found bool
					if err := q.QueryRowContext(ctx, `SELECT EXISTS (`+check.query+`)`, companyID, check.value).Scan(&found); err != nil {
						return nil, err
					}
					if !found {
						faults = append(faults, model.Fault{SectionID: section.ID, QuestionID: question.ID, Field: check.field, Message: check.message})
					}
				}
			}
		}
	}
	return faults, nil
}

func fixerOf(q model.Question) string {
	if !q.Action.On {
		return ""
	}
	return q.Action.DefaultFixer
}

func emailedOf(q model.Question) string {
	if scoring.Blank(q.EmailOnFail) || q.EmailOnFail == model.SiteManager {
		return ""
	}
	return q.EmailOnFail
}
