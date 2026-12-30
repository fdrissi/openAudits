// Package checklists holds checklists and their published versions.
package checklists

import (
	"context"
	"encoding/json"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// Add makes a checklist and publishes content as its first version. Run it in a transaction.
func Add(ctx context.Context, q db.Queryer, companyID, name string, content model.Content, now time.Time) error {
	markCritical(content)
	body, err := json.Marshal(content)
	if err != nil {
		return err
	}
	id, versionID := newID(), newID()
	if err := insert(ctx, q, companyID, "", id, name, content, now); err != nil {
		return err
	}
	if err := addTags(ctx, q, companyID, id, content, now); err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO checklist_versions (id, checklist_id, number, content, published_at) VALUES (?, ?, 1, ?, ?)`,
		versionID, id, string(body), db.Time(now)); err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE checklists SET current_version_id = ? WHERE id = ?`, versionID, id)
	return err
}

func insert(ctx context.Context, q db.Queryer, companyID, userID, id, name string, content model.Content, now time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO checklists (id, company_id, name, name_key, questions, updated_by, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, nullif(?, ''), ?, ?)`,
		id, companyID, name, name, active(content), userID, db.Time(now), db.Time(now))
	return err
}

// Current returns the checklists in use that somebody works with, with their current version, by name. These ones are
// there too, and are marked when they have no access to them.
func Current(ctx context.Context, q db.Queryer, who access.Person, also []string) ([]model.Checklist, error) {
	covered, args := who.Worked(``, `id`)
	rows, err := q.QueryContext(ctx,
		`SELECT c.id, c.name, v.id, v.number, v.published_at, v.content, NOT covered
		 FROM (SELECT *, `+covered+` AS covered FROM checklists WHERE company_id = ? AND archived_at IS NULL) c JOIN checklist_versions v ON v.id = c.current_version_id
		 WHERE covered OR c.id IN (SELECT value FROM json_each(?)) ORDER BY c.name COLLATE NOCASE, c.id`, append(args, who.CompanyID, db.List(also))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []model.Checklist{}
	for rows.Next() {
		var c model.Checklist
		var content string
		if err := rows.Scan(&c.ID, &c.Name, &c.VersionID, &c.Number, &c.PublishedAt, &content, &c.Elsewhere); err != nil {
			return nil, err
		}
		c.Content = json.RawMessage(content)
		list = append(list, c)
	}
	return list, rows.Err()
}

// active counts the questions that a phone shows.
func active(content model.Content) int {
	n := 0
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if q.Active {
					n++
				}
			}
		}
	}
	return n
}

// markCritical works out which questions are critical: those with an answer that fails the whole audit.
func markCritical(content model.Content) {
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for i := range group.Questions {
				q := &group.Questions[i]
				q.Critical = false
				for _, a := range q.Answers {
					q.Critical = q.Critical || a.FailsAudit
				}
			}
		}
	}
}
