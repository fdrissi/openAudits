package checklists

import (
	"context"
	"time"

	"audit/internal/db"
	"audit/internal/model"
)

// addTags makes a report tag of every tag on a question that the checklist has none for yet, such as one from a file.
func addTags(ctx context.Context, q db.Queryer, companyID, checklistID string, content model.Content, now time.Time) error {
	var tags []string
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, question := range group.Questions {
				tags = append(tags, question.Tags...)
			}
		}
	}
	if len(tags) == 0 {
		return nil
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO report_tags (id, company_id, checklist_id, code, code_key, description, created_at, updated_at)
		 SELECT new_id(), ?1, ?2, min(x.tag), fold(x.tag), min(x.tag), ?3, ?3 FROM (SELECT trim(value) AS tag FROM json_each(?4)) x
		 WHERE x.tag <> '' AND NOT EXISTS (SELECT 1 FROM report_tags t WHERE t.company_id = ?1 AND (t.checklist_id IS NULL OR t.checklist_id = ?2) AND t.code_key = fold(x.tag) AND t.archived_at IS NULL)
		 GROUP BY fold(x.tag)`,
		companyID, checklistID, db.Time(now), db.List(tags))
	return err
}

// copyTags gives a copy the tags of its original, with their descriptions.
func copyTags(ctx context.Context, q db.Queryer, checklistID, original string, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO report_tags (id, company_id, checklist_id, code, code_key, description, created_at, updated_at)
		 SELECT new_id(), company_id, ?1, code, code_key, description, ?2, ?2 FROM report_tags WHERE checklist_id = ?3 AND archived_at IS NULL`,
		checklistID, db.Time(now), original)
	return err
}
