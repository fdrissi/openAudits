package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

// lines keeps the line breaks of a text and drops every other control character.
func lines(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text))
}

// SaveDesign changes how the reports of a checklist look from now on. Finished reports keep what they had.
func (s *Service) SaveDesign(ctx context.Context, who access.Person, checklistID string, d model.ReportDesign) (model.ChecklistDesign, error) {
	d.Title = oneLine(lines(d.Title))
	for _, text := range []*string{&d.Description, &d.Usage, &d.Confidentiality} {
		*text = strings.TrimSpace(lines(*text))
	}
	out := model.ChecklistDesign{ChecklistID: checklistID, ReportDesign: d}
	return out, access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		known, err := has(ctx, tx, `SELECT 1 FROM checklists WHERE id = ? AND company_id = ?`, checklistID, who.CompanyID)
		if err != nil {
			return err
		}
		if !known || !who.Covers(access.Thing{Checklist: checklistID}) {
			return audits.ErrNotFound
		}
		r := &audits.Refusal{}
		problems := validation.DesignProblems(d)
		for _, field := range []string{"title", "description", "usage", "confidentiality", "photoSize"} {
			if problems[field] != "" {
				r.Add(field, problems[field])
			}
		}
		for field, id := range map[string]string{"logoId": d.LogoID, "rightLogoId": d.RightLogoID} {
			if err := checkLogo(ctx, tx, r, who.CompanyID, field, id); err != nil {
				return err
			}
		}
		if err := result(r); err != nil {
			return err
		}
		body, err := json.Marshal(d)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO report_designs (checklist_id, company_id, design, updated_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT (checklist_id) DO UPDATE SET design = excluded.design, updated_at = excluded.updated_at`,
			checklistID, who.CompanyID, string(body), db.Time(s.now()))
		return err
	})
}
