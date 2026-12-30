package checklists

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
)

// Make makes a checklist: an empty one, or one with the content of another, of a starter or of a file. No phone gets it before it is published.
// A second time with the same id changes nothing.
func (s *Service) Make(ctx context.Context, who access.Person, id string, in model.NewChecklist) (model.Draft, error) {
	var out model.Draft
	if !audits.ValidID(id) {
		return out, audits.ErrNotFound
	}
	// Reading takes a while, and nobody else can save anything while a change is under way.
	var read *model.Content
	if in.File != nil {
		var err error
		if read, err = s.fromFile(ctx, who, *in.File); err != nil {
			return out, err
		}
	}
	err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM checklists WHERE id = ?)`, id).Scan(&taken); err != nil {
			return err
		}
		if !taken {
			if !who.May(model.MayAddChecklists) {
				return access.ErrNotAllowed
			}
			if err := s.add(ctx, tx, who, id, in, read); err != nil {
				return err
			}
		}
		made, err := open(ctx, tx, who, id)
		out = made.Draft
		return err
	})
	return out, err
}

func (s *Service) add(ctx context.Context, tx *sql.Tx, who access.Person, id string, in model.NewChecklist, content *model.Content) error {
	name := oneLine(in.Name)
	switch {
	case in.CopyOf != "":
		original, err := find(ctx, tx, who, in.CopyOf)
		if err != nil {
			return err
		}
		content = &original.Content
		if name == "" {
			if name, err = freeName(ctx, tx, who.CompanyID, "Copy of "+original.Name); err != nil {
				return err
			}
		}
	case in.Starter != "":
		var err error
		if content, err = fromStarter(in.Starter); err != nil {
			return err
		}
	}
	if err := checkName(ctx, tx, who.CompanyID, id, name); err != nil {
		return err
	}
	if content == nil {
		return insert(ctx, tx, who.CompanyID, who.ID, id, name, model.Content{}, s.now())
	}
	renew(content)
	tidy(content)
	body, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if err := insert(ctx, tx, who.CompanyID, who.ID, id, name, *content, s.now()); err != nil {
		return err
	}
	if in.CopyOf != "" {
		if err := copyTags(ctx, tx, id, in.CopyOf, s.now()); err != nil {
			return err
		}
	}
	if err := addTags(ctx, tx, who.CompanyID, id, *content, s.now()); err != nil {
		return err
	}
	if err := write(ctx, tx, who.ID, id, string(body), 1, s.now()); err != nil || in.CopyOf == "" {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO report_designs (checklist_id, company_id, design, updated_at) SELECT ?, company_id, design, ? FROM report_designs WHERE checklist_id = ?`,
		id, db.Time(s.now()), in.CopyOf); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO report_settings (checklist_id, company_id, site_recipients, "to", cc, bcc, subject, message, attach_pdf, highlights, combined, updated_at)
		 SELECT ?, company_id, site_recipients, "to", cc, bcc, subject, message, attach_pdf, highlights, combined, ? FROM report_settings WHERE checklist_id = ?`,
		id, db.Time(s.now()), in.CopyOf)
	return err
}

// renew gives everything in a checklist a new id, and lets the rules, the actions and the usual answers point to the
// new ones. What pointed to nothing still does, so that publishing says so.
func renew(content *model.Content) {
	ids := map[string]string{"": ""}
	fresh := func(id *string) {
		if _, known := ids[*id]; !known {
			ids[*id] = newID()
		}
		*id = ids[*id]
	}
	for i := range content.Sections {
		section := &content.Sections[i]
		fresh(&section.ID)
		for j := range section.Groups {
			group := &section.Groups[j]
			fresh(&group.ID)
			for k := range group.Questions {
				q := &group.Questions[k]
				// The usual answer of the other types is a text of its own.
				if scoring.IsChoice(q.Type) || slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == q.DefaultAnswer }) {
					fresh(&q.DefaultAnswer)
				}
				fresh(&q.ID)
				for n := range q.Answers {
					fresh(&q.Answers[n].ID)
				}
				for n := range q.Action.AnswerIDs {
					fresh(&q.Action.AnswerIDs[n])
				}
				if q.ShowIf != nil {
					fresh(&q.ShowIf.QuestionID)
					fresh(&q.ShowIf.AnswerID)
				}
			}
		}
	}
}
